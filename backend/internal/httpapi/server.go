// Package httpapi is the REST layer. Every route is registered with an explicit
// policy (public, authenticated, or a permission), and a test fails if any is missing.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"lms-poc/internal/authn"
	"lms-poc/internal/authz"
	"lms-poc/internal/graph"
)

// Route policies that are not permissions.
const (
	Public        = "@public"        // no authentication (login, bootstrap, health)
	Authenticated = "@authenticated" // any valid session; the handler scopes to self
)

type Config struct {
	BootstrapToken string // one-time secret for creating the first platform admin; may be empty
	CookieSecure   bool
}

type Server struct {
	g      *graph.Graph
	signer *authn.Signer
	cfg    Config
	mux    *http.ServeMux
	routes []RouteInfo
	limit  *limiter
}

type RouteInfo struct{ Method, Pattern, Policy string }

func New(g *graph.Graph, signer *authn.Signer, cfg Config) *Server {
	s := &Server{g: g, signer: signer, cfg: cfg, mux: http.NewServeMux(), limit: newLimiter(20, time.Minute)}
	s.register()
	return s
}

// Routes exposes the registered policies for the coverage test.
func (s *Server) Routes() []RouteInfo { return s.routes }

func (s *Server) Handler() http.Handler {
	return recoverer(securityHeaders(s.mux))
}

// Call carries the resolved identity into a handler.
type Call struct {
	W http.ResponseWriter
	R *http.Request
	S *Server

	P       authz.Principal
	T       *graph.Tenant // nil for platform principals and public routes
	Session string
}

type handlerFunc func(c *Call)

func (s *Server) route(method, pattern, policy string, h handlerFunc) {
	if policy == "" {
		panic("route " + method + " " + pattern + " has no policy")
	}
	s.routes = append(s.routes, RouteInfo{method, pattern, policy})
	s.mux.HandleFunc(method+" "+pattern, func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		c := &Call{W: w, R: r, S: s}
		if policy != Public {
			if !s.authenticate(c) {
				return
			}
			if policy != Authenticated && !hasAny(c.P, policy) {
				c.Fail(http.StatusForbidden, "forbidden")
				return
			}
		}
		h(c)
	})
}

// hasAny is the coarse route gate: the principal holds the permission at some
// scope. Handlers make the fine-grained, resource-aware decision with Allow.
func hasAny(p authz.Principal, perm string) bool {
	for _, g := range p.Grants {
		if g.Perm == perm || g.Perm == perm+authz.SelfSuffix {
			return true
		}
	}
	return false
}

func (c *Call) JSON(code int, v any) {
	c.W.Header().Set("Content-Type", "application/json")
	c.W.WriteHeader(code)
	_ = json.NewEncoder(c.W).Encode(v)
}

func (c *Call) Fail(code int, msg string) { c.JSON(code, map[string]string{"error": msg}) }

// Internal logs the real error and returns a generic message.
func (c *Call) Internal(err error) {
	slog.Error("request failed", "path", c.R.URL.Path, "err", err)
	c.Fail(http.StatusInternalServerError, "internal error")
}

// Decode reads a JSON body, rejecting unknown fields.
func (c *Call) Decode(v any) bool {
	dec := json.NewDecoder(c.R.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		c.Fail(http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// Allow is the fine-grained check; it logs denials of otherwise-routable requests.
func (c *Call) Allow(perm string, res authz.Resource) bool {
	if authz.Allow(c.P, perm, res) {
		return true
	}
	slog.Warn("authz denied", "user", c.P.UserID, "tenant", c.P.TenantID, "perm", perm)
	return false
}

// Audit records a mutating action. NOTE: structured log only for now; the
// durable append-only store is decision D1 in the plan.
func (c *Call) Audit(action, target string) {
	slog.Info("audit", "actor", c.P.UserID, "tenant", c.P.TenantID, "action", action, "target", target,
		"ip", clientIP(c.R))
}

// NotFoundOr maps graph errors to HTTP responses.
func (c *Call) NotFoundOr(err error) {
	if errors.Is(err, graph.ErrNotFound) {
		c.Fail(http.StatusNotFound, "not found")
		return
	}
	c.Internal(err)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic", "path", r.URL.Path, "panic", v)
				http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// limiter is a small per-key fixed-window counter for sign-in attempts.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*bucket
}
type bucket struct {
	n     int
	reset time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string]*bucket{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b := l.hits[key]
	if b == nil || now.After(b.reset) {
		if len(l.hits) > 10000 { // bound memory
			for k, v := range l.hits {
				if now.After(v.reset) {
					delete(l.hits, k)
				}
			}
		}
		b = &bucket{reset: now.Add(l.window)}
		l.hits[key] = b
	}
	b.n++
	return b.n <= l.max
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// authenticate verifies the token, then resolves the principal and its grants
// from the graph on every request, so role changes and suspensions apply at once.
func (s *Server) authenticate(c *Call) bool {
	tok := bearer(c.R)
	if tok == "" {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return false
	}
	claims, err := s.signer.Verify(tok)
	if err != nil {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return false
	}
	ctx := c.R.Context()
	sess, err := s.g.GetSession(ctx, claims.SID)
	if err != nil || sess.Revoked || sess.SubjectID != claims.Subject || sess.TenantID != claims.Tenant ||
		time.Now().Unix() > sess.ExpiresAt {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return false
	}
	c.Session = claims.SID
	if claims.Tenant == graph.PlatformTenant {
		a, err := s.g.GetPlatformAdmin(ctx, claims.Subject)
		if err != nil || a.Status != "active" {
			c.Fail(http.StatusUnauthorized, "authentication required")
			return false
		}
		c.P = authz.Principal{UserID: a.ID, Platform: true}
		for _, p := range authz.PlatformPermissions {
			c.P.Grants = append(c.P.Grants, authz.Grant{Perm: p, ScopeKind: authz.ScopeTenant})
		}
		return true
	}
	t, err := s.g.Tenant(ctx, claims.Tenant)
	if err != nil || t.Info().Status != "active" {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return false
	}
	u, err := t.GetUser(ctx, claims.Subject)
	if err != nil || u.Status != "active" {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return false
	}
	grants, err := s.grantsFor(ctx, t, u.ID)
	if err != nil {
		c.Internal(err)
		return false
	}
	c.T = t
	c.P = authz.Principal{UserID: u.ID, TenantID: t.ID, Grants: grants}
	return true
}

func (s *Server) grantsFor(ctx context.Context, t *graph.Tenant, userID string) ([]authz.Grant, error) {
	binds, err := t.Bindings(ctx, userID)
	if err != nil {
		return nil, err
	}
	roles, err := t.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	byName := map[string][]string{}
	for _, r := range roles {
		byName[r.Name] = r.Permissions
	}
	var out []authz.Grant
	for _, b := range binds {
		for _, p := range byName[b.Role] {
			out = append(out, authz.Grant{Perm: p, ScopeKind: b.ScopeKind, ScopeID: b.ScopeID})
		}
	}
	return out, nil
}

// requireTenant rejects platform principals on tenant-data routes.
func (c *Call) requireTenant() bool {
	if c.T == nil {
		c.Fail(http.StatusForbidden, "forbidden")
		return false
	}
	return true
}
