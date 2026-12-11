package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/no-dal/ndl-ce/internal/appdb"
	"github.com/no-dal/ndl-ce/internal/gameserver"
	"github.com/no-dal/ndl-ce/internal/iojail"
	"github.com/no-dal/ndl-ce/internal/rbac"
)

func (s *Server) gameServerCatalogue(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	q := r.URL.Query().Get("q")
	group := r.URL.Query().Get("group")
	items := gameserver.BuiltinCatalogue()
	stored, _ := s.Store.ListGameTemplates(r.Context(), p.User.ClusterID)
	for _, row := range stored {
		var t gameserver.Template
		if json.Unmarshal(row.Body, &t) != nil || t.Hidden {
			continue
		}
		item := gameserver.CatalogueItemFromTemplate(t, t.SourceURL, false)
		item.ImportURL = t.UpdateURL
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": gameserver.FilterCatalogue(gameserver.MatchCatalogue(items, q), group)})
}

func (s *Server) refreshGameCatalogue(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerCreate)
	if !ok {
		return
	}
	sources := s.catalogueSources(r.Context(), p.User.ClusterID)
	client := gameserver.HTTPClient()
	var remote []gameserver.CatalogueItem
	var failed []string
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		if src.Kind == "github-dir" || strings.Contains(src.URL, "api.github.com") {
			items, err := gameserver.ExpandGithubDir(r.Context(), client, src.URL)
			if err != nil {
				failed = append(failed, src.Name+": "+err.Error())
				continue
			}
			remote = append(remote, items...)
			continue
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  append(gameserver.BuiltinCatalogue(), remote...),
		"errors": failed,
	})
}

func (s *Server) importGameTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerCreate)
	if !ok {
		return
	}
	var req struct {
		URL  string          `json:"url"`
		Egg  json.RawMessage `json:"egg"`
		Name string          `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	var tmpl gameserver.Template
	var err error
	if strings.TrimSpace(req.URL) != "" {
		tmpl, err = gameserver.ImportFromURL(r.Context(), gameserver.HTTPClient(), req.URL)
	} else if len(req.Egg) > 0 {
		tmpl, err = gameserver.ParseEggJSON(req.Egg, "")
	} else {
		writeErr(w, http.StatusBadRequest, "provide a catalogue URL or egg JSON")
		return
	}
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if req.Name != "" {
		tmpl.Name = req.Name
	}
	body, _ := json.Marshal(tmpl)
	if err := s.Store.UpsertGameTemplate(r.Context(), appdb.GameTemplate{
		ID: tmpl.ID, ClusterID: p.User.ClusterID, Body: body, CreatedAt: s.now(), UpdatedAt: s.now(),
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, p.User.ClusterID, p.User.ID, "gameserver.template.import", "ok", tmpl.ID)
	writeJSON(w, http.StatusCreated, tmpl)
}

func (s *Server) listGameSources(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": s.catalogueSources(r.Context(), p.User.ClusterID)})
}

func (s *Server) createGameSource(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerAdmin)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
		URL  string `json:"url"`
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := gameserver.ValidatePublicURL(req.URL); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	id := uuid.NewString()
	src := appdb.GameSource{
		ID: id, ClusterID: p.User.ClusterID, Name: sanitizeGameName(req.Name),
		URL: req.URL, Kind: gameserver.FirstNonEmpty(req.Kind, "url"), Enabled: true, CreatedAt: s.now(),
	}
	if err := s.Store.UpsertGameSource(r.Context(), src); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) deleteGameSource(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerAdmin)
	if !ok {
		return
	}
	if err := s.Store.DeleteGameSource(r.Context(), p.User.ClusterID, r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) catalogueSources(ctx context.Context, clusterID string) []gameserver.Source {
	var out []gameserver.Source
	for _, d := range gameserver.DefaultSources() {
		out = append(out, d)
	}
	rows, _ := s.Store.ListGameSources(ctx, clusterID)
	for _, row := range rows {
		out = append(out, gameserver.Source{
			ID: row.ID, ClusterID: row.ClusterID, Name: row.Name, URL: row.URL, Kind: row.Kind, Enabled: row.Enabled, CreatedAt: row.CreatedAt,
		})
	}
	return out
}

func (s *Server) listGameTemplates(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
		tmpl, err := s.resolveTemplate(r.Context(), p.User.ClusterID, id)
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, templateView(tmpl))
		return
	}
	items := make([]gameTemplateView, 0)
	for _, t := range gameserver.BuiltinTemplates() {
		if !t.Hidden {
			items = append(items, templateView(t))
		}
	}
	stored, _ := s.Store.ListGameTemplates(r.Context(), p.User.ClusterID)
	for _, row := range stored {
		var t gameserver.Template
		if json.Unmarshal(row.Body, &t) == nil {
			items = append(items, templateView(t))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) getGameServerPrefs(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	view, _ := s.Store.GetGameUserPref(r.Context(), p.User.ClusterID, p.User.ID, "view")
	if view == "" {
		view = "grid"
	}
	recents, _ := s.Store.GetGameUserPref(r.Context(), p.User.ClusterID, p.User.ID, "recents")
	favorites, _ := s.Store.GetGameUserPref(r.Context(), p.User.ClusterID, p.User.ID, "favorites")
	writeJSON(w, http.StatusOK, map[string]any{"view": view, "recents": recents, "favorites": favorites})
}

func (s *Server) putGameServerPrefs(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	var req struct {
		View      string  `json:"view"`
		Recents   string  `json:"recents"`
		Favorites *string `json:"favorites"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	switch req.View {
	case "grid", "compact", "list", "large":
		_ = s.Store.SetGameUserPref(r.Context(), p.User.ClusterID, p.User.ID, "view", req.View)
	}
	if req.Recents != "" {
		_ = s.Store.SetGameUserPref(r.Context(), p.User.ClusterID, p.User.ID, "recents", clipGame(req.Recents, 4000))
	}
	if req.Favorites != nil {
		var ids []string
		if *req.Favorites != "" && json.Unmarshal([]byte(*req.Favorites), &ids) != nil {
			writeErr(w, http.StatusBadRequest, "favorites must be a JSON array of template ids")
			return
		}
		_ = s.Store.SetGameUserPref(r.Context(), p.User.ClusterID, p.User.ID, "favorites", clipGame(*req.Favorites, 8000))
	}
	s.getGameServerPrefs(w, r)
}

