package gateway

import "net/http"

// securityHeaders sets the response headers every response carries. Ported
// from upstream keirouter 348b522 (without the dashboard CSP):
//
//   - X-Content-Type-Options stops browsers from sniffing JSON or text into HTML.
//   - X-Frame-Options keeps the console out of foreign frames (clickjacking).
//   - Referrer-Policy keeps console URLs out of Referer headers.
//   - X-Robots-Tag keeps search engines from indexing a reachable instance.
//   - Strict-Transport-Security is only sent over HTTPS, so plain-HTTP local
//     installs are not pinned to a scheme they lack.
//
// The values are shared, pre-built slices assigned under canonical keys, so
// the hot path does no per-request allocation.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h["X-Content-Type-Options"] = hdrNosniff
		h["X-Frame-Options"] = hdrFrameDeny
		h["Referrer-Policy"] = hdrNoReferrer
		h["X-Robots-Tag"] = hdrNoIndex
		if s.sessionCookieSecure(r) {
			h["Strict-Transport-Security"] = hdrHSTS
		}
		next.ServeHTTP(w, r)
	})
}

var (
	hdrNosniff    = []string{"nosniff"}
	hdrFrameDeny  = []string{"DENY"}
	hdrNoReferrer = []string{"no-referrer"}
	hdrNoIndex    = []string{"noindex, nofollow, noarchive"}
	hdrHSTS       = []string{"max-age=31536000"}
)

// robotsTxt tells well-behaved crawlers to skip the whole instance. Without it
// the SPA fallback answers /robots.txt with index.html and a 200.
const robotsTxt = "User-agent: *\nDisallow: /\n"

func serveRobots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(robotsTxt))
}
