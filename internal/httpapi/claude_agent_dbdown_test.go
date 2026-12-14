package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/no-dal/ndl-ce/internal/appdb"
)

// downStore is a database that is not reachable (restarting for an update).
type downStore struct{ appdb.Store }

func (downStore) GetCluster(context.Context) (*appdb.Cluster, error) {
	return nil, errors.New("dial unix /var/run/postgresql/.s.PGSQL.5432: connect: no such file or directory")
}

// An agent call while the database is down is not a bad token: the agent
// is told to retry, not that its token is invalid.
func TestClaudeAgentAPIDatabaseDown(t *testing.T) {
	s, mem, _ := testServer(t)
	s.Store = downStore{mem}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/claude-agent/api/containers/zzl/exec", nil)
	req.Header.Set("Authorization", "Bearer "+caTokenPrefix+"0123")
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable || res.Header.Get("Retry-After") == "" {
		t.Fatalf("database down = %d %q", res.StatusCode, res.Header.Get("Retry-After"))
	}
}