func (s *Server) gameServerFleet(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerPower)
	if !ok {
		return
	}
	var req struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	var results []map[string]any
	for _, id := range req.IDs {
		row, err := s.Store.GetGameServer(r.Context(), p.User.ClusterID, id)
		if err != nil || row == nil || !s.canGame(r.Context(), p, row, "power") {
			results = append(results, map[string]any{"id": id, "ok": false, "error": "not allowed"})
			continue
		}
		var ferr error
		switch req.Action {
		case "start":
			if prep, err := s.startOrPrepare(r.Context(), s.gameHost(), row); prep {
				results = append(results, map[string]any{"id": id, "ok": err == nil, "status": row.Status})
				continue
			} else {
				ferr = err
			}
		case "stop":
			ferr = s.gameHost().Stop(r.Context(), row.ID)
			row.Status = gameserver.StatusStopped
			row.DesiredPower = "stopped"
		case "restart":
			_ = s.gameHost().Stop(r.Context(), row.ID)
			if prep, err := s.startOrPrepare(r.Context(), s.gameHost(), row); prep {
				results = append(results, map[string]any{"id": id, "ok": err == nil, "status": row.Status})
				continue
			} else {
				ferr = err
			}
		case "backup":
			srv := *row
			_, ferr = s.startGameJob(row.ID, "backup", "Fleet backup", func(ctx context.Context) error {
				_, err := s.snapshotBackup(ctx, srv, "Fleet backup", "fleet")
				return err
			})
		default:
			ferr = fmt.Errorf("unknown fleet action")
		}
		if ferr != nil {
			results = append(results, map[string]any{"id": id, "ok": false, "error": gameserver.HumanError(ferr.Error())})
			continue
		}
		_ = s.Store.UpdateGameServer(r.Context(), *row)
		results = append(results, map[string]any{"id": id, "ok": true, "status": row.Status})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": results})
}

func (s *Server) gameServerConsole(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConsole)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "console")
	if !ok {
		return
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	logs, err := s.gameHost().Logs(r.Context(), row.ID, tail)
	if err != nil {
		writeErr(w, http.StatusBadGateway, gameserver.HumanError(err.Error()))
		return
	}
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	favs, _ := s.Store.ListGameConsoleFavs(r.Context(), row.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"log":       gameserver.RedactLog(logs, env),
		"running":   s.gameHost().Running(r.Context(), row.ID),
		"favorites": favs,
	})
}

func (s *Server) gameServerConsoleSend(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConsole)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "console")
	if !ok {
		return
	}
	var req struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}
	cmd := strings.TrimSpace(req.Command)
	if len(cmd) > 4000 {
		cmd = cmd[:4000]
	}
	if err := s.gameHost().Send(r.Context(), row.ID, cmd); err != nil {
		writeErr(w, http.StatusBadGateway, gameserver.HumanError(err.Error()))
		return
	}
	_ = s.Store.AppendGameConsoleHist(r.Context(), row.ID, cmd)
	s.noteGame(r, p, row.ID, "console", "Console command", clipGame(cmd, 120))
	writeJSON(w, http.StatusOK, map[string]any{"sent": true})
}

