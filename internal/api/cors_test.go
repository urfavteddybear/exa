package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"exa/internal/auth"
	"exa/internal/db"
)

func newCORSTestRouter(t *testing.T, origins string) http.Handler {
	t.Helper()
	store, err := db.OpenPath(filepath.Join(t.TempDir(), "cors.db"))
	if err != nil {
		t.Fatalf("OpenPath: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewRouter(RouterConfig{Store: store, Auth: auth.NewService(store), CORSAllowedOrigins: origins})
}

func corsGet(h http.Handler, path, origin string) http.Header {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Header()
}

func TestCORS(t *testing.T) {
	const site = "https://portfolio.example"
	publicPaths := []string{"/api/v1/health", "/api/v1/status", "/api/v1/status/default/incidents", "/api/v1/status/feed.rss", "/api/v1/badge/x/status.svg"}

	t.Run("disabled by default", func(t *testing.T) {
		h := newCORSTestRouter(t, "")
		if got := corsGet(h, "/api/v1/status", site).Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no CORS header, got %q", got)
		}
	})

	t.Run("allowlist", func(t *testing.T) {
		h := newCORSTestRouter(t, " https://Portfolio.example/ , https://other.example")
		for _, p := range publicPaths {
			hdr := corsGet(h, p, site)
			if hdr.Get("Access-Control-Allow-Origin") != site || hdr.Get("Vary") != "Origin" {
				t.Fatalf("%s: expected allowed origin echoed with Vary, got %v", p, hdr)
			}
		}
		if got := corsGet(h, "/api/v1/status", "https://evil.example").Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("unlisted origin must not be allowed, got %q", got)
		}
	})

	t.Run("wildcard", func(t *testing.T) {
		h := newCORSTestRouter(t, "*")
		if got := corsGet(h, "/api/v1/status", "https://anything.example").Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("expected *, got %q", got)
		}
	})

	t.Run("never on authenticated or mutating endpoints", func(t *testing.T) {
		h := newCORSTestRouter(t, "*")
		for _, p := range []string{"/api/v1/monitors", "/api/v1/auth/me", "/api/v1/settings", "/metrics", "/api/v1/setup/status"} {
			hdr := corsGet(h, p, site)
			if hdr.Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("%s must not send CORS headers", p)
			}
		}
		if corsGet(h, "/api/v1/status", site).Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal("credentials must never be allowed cross-origin")
		}
	})
}
