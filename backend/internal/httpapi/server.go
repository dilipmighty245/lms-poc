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
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"lms-poc/internal/audit"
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
	// Serialize credential checks/issuance with password changes and refreshes.
	credentialMu    sync.Mutex
	g               *graph.Graph
	signer          *authn.Signer
	cfg             Config
	mux             *http.ServeMux
	routes          []RouteInfo
	limit           *limiter
	store           audit.Store
	outcomeFailures atomic.Int64
}

type AuditDecl struct {
	Action  string
	NoAudit bool
	Reason  string
}

func audited(action string) AuditDecl { return AuditDecl{Action: action} }
func noAudit(reason string) AuditDecl { return AuditDecl{NoAudit: true, Reason: reason} }

type RouteInfo struct {
	Method, Pattern, Policy string
	Audit                   AuditDecl
}

func New(g *graph.Graph, signer *authn.Signer, store audit.Store, cfg Config) *Server {
	s := &Server{g: g, signer: signer, store: store, cfg: cfg, mux: http.NewServeMux(), limit: newLimiter(20, time.Minute)}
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

	P                                        authz.Principal
	T                                        *graph.Tenant // nil for platform principals and public routes
	MustChangePassword                       bool
	Session                                  string
	RequestID                                string
	IPClass                                  string
	auditDecl                                AuditDecl
	intent                                   bool
	outcome                                  bool
	operationID                              string
	auditAction                              string
	auditChain, auditActorType, auditActorID string
	objectType, objectID                     string
	subjectID, roleCode, scopeKind, scopeID  string
}

type handlerFunc func(c *Call)

func (s *Server) route(method, pattern, policy string, decl AuditDecl, h handlerFunc) {
	if policy == "" {
		panic("route " + method + " " + pattern + " has no policy")
	}
	if (decl.Action == "") == !decl.NoAudit || (decl.Action != "" && !audit.ValidAction(decl.Action)) {
		panic("route " + method + " " + pattern + " has invalid audit declaration")
	}
	s.routes = append(s.routes, RouteInfo{method, pattern, policy, decl})
	s.mux.HandleFunc(method+" "+pattern, func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		c := &Call{W: w, R: r, S: s, RequestID: uuid.NewString(), IPClass: ipClass(r.RemoteAddr)}
		defer func() {
			if v := recover(); v != nil {
				if c.intent {
					c.Unknown()
				}
				slog.Error("panic", "path", r.URL.Path, "panic", v)
				http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
			}
			if c.intent && !c.outcome {
				c.Unknown()
			}
		}()
		if policy != Public {
			if !s.authenticate(c) {
				// 401 writes nothing: anonymous traffic must not append to the platform chain.
				return
			}
			if c.MustChangePassword && pattern != "/api/me" && pattern != "/api/auth/password/change" && pattern != "/api/auth/logout" && pattern != "/api/auth/refresh" {
				c.auditDecl = decl
				c.AuditDenied("permission_denied")
				c.JSON(http.StatusForbidden, map[string]string{"error": "password change required", "code": "password_change_required"})
				return
			}
			if policy != Authenticated && !hasAny(c.P, policy) {
				c.auditDecl = decl
				c.AuditDenied("permission_denied")
				c.Fail(http.StatusForbidden, "forbidden")
				return
			}
		}
		c.auditDecl = decl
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

func ipClass(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return "unknown"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "unknown"
	}
	if ip.IsLoopback() {
		return "loopback"
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return "private"
	}
	return "public"
}

func (s *Server) AuditOutcomeFailures() int64 { return s.outcomeFailures.Load() }

func (c *Call) BeginAudit(objectType, objectID string) bool {
	return c.BeginAuditAs(c.auditDecl.Action, objectType, objectID, "", "", "")
}

// BeginAuditAs records an operation for an explicitly verified identity without
// changing the request principal. Empty attribution fields use the request identity.
func (c *Call) BeginAuditAs(action, objectType, objectID, actorType, actorID, chainID string) bool {
	if c.auditDecl.Action == "" {
		slog.Error("BeginAudit called on a NoAudit route")
		c.Fail(http.StatusInternalServerError, "internal error")
		return false
	}
	if objectType == "" {
		objectType = auditObjectType(c.auditDecl.Action)
	}
	if objectType == "" {
		c.Fail(http.StatusInternalServerError, "internal error")
		return false
	}
	if !audit.ValidAction(action) {
		c.Fail(http.StatusInternalServerError, "internal error")
		return false
	}
	if chainID == "" {
		chainID, actorType = audit.PlatformChain, "anonymous"
		if c.P.UserID != "" {
			actorType, actorID = "user", c.P.UserID
			if c.P.TenantID != "" {
				chainID = c.P.TenantID
			}
		}
	}
	c.operationID = uuid.NewString()
	c.intent, c.outcome = false, false
	c.auditAction = action
	c.auditChain, c.auditActorType, c.auditActorID = chainID, actorType, actorID
	c.objectType, c.objectID = objectType, objectID
	if err := c.appendAudit("intent", nil, "none"); err != nil {
		slog.Error("audit intent append failed", "action", action)
		c.Fail(http.StatusServiceUnavailable, "audit unavailable")
		return false
	}
	c.intent = true
	return true
}

func (c *Call) SetAuditObject(objectType, objectID string) {
	c.objectType, c.objectID = objectType, objectID
}
func (c *Call) SetAuditRole(subjectID, roleCode, scopeKind, scopeID string) {
	c.subjectID, c.roleCode, c.scopeKind, c.scopeID = subjectID, roleCode, scopeKind, scopeID
}
func (c *Call) Succeeded()           { c.report("success") }
func (c *Call) Denied(reason string) { c.report("denied:" + reason) }
func (c *Call) Failed(reason string) { c.report("error:" + reason) }
func (c *Call) Partial()             { c.report("partial") }
func (c *Call) Unknown()             { c.report("unknown") }
func (c *Call) NoOp()                { c.report("no_op") }

func outcomeMapping(report string) [2]string {
	switch report {
	case "success":
		return [2]string{"success", "none"}
	case "partial":
		return [2]string{"partial", "partial_write"}
	case "unknown":
		return [2]string{"unknown", "unknown_state"}
	case "no_op":
		return [2]string{"no_op", "none"}
	default:
		parts := strings.SplitN(report, ":", 2)
		if len(parts) == 2 {
			return [2]string{parts[0], parts[1]}
		}
		return [2]string{"unknown", "unknown_state"}
	}
}

func (c *Call) report(report string) {
	if !c.intent || c.outcome {
		return
	}
	mapping := outcomeMapping(report)
	result, reason := mapping[0], mapping[1]
	c.outcome = true
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.R.Context()), 5*time.Second)
	defer cancel()
	if err := c.appendAuditContext(ctx, "outcome", &result, reason); err != nil {
		c.S.outcomeFailures.Add(1)
		slog.Error("audit outcome append failed", "action", c.auditDecl.Action, "result", result)
	}
}

