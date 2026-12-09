// api/middleware/middleware.go
//
// On every response: SecurityHeaders (CSP, X-Frame-Options, nosniff and
// similar), Logger, Recover (a crash in one request returns a 500 instead of
// taking the server down), LimitBody (rejects bodies over 16 KB) and NoStore
// (no caching). SameOrigin rejects data-changing requests from other sites.
// Sessions reads the cookie and attaches the user. RequirePage redirects to
// /login with a 303 if there's no session; RequireAPI returns a 401 and
// checks the X-CSRF-Token header. ClientIP uses the connection's own address
// and deliberately ignores X-Forwarded-For, because that header can be
// faked.

// middleware that wraps the handlers: security headers, logging, panic
// recovery, sessions, csrf, and origin checks
package middleware

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"dominoes/api/services"
)

type ctxKey int

const sessionKey ctxKey = 1

const CookieName = "sid"

// SessionFrom pulls the logged in session off the request
func SessionFrom(r *http.Request) *services.Session {
	s, _ := r.Context().Value(sessionKey).(*services.Session)
	return s
}

// ClientIP just uses the socket address. ignoring X-Forwarded-For on purpose
// since the client can fake it and we're not behind a trusted proxy
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	} else {
		return host
	}
}

// Client is the IP and user agent of the request, trimmed to fit the db
// columns. used for the registration token check and stored with sessions
func Client(r *http.Request) services.Client {
	return services.Client{
		IP:        services.CleanHeader(ClientIP(r), 45),
		UserAgent: services.CleanHeader(r.UserAgent(), 255),
	}
}

type Middleware func(http.Handler) http.Handler

// Chain wraps h in the middleware, first one in the list runs first
func Chain(h http.Handler, m ...Middleware) http.Handler {
	for i := len(m) - 1; i >= 0; i-- {
		h = m[i](h)
	}
	return h
}

// SecurityHeaders sets a strict CSP (no inline scripts, nothing third party)
// plus the usual hardening headers
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		host := r.Host
		h.Set("Content-Security-Policy", strings.Join([]string{
			"default-src 'self'",
			"script-src 'self'",
			"style-src 'self'",
			"img-src 'self' data:",
			"connect-src 'self' ws://" + host + " wss://" + host,
			"object-src 'none'",
			"base-uri 'none'",
			"form-action 'self'",
			"frame-ancestors 'none'",
		}, "; "))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader saves the code and then passes it on
func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController get to the real writer. the websocket
// proxy needs this to hijack the connection
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// Logger prints one line per request: method, path, status and how long it took
func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	})
}

// Recover catches a panic in any handler, logs the stack trace, and sends a
// generic 500 so one bad request can't take down the whole server
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("panic: %v\n%s", p, debug.Stack())
				WriteError(w, services.NewError(500, "SERVER_ERROR", "Something went wrong."))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// LimitBody caps the request body size, nothing needs more than a few KB
func LimitBody(n int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, n)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// isUnsafe is true for methods that change things (POST, PUT, DELETE...).
// those are the ones that need the csrf and origin checks
func isUnsafe(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// SameOrigin blocks requests that change stuff if they come from another site.
// backup for the csrf token, and it also covers login/register since there's
// no session yet at that point
func SameOrigin(allowed []string) Middleware {
	ok := map[string]bool{}
	for _, o := range allowed {
		ok[strings.TrimRight(o, "/")] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isUnsafe(r.Method) {
				origin := r.Header.Get("Origin")
				if origin == "" {
					if ref, err := url.Parse(r.Header.Get("Referer")); err == nil && ref.Host != "" {
						origin = ref.Scheme + "://" + ref.Host
					}
				}
				if origin != "" && !ok[origin] {
					WriteError(w, services.NewError(403, "BAD_ORIGIN", "Request blocked: cross-site request."))
					return
				} else if origin == "" && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
					WriteError(w, services.NewError(403, "BAD_ORIGIN", "Request blocked: cross-site request."))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Sessions looks up the cookie and puts the session on the request context.
// it doesn't block anything, RequireAPI / RequirePage do that
func Sessions(auth *services.AuthService) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c, err := r.Cookie(CookieName); err == nil {
				if s, err := auth.Authenticate(r.Context(), c.Value); err == nil {
					r = r.WithContext(context.WithValue(r.Context(), sessionKey, s))
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAPI returns a 401 if you're not logged in and checks the csrf token
// on anything that changes state
func RequireAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := SessionFrom(r)
		if s == nil {
			WriteError(w, services.ErrNotAuthenticated)
			return
		} else if isUnsafe(r.Method) && !services.SafeEqual(r.Header.Get("X-CSRF-Token"), s.CSRFToken) {
			WriteError(w, services.NewError(403, "CSRF_FAILED", "Security check failed. Please reload the page."))
			return
		} else {
			next.ServeHTTP(w, r)
		}
	})
}

// RequirePage sends you to login if there's no session
func RequirePage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if SessionFrom(r) == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		} else {
			next.ServeHTTP(w, r)
		}
	})
}

// NoStore so the browser doesn't cache pages that have session tokens in them
func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// WriteError sends back { "error": { ... } }
func WriteError(w http.ResponseWriter, e *services.AppError) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": e})
}
