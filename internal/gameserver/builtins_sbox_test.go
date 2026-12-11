package gameserver

import (
	"strings"
	"testing"
)

// The s&box template keeps what was checked by installing and starting the
// real server: app 1892930, ./sbox-server, fontconfig and ICU, +game with a
// map package, and the "Server started!" line.
func TestSboxTemplate(t *testing.T) {
	tmpl, ok := builtinLookup()["ndl-sbox"]
	if !ok {
		t.Fatal("ndl-sbox is not a built-in template")
	}
	app := ""
	for _, v := range tmpl.Variables {
		if v.Env == "SRCDS_APPID" {
			app = v.Default
		}
	}
	if app != "1892930" || tmpl.InstallBuiltin != "steamcmd" {
		t.Fatalf("app %q installer %q", app, tmpl.InstallBuiltin)
	}
	for _, want := range []string{"./sbox-server", "+game {{GAME_PACKAGE}} {{MAP_PACKAGE}}", "+port {{SERVER_PORT}}", "+net_query_port {{QUERY_PORT}}", "+net_game_server_token"} {
		if !strings.Contains(tmpl.Startup, want) {
			t.Fatalf("startup lacks %q: %s", want, tmpl.Startup)
		}
	}
	if strings.Join(tmpl.Dependencies, ",") != "libfontconfig1,libicu76" || tmpl.Done != "Server started!" || tmpl.DefaultDiskMB < 16384 {
		t.Fatalf("deps %v done %q disk %d", tmpl.Dependencies, tmpl.Done, tmpl.DefaultDiskMB)
	}
	env := map[string]string{"GAME_PACKAGE": "facepunch.sandbox", "MAP_PACKAGE": "facepunch.flatgrass", "SERVER_NAME": "Aspec", "SERVER_PORT": "27015", "QUERY_PORT": "27016"}
	got := ExpandStartup(tmpl.Startup, env, 4096, 27015)
	if !strings.Contains(got, `+game facepunch.sandbox facepunch.flatgrass +hostname "Aspec" +port 27015 +net_query_port 27016`) {
		t.Fatalf("expanded startup: %s", got)
	}
}