func (s *Server) gameServerConsoleHistory(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConsole)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "console")
	if !ok {
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	hist, _ := s.Store.ListGameConsoleHist(r.Context(), row.ID, 200)
	var items []string
	for _, line := range hist {
		if q == "" || strings.Contains(strings.ToLower(line), q) {
			items = append(items, line)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) gameServerConsoleFavCreate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConsole)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "console")
	if !ok {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Command string `json:"command"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if strings.TrimSpace(req.Command) == "" {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}
	fav := appdb.GameConsoleFav{ID: uuid.NewString(), ServerID: row.ID, Name: sanitizeGameName(req.Name), Command: strings.TrimSpace(req.Command)}
	_ = s.Store.UpsertGameConsoleFav(r.Context(), fav)
	writeJSON(w, http.StatusCreated, fav)
}

func (s *Server) gameServerConsoleFavDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConsole)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "console")
	if !ok {
		return
	}
	_ = s.Store.DeleteGameConsoleFav(r.Context(), row.ID, r.PathValue("fid"))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) gameServerFilesList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	rel, err := iojail.CleanRel(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	listing, err := s.gameHost().ListDir(r.Context(), row.ID, rel)
	if err != nil {
		writeErr(w, http.StatusNotFound, "path not found")
		return
	}
	if listing.File {
		writeJSON(w, http.StatusOK, map[string]any{"path": rel, "items": []any{}, "file": true, "size": listing.Size})
		return
	}
	items := make([]map[string]any, 0, len(listing.Items))
	for _, e := range listing.Items {
		items = append(items, map[string]any{"name": e.Name, "dir": e.Dir, "size": e.Size, "modified_at": e.ModifiedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": rel, "items": items})
}

func (s *Server) gameServerFilesRead(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	body, rel, err := s.readGameFile(row, r.URL.Query().Get("path"), 2<<20)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	writeJSON(w, http.StatusOK, map[string]any{"path": rel, "content": gameserver.RedactLog(string(body), env)})
}

func (s *Server) gameServerFilesWrite(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 3<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.writeGameFile(row, req.Path, []byte(req.Content)); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.noteGame(r, p, row.ID, "files.write", "File saved", req.Path)
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "path": req.Path})
}

func (s *Server) gameServerFilesMkdir(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.gameHost().Mkdir(r.Context(), row.ID, req.Path); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"path": req.Path})
}

func (s *Server) gameServerFilesDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.gameHost().Remove(r.Context(), row.ID, req.Path); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.noteGame(r, p, row.ID, "files.delete", "File deleted", req.Path)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) gameServerFilesMove(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.gameHost().Rename(r.Context(), row.ID, req.From, req.To); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moved": true})
}

func (s *Server) gameServerFilesDownload(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	rel, err := iojail.CleanRel(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body, err := s.gameHost().ReadFile(r.Context(), row.ID, rel, 64<<20)
	if err != nil {
		if strings.Contains(err.Error(), "directory") {
			writeErr(w, http.StatusBadRequest, "path is a directory")
			return
		}
		writeErr(w, http.StatusNotFound, "path not found")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(rel)+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(body)
}

func (s *Server) gameServerFilesUpload(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerFiles)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "files")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, gameUploadMax+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "upload must be multipart")
		return
	}
	// The file streams to the server folder as it arrives, so a large map
	// is never held in memory or spooled to a temp folder first. The UI
	// sends "path" before "file".
	rel := ""
	var n int64
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			writeErr(w, http.StatusBadRequest, "file is required")
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "upload is too large or invalid")
			return
		}
		if part.FormName() == "path" {
			v, _ := io.ReadAll(io.LimitReader(part, 4096))
			rel = strings.TrimSpace(string(v))
			continue
		}
		if part.FormName() != "file" {
			continue
		}
		if rel == "" {
			rel = part.FileName()
		}
		if rel == "" {
			writeErr(w, http.StatusBadRequest, "file path is required")
			return
		}
		n, err = s.gameHost().WriteFileFrom(r.Context(), row.ID, rel, part, gameUploadMax)
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) || strings.Contains(err.Error(), "max_bytes") || strings.Contains(err.Error(), "larger than") {
				writeErr(w, http.StatusRequestEntityTooLarge, "upload is larger than 2 GiB")
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		break
	}
	s.noteGame(r, p, row.ID, "files.upload", "File uploaded", rel)
	writeJSON(w, http.StatusCreated, map[string]any{"path": rel, "bytes": n})
}

// gameUploadMax is the largest file the game file manager accepts.
const gameUploadMax int64 = 2 << 30

func (s *Server) readGameFile(row *appdb.GameServer, path string, max int64) ([]byte, string, error) {
	rel, err := iojail.CleanRel(path)
	if err != nil {
		return nil, "", err
	}
	body, err := s.gameHost().ReadFile(context.Background(), row.ID, rel, max)
	if err != nil {
		return nil, "", err
	}
	return body, rel, nil
}

func (s *Server) writeGameFile(row *appdb.GameServer, path string, body []byte) error {
	return s.gameHost().WriteFile(context.Background(), row.ID, path, body)
}

func (s *Server) gameServerStartup(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	tmpl, err := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	vars := make([]map[string]any, 0, len(tmpl.Variables))
	for _, v := range tmpl.Variables {
		val := env[v.Env]
		if v.Secret && val != "" {
			val = "[redacted]"
		}
		vars = append(vars, map[string]any{
			"name": v.Name, "env": v.Env, "description": v.Description, "value": val,
			"default": v.Default, "editable": v.Editable, "viewable": v.Viewable, "required": v.Required,
			"secret": v.Secret, "field_type": v.FieldType,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"startup": row.Startup, "image": row.Image, "image_label": row.ImageLabel, "variables": vars})
}

func (s *Server) putGameServerStartup(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	var req struct {
		Startup    string            `json:"startup"`
		ImageLabel string            `json:"image_label"`
		Env        map[string]string `json:"env"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	tmpl, err := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	for k, v := range req.Env {
		if v == "[redacted]" {
			continue
		}
		env[k] = v
	}
	if req.Startup != "" {
		row.Startup = req.Startup
	}
	if req.ImageLabel != "" {
		row.ImageLabel = req.ImageLabel
		row.Image = tmpl.ImageFor(req.ImageLabel)
	}
	row.EnvJSON = mustJSON(env)
	_ = s.Store.UpdateGameServer(r.Context(), *row)
	s.noteGame(r, p, row.ID, "startup", "Startup updated", "")
	writeJSON(w, http.StatusOK, s.gameJSON(r.Context(), *row, true))
}