func (c *Call) AuditDenied(reason string) {
	if c.auditDecl.Action == "" {
		return
	}
	if c.objectType == "" {
		c.objectType = auditObjectType(c.auditDecl.Action)
	}
	if c.objectType == "" {
		slog.Error("audit denial has no object type", "action", c.auditDecl.Action)
		return
	}
	c.operationID = uuid.NewString()
	result := "denied"
	if err := c.appendAudit("outcome", &result, reason); err != nil {
		slog.Error("audit denial append failed", "action", c.auditDecl.Action)
	}
}

func auditObjectType(action string) string {
	switch action {
	case "auth.attempt", "auth.login", "auth.refresh", "auth.logout", "auth.password.change":
		return "session"
	case "platform.bootstrap", "admin.seed":
		return "platform"
	case "tenant.provision", "tenant.list", "tenant.delete":
		return "tenant"
	case "user.list", "user.create":
		return "user"
	case "role.assign", "role.remove":
		return "role_binding"
	case "course.create", "course.edit", "course.publish":
		return "course"
	case "enrolment.create", "enrolment.read":
		return "enrolment"
	case "lesson.read", "progress.complete":
		return "lesson"
	case "audit.read", "audit.verify":
		return "audit_chain"
	default:
		return ""
	}
}

func (c *Call) appendAudit(phase string, result *string, reason string) error {
	return c.appendAuditContext(c.R.Context(), phase, result, reason)
}
func (c *Call) appendAuditContext(ctx context.Context, phase string, result *string, reason string) error {
	if c.S.store == nil {
		return audit.ErrUnavailable
	}
	chain, actorType, actorID := audit.PlatformChain, "anonymous", (*string)(nil)
	var tenantID *string
	if c.auditAction != "" {
		chain = c.auditChain
		actorType = c.auditActorType
		if c.auditActorID != "" {
			actorID = &c.auditActorID
		}
		if actorType == "user" && chain != audit.PlatformChain {
			tenantID = &chain
		}
	} else if c.P.UserID != "" {
		actorType, actorID = "user", &c.P.UserID
		if c.P.TenantID != "" {
			chain, tenantID = c.P.TenantID, &c.P.TenantID
		}
	}
	action := c.auditDecl.Action
	if c.auditAction != "" {
		action = c.auditAction
	}
	_, err := c.S.store.Append(ctx, audit.Event{OperationID: c.operationID, Phase: phase, ChainID: chain, TenantID: tenantID, ActorType: actorType, ActorID: actorID, Action: action, ObjectType: c.objectType, ObjectID: optional(c.objectID), SubjectID: optional(c.subjectID), RoleCode: optional(c.roleCode), ScopeKind: optional(c.scopeKind), ScopeID: optional(c.scopeID), Result: result, ReasonCode: reason, RequestID: c.RequestID, IPClass: c.IPClass})
	return err
}
func optional(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func reportWriteError(c *Call, err error) {
	var partial *graph.PartialWriteError
	var ambiguous *graph.AmbiguousWriteError
	switch {
	case errors.As(err, &partial):
		c.Partial()
	case errors.As(err, &ambiguous):
		c.Unknown()
	default:
		c.Failed("internal_error")
	}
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
		c.MustChangePassword = a.MustChangePassword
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
