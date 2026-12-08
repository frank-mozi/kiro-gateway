package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/mydisha/keirouter/backend/internal/core"
	"github.com/mydisha/keirouter/backend/internal/identity"
	"github.com/mydisha/keirouter/backend/internal/pipeline"
	"github.com/mydisha/keirouter/backend/internal/store"
)

// ctxKey is an unexported context key type to avoid collisions.
type ctxKey int

const apiKeyCtxKey ctxKey = iota

// authedKey returns the authenticated API key record from the request context.
func authedKey(ctx context.Context) (store.APIKey, bool) {
	k, ok := ctx.Value(apiKeyCtxKey).(store.APIKey)
	return k, ok
}

// authMiddleware authenticates the inbound API key from the Authorization
// header (Bearer) or the x-api-key header, attaching the key record to context.
// It rejects unauthenticated requests with 401.
//
// It also opens the request's console trace and guarantees the request ends
// with exactly one summary line on the dashboard console, even when a handler
// returns early without logging (the status and error body are captured).
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tr := newReqTrace(s.consoleLog, r)
		tr.base.Client = detectClient(r)
		ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)
		tap := &errorTap{ww: ww}
		ww.Tee(tap)
		r = r.WithContext(pipeline.WithObserver(r.Context(), tr))

		returned := false
		defer func() {
			if !returned {
				// Panicking: record it and let Recoverer answer the client.
				tr.reject(http.StatusInternalServerError, "Crashed · handler panicked",
					"", "Kiro Gateway hit an unexpected error while handling this request. The server log has the stack trace.")
				return
			}
			tr.settle(ww.Status(), tap.buf)
		}()
		s.authenticate(ww, r, tr, next)
		returned = true
	})
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request, tr *reqTrace, next http.Handler) {
	token := extractToken(r)
	if token == "" {
		tr.reject(http.StatusUnauthorized, "Rejected · missing API key",
			fmt.Sprintf("IP: %s", extractIP(r)),
			"The request had no Authorization: Bearer or x-api-key header. Configure the client with a Kiro Gateway API key.")
		writeError(w, http.StatusUnauthorized, "missing API key")
		return
	}

	// The key is checked before the per-IP failure limit so a valid key always
	// gets through: clients behind one proxy, or several local tools, share an
	// IP, and one of them sending a stale key must not lock the others out.
	key, err := s.identity.Authenticate(r.Context(), token)
	if err != nil {
		if errors.Is(err, identity.ErrUnauthorized) {
			if s.authFailureBlocked(w, r) {
				tr.reject(http.StatusTooManyRequests, "Rejected · too many failed logins from this IP",
					fmt.Sprintf("Key: %s\nIP: %s", maskToken(token), extractIP(r)),
					"This IP sent too many invalid API keys; its invalid keys are refused for now (valid keys still work). Check for a client using a stale key.")
				return
			}
			s.recordAuthFailure(r)
			tr.reject(http.StatusUnauthorized, "Rejected · invalid API key",
				fmt.Sprintf("Key: %s\nIP: %s", maskToken(token), extractIP(r)),
				"The key is unknown, revoked or expired. Compare the masked key with the Keys page.")
			writeError(w, http.StatusUnauthorized, "invalid API key")
			return
		}
		s.log.Error("auth lookup failed", "err", err)
		tr.reject(http.StatusInternalServerError, "Authentication lookup failed", err.Error(),
			"Kiro Gateway could not check the key against its database. Check database health.")
		writeError(w, http.StatusInternalServerError, "authentication error")
		return
	}
	tr.base.Key = key.Name

	ctx := context.WithValue(r.Context(), apiKeyCtxKey, key)
	next.ServeHTTP(w, r.WithContext(ctx))
}

// extractToken pulls the API key from standard header locations.
func extractToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if after, ok := strings.CutPrefix(auth, "Bearer "); ok {
			return strings.TrimSpace(after)
		}
		return strings.TrimSpace(auth)
	}
	if k := r.Header.Get("x-api-key"); k != "" {
		return strings.TrimSpace(k)
	}
	return ""
}

// recoverPanics keeps a handler panic from taking the process down. Once the
// response has started, the connection is aborted rather than ended cleanly,
// so the client sees a cut instead of a stream that looks complete. Ported
// from upstream keirouter cdaa947.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec)
			}
			slog.Error("handler panicked", "panic", rec, "path", r.URL.Path, "stack", string(debug.Stack()))
			if ww.Status() != 0 {
				panic(http.ErrAbortHandler)
			}
			writeDialectError(ww, panicDialect(r.URL.Path), http.StatusInternalServerError, "internal error")
		}()
		next.ServeHTTP(ww, r)
	})
}

// panicDialect picks the client error envelope for a request path.
func panicDialect(path string) core.Dialect {
	switch {
	case strings.HasPrefix(path, "/v1/messages"):
		return core.DialectAnthropic
	case strings.HasPrefix(path, "/v1beta/"):
		return core.DialectGemini
	case strings.HasPrefix(path, "/api/") && (strings.HasSuffix(path, "/chat") || strings.HasSuffix(path, "/generate")):
		return core.DialectOllama
	default:
		return core.DialectOpenAI
	}
}

// loopbackOnly rejects non-loopback clients when bind-loopback-only is set. This
// guards the dashboard/admin surface in local single-user mode.
func (s *Server) loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.Security.BindLoopbackOnly {
			next.ServeHTTP(w, r)
			return
		}
		if !isLocalRequest(r) {
			writeError(w, http.StatusForbidden, "dashboard is restricted to loopback access")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// forwardedHeaders are set by proxies and tunnels that relay remote clients
// to a loopback listener. The built-in tunnels (cloudflared, Tailscale Funnel)
// and any same-host reverse proxy forward internet traffic from 127.0.0.1, so
// a loopback RemoteAddr alone is not proof of a local client. Ported from
// upstream keirouter 348b522.
var forwardedHeaders = []string{
	"Forwarded",
	"X-Forwarded-For",
	"X-Real-Ip",
	"Cf-Connecting-Ip",
	"Cf-Ray",
	"Tailscale-Funnel-Request",
	"Tailscale-User-Login",
}

// isLocalRequest reports whether r comes straight from a client on this
// machine: a loopback peer, no proxy forwarding headers, and a Host header
// that names the loopback interface (blocks DNS rebinding).
func isLocalRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return false
	}
	for _, h := range forwardedHeaders {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	return isLoopbackHost(r.Host)
}

// isLoopbackHost reports whether a Host header value (with or without port)
// names the local machine: localhost, *.localhost, or a loopback IP literal.
// An empty Host only comes from HTTP/1.0 clients, so it is treated as local.
func isLoopbackHost(hostport string) bool {
	if hostport == "" {
		return true
	}
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}