func (s *Server) gameServerConfig(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	tmpl, _ := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	files := map[string]string{}
	for _, cf := range tmpl.ConfigFiles {
		if body, _, err := s.readGameFile(row, cf.Path, 1<<20); err == nil {
			files[cf.Path] = string(body)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": tmpl.FriendlyConfig,
		"values":   gameserver.ReadFriendly(tmpl.FriendlyConfig, tmpl.ConfigFiles, files, env),
		"files":    files,
		"env":      gameserver.RedactEnv(env),
	})
}

func (s *Server) putGameServerConfig(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	var req struct {
		Values map[string]string `json:"values"`
		Files  map[string]string `json:"files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	tmpl, _ := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	curFiles := map[string]string{}
	for _, cf := range tmpl.ConfigFiles {
		if body, _, err := s.readGameFile(row, cf.Path, 1<<20); err == nil {
			curFiles[cf.Path] = string(body)
		}
	}
	s.saveConfigSnapshot(row, gameserver.ReadFriendly(tmpl.FriendlyConfig, tmpl.ConfigFiles, curFiles, env), curFiles, env)
	nextFiles, nextEnv, err := gameserver.ApplyFriendly(tmpl.FriendlyConfig, tmpl.ConfigFiles, req.Values, curFiles, env)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	for path, body := range req.Files {
		nextFiles[path] = body
	}
	for path, body := range nextFiles {
		if err := s.writeGameFile(row, path, []byte(body)); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	row.EnvJSON = mustJSON(nextEnv)
	_ = s.Store.UpdateGameServer(r.Context(), *row)
	s.noteGame(r, p, row.ID, "config", "Configuration saved", "")
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "restart": true})
}

func (s *Server) gameServerConfigDiff(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	var req struct {
		Values map[string]string `json:"values"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	tmpl, _ := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	files := map[string]string{}
	for _, cf := range tmpl.ConfigFiles {
		if body, _, err := s.readGameFile(row, cf.Path, 1<<20); err == nil {
			files[cf.Path] = string(body)
		}
	}
	before := gameserver.ReadFriendly(tmpl.FriendlyConfig, tmpl.ConfigFiles, files, env)
	writeJSON(w, http.StatusOK, map[string]any{"changes": gameserver.DiffSettings(tmpl.FriendlyConfig, before, req.Values)})
}

func (s *Server) gameServerConfigRevert(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	snap, err := s.loadConfigSnapshot(row)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no revert point is available")
		return
	}
	for path, body := range snap.Files {
		_ = s.writeGameFile(row, path, []byte(body))
	}
	if snap.Env != nil {
		row.EnvJSON = mustJSON(snap.Env)
		_ = s.Store.UpdateGameServer(r.Context(), *row)
	}
	s.noteGame(r, p, row.ID, "config.revert", "Configuration reverted", "")
	writeJSON(w, http.StatusOK, map[string]any{"reverted": true})
}

type configSnap struct {
	Values map[string]string `json:"values"`
	Files  map[string]string `json:"files"`
	Env    map[string]string `json:"env"`
}

func (s *Server) saveConfigSnapshot(row *appdb.GameServer, values, files, env map[string]string) {
	body, _ := json.Marshal(configSnap{Values: values, Files: files, Env: env})
	_ = s.writeGameFile(row, ".ndl/last-config.json", body)
}

func (s *Server) loadConfigSnapshot(row *appdb.GameServer) (configSnap, error) {
	body, _, err := s.readGameFile(row, ".ndl/last-config.json", 2<<20)
	if err != nil {
		return configSnap{}, err
	}
	var snap configSnap
	if err := json.Unmarshal(body, &snap); err != nil {
		return configSnap{}, err
	}
	return snap, nil
}

func (s *Server) gameServerNetwork(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerNetwork)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "network")
	if !ok {
		return
	}
	var ports []gameserver.Port
	_ = json.Unmarshal(row.PortsJSON, &ports)
	writeJSON(w, http.StatusOK, map[string]any{"ports": ports})
}

func (s *Server) putGameServerNetwork(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerNetwork)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "network")
	if !ok {
		return
	}
	if s.refuseHostedChange(w, r.Context(), row, "given other ports") {
		return
	}
	var req struct {
		Ports []gameserver.Port `json:"ports"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	row.PortsJSON = mustJSON(req.Ports)
	_ = s.Store.UpdateGameServer(r.Context(), *row)
	s.noteGame(r, p, row.ID, "network", "Ports updated", "")
	writeJSON(w, http.StatusOK, map[string]any{"ports": req.Ports})
}

func (s *Server) gameServerResources(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cpus": row.CPUs, "memory_bytes": row.MemoryBytes, "disk_bytes": row.DiskBytes})
}

func (s *Server) putGameServerResources(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	if s.refuseHostedChange(w, r.Context(), row, "resized") {
		return
	}
	var req struct {
		CPUs        int   `json:"cpus"`
		MemoryBytes int64 `json:"memory_bytes"`
		DiskBytes   int64 `json:"disk_bytes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.CPUs > 0 {
		row.CPUs = req.CPUs
	}
	if req.MemoryBytes > 0 {
		row.MemoryBytes = req.MemoryBytes
	}
	if req.DiskBytes > 0 {
		row.DiskBytes = req.DiskBytes
	}
	_ = s.Store.UpdateGameServer(r.Context(), *row)
	s.noteGame(r, p, row.ID, "resources", "Resources updated", "")
	writeJSON(w, http.StatusOK, map[string]any{"cpus": row.CPUs, "memory_bytes": row.MemoryBytes, "disk_bytes": row.DiskBytes})
}

