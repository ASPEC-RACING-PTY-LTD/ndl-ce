package httpapi

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSetupClaimLimitsWrongTokens(t *testing.T) {
	s, _, token := testServer(t)
	h := s.Handler()
	claim := func(remote, xff, tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/setup/claim", strings.NewReader(`{"token":"`+tok+`","username":"admin","password":"correct-horse"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = remote
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for i := 0; i < claimFailsPerIP; i++ {
		if rec := claim("203.0.113.5:4000", "", "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("guess %d = %d", i, rec.Code)
		}
	}
	// The guesser is cut off, even with the right token.
	if rec := claim("203.0.113.5:4000", "", token); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("over the limit = %d %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// Relayed through a local proxy is not local: it is limited too.
	for i := 0; i < claimFailsPerIP; i++ {
		claim("127.0.0.1:5000", "198.51.100.1", "wrong")
	}
	if rec := claim("127.0.0.1:5000", "198.51.100.1", token); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("relayed over the limit = %d", rec.Code)
	}
	// Many addresses together hit the overall limit.
	for i := 0; i < claimFailsOverall; i++ {
		claim(fmt.Sprintf("192.0.2.%d:4000", i+1), "", "wrong")
	}
	if rec := claim("192.0.2.200:4000", "", token); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("overall limit = %d", rec.Code)
	}
	// The owner on the host itself can still claim.
	if rec := claim("127.0.0.1:5000", "", token); rec.Code != http.StatusOK {
		t.Fatalf("local claim = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRefusedRequestsAreLogged(t *testing.T) {
	s, _, _ := testServer(t)
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	h := s.Handler()
	for _, path := range []string{"/api/v1/me", "/api/v1/users?token=secret-value"} {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "203.0.113.7:999"
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	out := buf.String()
	if !strings.Contains(out, `http denied 401 GET "/api/v1/users" from 203.0.113.7`) || strings.Contains(out, "secret-value") || strings.Contains(out, `"/api/v1/me"`) {
		t.Fatalf("log = %q", out)
	}
}
