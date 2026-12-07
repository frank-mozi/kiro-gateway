package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mydisha/keirouter/backend/internal/config"
)

// Ported from upstream keirouter 348b522: cloudflared and Tailscale Funnel
// forward internet clients from 127.0.0.1, so a loopback peer alone let the
// public reach /api whenever a tunnel was on.
func TestLoopbackOnlyRejectsTunnelAndProxyTraffic(t *testing.T) {
	srv := newAuthGateway(t, config.Default())
	status := func(mutate func(*http.Request)) int {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/auth/status", nil)
		require.NoError(t, err)
		mutate(req)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		return resp.StatusCode
	}
	require.Equal(t, http.StatusOK, status(func(*http.Request) {}), "direct local request")
	require.Equal(t, http.StatusOK, status(func(r *http.Request) { r.Host = "localhost:20180" }))
	require.Equal(t, http.StatusOK, status(func(r *http.Request) { r.Host = "[::1]:20180" }))
	for _, h := range []string{"Cf-Connecting-Ip", "Cf-Ray", "Tailscale-Funnel-Request", "X-Forwarded-For", "X-Real-Ip", "Forwarded"} {
		require.Equal(t, http.StatusForbidden, status(func(r *http.Request) { r.Header.Set(h, "203.0.113.7") }), h)
	}
	// DNS rebinding: a hostile name that re-resolved to 127.0.0.1 keeps its own Host.
	require.Equal(t, http.StatusForbidden, status(func(r *http.Request) { r.Host = "evil.example:20180" }))
	require.Equal(t, http.StatusForbidden, status(func(r *http.Request) { r.Host = "localhost.evil.example" }))
}

func TestLoopbackOnlyOffAllowsRemote(t *testing.T) {
	cfg := config.Default()
	cfg.Security.BindLoopbackOnly = false
	srv := newAuthGateway(t, cfg)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/auth/status", nil)
	req.Host = "gateway.example.com"
	req.Header.Set("Cf-Connecting-Ip", "203.0.113.7")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestIsLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"": true, "localhost": true, "LOCALHOST:20180": true, "localhost.": true,
		"ui.localhost:5173": true, "127.0.0.1:20180": true, "127.8.9.1": true,
		"[::1]:20180": true, "::1": true,
		"10.0.0.5:20180": false, "evil.example": false, "localhost.evil": false, "0.0.0.0:20180": false,
	} {
		require.Equal(t, want, isLoopbackHost(host), host)
	}
}

func TestSecurityHeadersAndRobots(t *testing.T) {
	srv := newAuthGateway(t, config.Default())
	for _, p := range []string{"/v1", "/healthz", "/api/auth/status", "/robots.txt"} {
		resp, err := http.Get(srv.URL + p)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"), p)
		require.Equal(t, "DENY", resp.Header.Get("X-Frame-Options"), p)
		require.Equal(t, "no-referrer", resp.Header.Get("Referrer-Policy"), p)
		require.Contains(t, resp.Header.Get("X-Robots-Tag"), "noindex", p)
		require.Empty(t, resp.Header.Get("Strict-Transport-Security"), "plain HTTP must not pin HTTPS: "+p)
	}
	resp, err := http.Get(srv.URL + "/robots.txt")
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Contains(t, resp.Header.Get("Content-Type"), "text/plain")
}

func TestSecurityHeadersHSTSOnlyOverHTTPS(t *testing.T) {
	s := &Server{cfg: config.Default()}
	h := s.securityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	h.ServeHTTP(rec, req)
	require.Contains(t, rec.Header().Get("Strict-Transport-Security"), "max-age=")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	require.Empty(t, rec.Header().Get("Strict-Transport-Security"))
}

// path.Clean ignores "\", which filepath.Join on Windows treats as a
// separator, so /..%5c..%5cfile escaped the build directory.
func TestStaticHandlerRejectsBackslashTraversal(t *testing.T) {
	root := t.TempDir()
	dist := filepath.Join(root, "dist")
	require.NoError(t, os.MkdirAll(dist, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dist, "index.html"), []byte("<title>Kiro Gateway</title>"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "master.key"), []byte("TOP-SECRET"), 0o600))
	h := newStaticHandler(dist)
	for _, target := range []string{"/..%5cmaster.key", "/..%5c..%5cmaster.key", "/assets%5c..%5c..%5cmaster.key", "/x%00.js"} {
		rec := serveStatic(h, target, "")
		require.Equal(t, http.StatusNotFound, rec.Code, target)
		require.NotContains(t, rec.Body.String(), "TOP-SECRET", target)
	}
	rec := serveStatic(h, "/providers/openai", "")
	require.Equal(t, http.StatusOK, rec.Code, "client-side routes still fall back to the SPA")
}

func TestPathInside(t *testing.T) {
	dir := filepath.Join(string(filepath.Separator), "srv", "dist")
	require.True(t, pathInside(dir, dir))
	require.True(t, pathInside(dir, filepath.Join(dir, "index.html")))
	require.True(t, pathInside(dir, filepath.Join(dir, "..dots", "x")))
	require.False(t, pathInside(dir, filepath.Join(dir, "..", "master.key")))
	require.False(t, pathInside(dir, filepath.Join(string(filepath.Separator), "etc", "passwd")))
}