func (s *Server) listGameBackups(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerBackup)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "backup")
	if !ok {
		return
	}
	items, _ := s.Store.ListGameBackups(r.Context(), row.ID)
	if items == nil {
		items = []appdb.GameBackup{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "job": s.gameJobs.job(row.ID)})
}

func (s *Server) createGameBackup(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerBackup)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "backup")
	if !ok {
		return
	}
	var req struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	name := gameserver.FirstNonEmpty(req.Name, "Manual backup")
	reason := gameserver.FirstNonEmpty(req.Reason, "manual")
	srv := *row
	job, err := s.startGameJob(row.ID, "backup", name, func(ctx context.Context) error {
		b, err := s.snapshotBackup(ctx, srv, name, reason)
		if err != nil {
			return err
		}
		s.noteGameCtx(ctx, p, srv.ID, "backup", "Backup created", b.Name)
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) restoreGameBackup(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerBackup)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "backup")
	if !ok {
		return
	}
	b, err := s.Store.GetGameBackup(r.Context(), row.ID, r.PathValue("bid"))
	if err != nil || b == nil {
		writeErr(w, http.StatusNotFound, "backup not found")
		return
	}
	srv, bk := *row, *b
	job, err := s.startGameJob(row.ID, "restore", bk.Name, func(ctx context.Context) error {
		_ = s.gameHost().Stop(ctx, srv.ID)
		s.createRollback(ctx, srv, "pre-restore")
		if err := s.gameHost().RestoreBackup(ctx, srv.ID, bk.ID); err != nil {
			return err
		}
		s.noteGameCtx(ctx, p, srv.ID, "backup.restore", "Backup restored", bk.Name)
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job, "id": bk.ID})
}

func (s *Server) deleteGameBackup(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerBackup)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "backup")
	if !ok {
		return
	}
	b, err := s.Store.GetGameBackup(r.Context(), row.ID, r.PathValue("bid"))
	if err != nil || b == nil {
		writeErr(w, http.StatusNotFound, "backup not found")
		return
	}
	_ = s.gameHost().DeleteBackup(r.Context(), row.ID, b.ID)
	_ = s.Store.DeleteGameBackup(r.Context(), row.ID, b.ID)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) getGameBackupScope(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerBackup)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "backup")
	if !ok {
		return
	}
	scope, err := s.gameHost().BackupScope(r.Context(), row.ID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, gameserver.HumanError(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, scope)
}

func (s *Server) putGameBackupScope(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerBackup)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "backup")
	if !ok {
		return
	}
	var req gameserver.BackupScope
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	clean, err := gameserver.CleanBackupScope(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	scope, err := s.gameHost().SetBackupScope(r.Context(), row.ID, clean)
	if err != nil {
		writeErr(w, http.StatusBadGateway, gameserver.HumanError(err.Error()))
		return
	}
	detail := "Whole server folder"
	if scope.Scoped() {
		detail = strings.Join(scope.Include, ", ")
	}
	s.noteGame(r, p, row.ID, "backup.scope", "Backup scope changed", clipGame(detail, 500))
	writeJSON(w, http.StatusOK, scope)
}

func (s *Server) snapshotBackup(ctx context.Context, row appdb.GameServer, name, reason string) (*appdb.GameBackup, error) {
	// A backup that has started always finishes and is recorded, even
	// when the request that asked for it goes away; otherwise the agent
	// leaves an archive behind that nothing lists or deletes.
	ctx = context.WithoutCancel(ctx)
	id := uuid.NewString()
	file, err := s.gameHost().Backup(ctx, row.ID, id)
	if err != nil {
		return nil, err
	}
	b := appdb.GameBackup{ID: id, ServerID: row.ID, Name: name, Reason: reason, Path: file.Path, Bytes: file.Bytes, CreatedAt: s.now()}
	if err := s.Store.CreateGameBackup(ctx, b); err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Server) listGameSchedules(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerSchedule)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "schedule")
	if !ok {
		return
	}
	items, _ := s.Store.ListGameSchedules(r.Context(), row.ID)
	now := s.now()
	out := make([]map[string]any, 0, len(items))
	for _, sch := range items {
		var last *time.Time
		if !sch.LastRun.IsZero() {
			l := sch.LastRun
			last = &l
		}
		valid := ""
		if _, err := parseGameSchedule(sch.Cron); err != nil {
			valid = err.Error()
		}
		out = append(out, map[string]any{
			"id": sch.ID, "server_id": sch.ServerID, "name": sch.Name, "action": sch.Action, "cron": sch.Cron,
			"payload": sch.Payload, "enabled": sch.Enabled, "created_at": sch.CreatedAt,
			"last_run": last, "next_run": gameScheduleNext(sch, now), "error": valid,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) createGameSchedule(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerSchedule)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "schedule")
	if !ok {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Action  string `json:"action"`
		Cron    string `json:"cron"`
		Payload string `json:"payload"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	switch req.Action {
	case "start", "stop", "restart", "backup", "command":
	default:
		writeErr(w, http.StatusBadRequest, "action must be start, stop, restart, backup, or command")
		return
	}
	sch := appdb.GameSchedule{
		ID: uuid.NewString(), ServerID: row.ID, Name: sanitizeGameName(req.Name),
		Action: req.Action, Cron: strings.TrimSpace(req.Cron), Payload: req.Payload, Enabled: true, CreatedAt: s.now(),
	}
	if sch.Cron == "" {
		sch.Cron = "nightly"
	}
	if _, err := parseGameSchedule(sch.Cron); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if sch.Action == "backup" && strings.TrimSpace(sch.Payload) != "" && scheduleKeep(sch.Payload) == 0 && strings.TrimSpace(strings.TrimPrefix(sch.Payload, "keep=")) != "0" {
		writeErr(w, http.StatusBadRequest, "keep must be a number of backups (0 keeps them all)")
		return
	}
	if err := s.Store.CreateGameSchedule(r.Context(), sch); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sch)
}

func (s *Server) deleteGameSchedule(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerSchedule)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "schedule")
	if !ok {
		return
	}
	if err := s.Store.DeleteGameSchedule(r.Context(), row.ID, r.PathValue("sid")); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) listGameContent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	if !s.serverHasContent(row) {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "supported": false})
		return
	}
	rows, _ := s.Store.ListGameContent(r.Context(), row.ID)
	items := make([]gameserver.ContentItem, 0, len(rows))
	for _, c := range rows {
		var item gameserver.ContentItem
		if json.Unmarshal(c.Body, &item) == nil {
			item.ID = c.ID
			item.ServerID = row.ID
			items = append(items, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "supported": true})
}

func (s *Server) searchGameContent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	tmpl, err := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	if err != nil || tmpl.Content.Provider == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "supported": false})
		return
	}
	prov, spec := s.contentProvider(r.Context(), p.User.ClusterID, tmpl.Content, r.URL.Query().Get("source"))
	if prov == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "supported": spec.Provider == "local", "provider": spec.Provider})
		return
	}
	if cf, ok := prov.(gameserver.CurseForge); ok && cf.Key == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}, "supported": true, "provider": spec.Provider, "needs_key": true})
		return
	}
	items, err := prov.Search(r.Context(), spec, r.URL.Query().Get("q"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, gameserver.HumanError(err.Error()))
		return
	}
	if items == nil {
		items = []gameserver.ContentItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "supported": true, "provider": spec.Provider, "kind": spec.Kind, "loader": spec.Loader, "sources": contentSources(spec)})
}

func (s *Server) installGameContent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	var req struct {
		ExternalID   string `json:"external_id"`
		Version      string `json:"version"`
		Dependencies bool   `json:"install_dependencies"`
		Source       string `json:"source"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	tmpl, err := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	if err != nil || tmpl.Content.Provider == "" {
		writeErr(w, http.StatusUnprocessableEntity, "this server has no content catalogue")
		return
	}
	prov, spec := s.contentProvider(r.Context(), p.User.ClusterID, tmpl.Content, req.Source)
	if prov == nil {
		writeErr(w, http.StatusUnprocessableEntity, "this content source is local upload only")
		return
	}
	s.createRollback(r.Context(), *row, "pre-content")
	item, raw, err := prov.Resolve(r.Context(), spec, req.ExternalID, req.Version)
	if err != nil {
		writeErr(w, http.StatusBadGateway, gameserver.HumanError(err.Error()))
		return
	}
	item.Enabled = true
	item.InstalledAt = s.now()
	item.ID = uuid.NewString()
	if err := s.gameHost().Extract(r.Context(), row.ID, tmpl.Content.InstallDir, raw, item.Filename); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.Store.UpsertGameContent(r.Context(), appdb.GameContent{ID: item.ID, ServerID: row.ID, Body: mustJSON(item), CreatedAt: s.now()})
	var missing []string
	if req.Dependencies {
		for _, dep := range item.Dependencies {
			depItem, depRaw, derr := prov.Resolve(r.Context(), spec, dep, "latest")
			name := gameserver.SafeContentName(depItem.Filename)
			if derr != nil || name == "" {
				missing = append(missing, dep)
				continue
			}
			// Keep the dependency's real file name: a loader only reads .jar files.
			if err := s.gameHost().Extract(r.Context(), row.ID, tmpl.Content.InstallDir, depRaw, name); err != nil {
				missing = append(missing, dep)
				continue
			}
			depItem.Enabled = true
			depItem.InstalledAt = s.now()
			depItem.ID = uuid.NewString()
			depItem.Name = firstNonEmpty(depItem.Name, name)
			_ = s.Store.UpsertGameContent(r.Context(), appdb.GameContent{ID: depItem.ID, ServerID: row.ID, Body: mustJSON(depItem), CreatedAt: s.now()})
		}
	} else {
		missing = item.Dependencies
	}
	s.noteGame(r, p, row.ID, "content.install", "Installed "+item.Name, item.Version)
	writeJSON(w, http.StatusCreated, map[string]any{"item": item, "missing_dependencies": missing})
}

func (s *Server) uploadGameContent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	tmpl, _ := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	if tmpl.Content.InstallDir == "" {
		writeErr(w, http.StatusUnprocessableEntity, "this server does not accept uploaded content")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "upload is too large or invalid")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, 64<<20+1))
	if err != nil || int64(len(body)) > 64<<20 {
		writeErr(w, http.StatusBadRequest, "upload is too large")
		return
	}
	name := gameserver.SafeContentName(hdr.Filename)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "file name is not allowed")
		return
	}
	s.createRollback(r.Context(), *row, "pre-upload")
	if err := s.gameHost().Extract(r.Context(), row.ID, tmpl.Content.InstallDir, body, name); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	item := gameserver.ContentItem{
		ID: uuid.NewString(), ServerID: row.ID, Provider: "local", Name: name, Filename: name, Enabled: true, InstalledAt: s.now(),
	}
	_ = s.Store.UpsertGameContent(r.Context(), appdb.GameContent{ID: item.ID, ServerID: row.ID, Body: mustJSON(item), CreatedAt: s.now()})
	s.noteGame(r, p, row.ID, "content.upload", "Uploaded "+name, "")
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) bulkGameContent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	var req struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	for _, id := range req.IDs {
		switch req.Action {
		case "enable":
			s.setContentEnabled(r.Context(), row, id, true)
		case "disable":
			s.setContentEnabled(r.Context(), row, id, false)
		case "uninstall":
			s.removeContent(r.Context(), row, id)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) enableGameContent(w http.ResponseWriter, r *http.Request) {
	s.toggleGameContent(w, r, true)
}
func (s *Server) disableGameContent(w http.ResponseWriter, r *http.Request) {
	s.toggleGameContent(w, r, false)
}

func (s *Server) toggleGameContent(w http.ResponseWriter, r *http.Request, enabled bool) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	if err := s.setContentEnabled(r.Context(), row, r.PathValue("cid"), enabled); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled})
}

func (s *Server) updateGameContent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	cur, err := s.Store.GetGameContent(r.Context(), row.ID, r.PathValue("cid"))
	if err != nil || cur == nil {
		writeErr(w, http.StatusNotFound, "content not found")
		return
	}
	var item gameserver.ContentItem
	_ = json.Unmarshal(cur.Body, &item)
	tmpl, _ := s.resolveTemplate(r.Context(), p.User.ClusterID, row.TemplateID)
	prov := gameserver.ProviderFor(tmpl.Content)
	if prov == nil || item.ExternalID == "" {
		writeErr(w, http.StatusUnprocessableEntity, "this item cannot be updated from a catalogue")
		return
	}
	next, raw, err := prov.Resolve(r.Context(), tmpl.Content, item.ExternalID, "latest")
	if err != nil {
		writeErr(w, http.StatusBadGateway, gameserver.HumanError(err.Error()))
		return
	}
	warn := ""
	if len(item.GameVersions) > 0 && len(next.GameVersions) > 0 && !overlap(item.GameVersions, next.GameVersions) {
		warn = "The new version lists different game versions than the installed copy."
	}
	s.createRollback(r.Context(), *row, "pre-update")
	_ = s.gameHost().Extract(r.Context(), row.ID, tmpl.Content.InstallDir, raw, next.Filename)
	next.ID = item.ID
	next.Enabled = item.Enabled
	next.InstalledAt = s.now()
	_ = s.Store.UpsertGameContent(r.Context(), appdb.GameContent{ID: item.ID, ServerID: row.ID, Body: mustJSON(next)})
	writeJSON(w, http.StatusOK, map[string]any{"item": next, "warning": warn})
}

func (s *Server) uninstallGameContent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	if err := s.removeContent(r.Context(), row, r.PathValue("cid")); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) setContentEnabled(ctx context.Context, row *appdb.GameServer, id string, enabled bool) error {
	cur, err := s.Store.GetGameContent(ctx, row.ID, id)
	if err != nil || cur == nil {
		return fmt.Errorf("content not found")
	}
	var item gameserver.ContentItem
	_ = json.Unmarshal(cur.Body, &item)
	tmpl, _ := s.resolveTemplate(ctx, row.ClusterID, row.TemplateID)
	if item.Filename != "" && tmpl.Content.InstallDir != "" {
		from := filepath.ToSlash(filepath.Join(tmpl.Content.InstallDir, item.Filename))
		if enabled {
			_ = s.gameHost().Rename(ctx, row.ID, from+".disabled", from)
		} else {
			_ = s.gameHost().Rename(ctx, row.ID, from, from+".disabled")
		}
	}
	item.Enabled = enabled
	return s.Store.UpsertGameContent(ctx, appdb.GameContent{ID: id, ServerID: row.ID, Body: mustJSON(item)})
}

func (s *Server) removeContent(ctx context.Context, row *appdb.GameServer, id string) error {
	cur, err := s.Store.GetGameContent(ctx, row.ID, id)
	if err != nil || cur == nil {
		return fmt.Errorf("content not found")
	}
	var item gameserver.ContentItem
	_ = json.Unmarshal(cur.Body, &item)
	tmpl, _ := s.resolveTemplate(ctx, row.ClusterID, row.TemplateID)
	if item.Filename != "" && tmpl.Content.InstallDir != "" {
		_ = s.gameHost().Remove(ctx, row.ID, filepath.ToSlash(filepath.Join(tmpl.Content.InstallDir, item.Filename)))
		_ = s.gameHost().Remove(ctx, row.ID, filepath.ToSlash(filepath.Join(tmpl.Content.InstallDir, item.Filename+".disabled")))
	}
	return s.Store.DeleteGameContent(ctx, row.ID, id)
}

func (s *Server) listGameContentProfiles(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	items, _ := s.Store.ListGameContentProfiles(r.Context(), row.ID)
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createGameContentProfile(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerContent)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "content")
	if !ok {
		return
	}
	var req struct {
		Name  string   `json:"name"`
		Items []string `json:"items"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	prof := appdb.GameContentProfile{ID: uuid.NewString(), ServerID: row.ID, Name: sanitizeGameName(req.Name), Items: mustJSON(req.Items), CreatedAt: s.now()}
	_ = s.Store.UpsertGameContentProfile(r.Context(), prof)
	writeJSON(w, http.StatusCreated, prof)
}

func (s *Server) listGameUsers(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerUsers)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "users")
	if !ok {
		return
	}
	items, _ := s.Store.ListGameACL(r.Context(), row.ID)
	out := make([]map[string]any, 0, len(items))
	for _, a := range items {
		u, _ := s.Store.GetUser(r.Context(), a.UserID)
		name := a.UserID
		if u != nil {
			name = u.Username
		}
		var grants []string
		_ = json.Unmarshal(a.Grants, &grants)
		out = append(out, map[string]any{"user_id": a.UserID, "username": name, "grants": grants, "created_at": a.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "owner_user_id": row.OwnerUserID})
}

func (s *Server) createGameUser(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerUsers)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "users")
	if !ok {
		return
	}
	var req struct {
		Username string   `json:"username"`
		UserID   string   `json:"user_id"`
		Grants   []string `json:"grants"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	userID := req.UserID
	if userID == "" && req.Username != "" {
		u, _ := s.Store.GetUserByName(r.Context(), p.User.ClusterID, req.Username)
		if u == nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		userID = u.ID
	}
	if userID == "" {
		writeErr(w, http.StatusBadRequest, "username is required")
		return
	}
	acl := appdb.GameACL{ServerID: row.ID, UserID: userID, Grants: mustJSON(req.Grants), CreatedAt: s.now()}
	if err := s.Store.UpsertGameACL(r.Context(), acl); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.noteGame(r, p, row.ID, "users", "Access granted", userID)
	writeJSON(w, http.StatusCreated, map[string]any{"user_id": userID, "grants": req.Grants})
}

func (s *Server) deleteGameUser(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerUsers)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "users")
	if !ok {
		return
	}
	_ = s.Store.DeleteGameACL(r.Context(), row.ID, r.PathValue("uid"))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) gameServerActivity(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "view")
	if !ok {
		return
	}
	items, _ := s.Store.ListGameEvents(r.Context(), p.User.ClusterID, row.ID, 100)
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) getGameNotes(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "view")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": row.Notes})
}

func (s *Server) putGameNotes(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerConfig)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "config")
	if !ok {
		return
	}
	var req struct {
		Notes string `json:"notes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	row.Notes = req.Notes
	_ = s.Store.UpdateGameServer(r.Context(), *row)
	writeJSON(w, http.StatusOK, map[string]any{"notes": row.Notes})
}

func (s *Server) gameServerDiagnostics(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "view")
	if !ok {
		return
	}
	env := map[string]string{}
	_ = json.Unmarshal(row.EnvJSON, &env)
	events, _ := s.Store.ListGameEvents(r.Context(), p.User.ClusterID, row.ID, 20)
	logs, _ := s.gameHost().Logs(r.Context(), row.ID, 80)
	recent := make([]map[string]any, 0, len(events))
	for _, ev := range events {
		recent = append(recent, map[string]any{
			"at":      ev.CreatedAt,
			"kind":    ev.Kind,
			"summary": gameserver.RedactLog(ev.Summary, env),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       row.Status,
		"error_human":  humanGameError(*row),
		"error_raw":    gameserver.RedactLog(row.ErrorRaw, env),
		"install_log":  gameserver.RedactLog(row.InstallLog, env),
		"console":      gameserver.RedactLog(logs, env),
		"recent":       recent,
		"image":        row.Image,
		"cpus":         row.CPUs,
		"memory_bytes": row.MemoryBytes,
	})
}

func (s *Server) gameServerTuning(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireGameFeature(w, r, rbac.GameServerRead)
	if !ok {
		return
	}
	row, ok := s.loadGame(w, r, p, "view")
	if !ok {
		return
	}
	mem := gameserver.MemoryMB(row.MemoryBytes)
	var recs []map[string]any
	if hasCapJSON(row.Capabilities, gameserver.CapJava) && mem < 1024 {
		recs = append(recs, map[string]any{"id": "ram", "title": "Raise RAM", "detail": "Java servers usually need at least 1 GiB. 2 GiB is a safer default for plugins.", "severity": "warn"})
	}
	if hasCapJSON(row.Capabilities, gameserver.CapPlugins) && mem < 2048 {
		recs = append(recs, map[string]any{"id": "plugins", "title": "Plugins need headroom", "detail": "Installed plugins share the same Java heap. Keep SERVER_MEMORY below the allocated RAM.", "severity": "info"})
	}
	if row.CPUs < 2 && hasCapJSON(row.Capabilities, gameserver.CapPlayers) {
		recs = append(recs, map[string]any{"id": "cpu", "title": "Consider 2 CPUs", "detail": "Player simulation and world saving share one core on this allocation.", "severity": "info"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": recs, "applied": false})
}

func (s *Server) serverHasContent(row *appdb.GameServer) bool {
	return hasCapJSON(row.Capabilities, gameserver.CapMods) || hasCapJSON(row.Capabilities, gameserver.CapPlugins) || hasCapJSON(row.Capabilities, gameserver.CapWorkshop) || hasCapJSON(row.Capabilities, gameserver.CapWorlds)
}

func overlap(a, b []string) bool {
	seen := map[string]struct{}{}
	for _, x := range a {
		seen[x] = struct{}{}
	}
	for _, x := range b {
		if _, ok := seen[x]; ok {
			return true
		}
	}
	return false
}
