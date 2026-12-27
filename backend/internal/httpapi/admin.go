package httpapi

import (
	"net/http"
	"regexp"
	"strings"

	"lms-poc/internal/authn"
	"lms-poc/internal/authz"
	"lms-poc/internal/graph"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)

type tenantResp struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Country string `json:"country"`
	Status  string `json:"status"`
}

func (s *Server) listTenants(c *Call) {
	if !c.BeginAudit("tenant", "") {
		return
	}
	list, err := s.g.ListInstitutions(c.R.Context())
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	out := []tenantResp{}
	for _, i := range list {
		out = append(out, tenantResp{i.ID, i.Name, i.Slug, i.Country, i.Status})
	}
	c.Succeeded()
	c.JSON(http.StatusOK, out)
}

// provisionTenant creates the institution, its system roles and its first admin
// through the same graph APIs everything else uses (no seed script).
func (s *Server) provisionTenant(c *Call) {
	var in struct {
		Name, Slug, Country                  string
		AdminEmail, AdminName, AdminPassword string
	}
	if !c.Decode(&in) {
		return
	}
	in.Name, in.Country = strings.TrimSpace(in.Name), strings.TrimSpace(in.Country)
	email, okEmail := normEmail(in.AdminEmail)
	if in.Name == "" || !slugRe.MatchString(in.Slug) || !okEmail || strings.TrimSpace(in.AdminName) == "" {
		c.Fail(http.StatusBadRequest, "name, slug, adminEmail and adminName are required and must be valid")
		return
	}
	if err := authn.CheckPolicy(in.AdminPassword); err != nil {
		c.Fail(http.StatusBadRequest, err.Error())
		return
	}
	ctx := c.R.Context()
	existing, err := s.g.ListInstitutions(ctx)
	if err != nil {
		c.Internal(err)
		return
	}
	for _, e := range existing {
		if e.Slug == in.Slug {
			c.Fail(http.StatusConflict, "slug already in use")
			return
		}
	}
	id, uid := graph.NewID("t"), graph.NewID("u")
	if !c.BeginAudit("tenant", id) {
		return
	}
	hash, err := authn.HashPassword(in.AdminPassword)
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	if err := s.g.PutEmail(ctx, email, graph.EmailEntry{TenantID: id, UserID: uid}); err != nil {
		if err == graph.ErrExists {
			c.Failed("conflict")
			c.Fail(http.StatusConflict, "email already registered")
			return
		}
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	tenantCreated := false
	rollback := func(err error) {
		if tenantCreated {
			if cleanupErr := s.g.DeleteInstitution(ctx, id); cleanupErr != nil {
				c.Unknown()
				c.Internal(err)
				return
			}
		}
		if cleanupErr := s.g.DeleteEmail(ctx, email); cleanupErr != nil {
			c.Partial()
		} else {
			c.Failed("internal_error")
		}
		c.Internal(err)
	}
	if err := s.g.CreateInstitution(ctx, graph.Institution{ID: id, Name: in.Name, Slug: in.Slug, Country: in.Country, Status: "active"}); err != nil {
		rollback(err)
		return
	}
	tenantCreated = true
	t, err := s.g.Tenant(ctx, id)
	if err != nil {
		rollback(err)
		return
	}
	for name, perms := range authz.SystemRoles {
		if err := t.CreateRole(ctx, graph.Role{Name: name, Permissions: perms, System: true}); err != nil {
			rollback(err)
			return
		}
	}
	if err := t.CreateUser(ctx, graph.User{ID: uid, Email: email, DisplayName: strings.TrimSpace(in.AdminName), Status: "active", PwHash: hash}); err != nil {
		rollback(err)
		return
	}
	if err := t.AddBinding(ctx, graph.Binding{ID: graph.NewID("b"), UserID: uid, Role: "institution_admin", ScopeKind: authz.ScopeTenant}); err != nil {
		rollback(err)
		return
	}
	c.SetAuditObject("tenant", id)
	c.Succeeded()
	c.JSON(http.StatusCreated, tenantResp{id, in.Name, in.Slug, in.Country, "active"})
}

type userResp struct {
	ID          string        `json:"id"`
	Email       string        `json:"email"`
	DisplayName string        `json:"displayName"`
	Status      string        `json:"status"`
	Roles       []bindingResp `json:"roles"`
}
type bindingResp struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	ScopeKind string `json:"scopeKind"`
	ScopeID   string `json:"scopeId,omitempty"`
}

func (s *Server) listUsers(c *Call) {
	if !c.requireTenant() || !c.Allow(authz.UserManage, authz.Resource{}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	if !c.BeginAudit("user", "") {
		return
	}
	ctx := c.R.Context()
	users, err := c.T.ListUsers(ctx)
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	binds, err := c.T.Bindings(ctx, "")
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	byUser := map[string][]bindingResp{}
	for _, b := range binds {
		byUser[b.UserID] = append(byUser[b.UserID], bindingResp{b.ID, b.Role, b.ScopeKind, b.ScopeID})
	}
	out := []userResp{}
	for _, u := range users {
		r := byUser[u.ID]
		if r == nil {
			r = []bindingResp{}
		}
		out = append(out, userResp{u.ID, u.Email, u.DisplayName, u.Status, r})
	}
	c.Succeeded()
	c.JSON(http.StatusOK, out)
}

func (s *Server) listRoles(c *Call) {
	if !c.requireTenant() || !c.Allow(authz.RoleAssign, authz.Resource{}) {
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	roles, err := c.T.ListRoles(c.R.Context())
	if err != nil {
		c.Internal(err)
		return
	}
	type roleResp struct {
		Name        string   `json:"name"`
		Permissions []string `json:"permissions"`
	}
	out := []roleResp{}
	for _, r := range roles {
		out = append(out, roleResp{r.Name, r.Permissions})
	}
	c.JSON(http.StatusOK, out)
}

type roleReq struct {
	Role      string `json:"role"`
	ScopeKind string `json:"scopeKind"`
	ScopeID   string `json:"scopeId"`
}

// checkAssignable enforces: known role, valid scope, and no privilege escalation.
func (s *Server) checkAssignable(c *Call, rq *roleReq) (*graph.Role, bool) {
	if rq.ScopeKind == "" {
		rq.ScopeKind = authz.ScopeTenant
	}
	switch rq.ScopeKind {
	case authz.ScopeTenant:
		rq.ScopeID = ""
	case authz.ScopeCourse:
		if rq.ScopeID == "" {
			c.Fail(http.StatusBadRequest, "scopeId required for course scope")
			return nil, false
		}
		if _, err := c.T.GetCourse(c.R.Context(), rq.ScopeID); err != nil {
			c.Fail(http.StatusBadRequest, "unknown course")
			return nil, false
		}
	default:
		c.Fail(http.StatusBadRequest, "unsupported scopeKind")
		return nil, false
	}
	role, err := c.T.GetRole(c.R.Context(), rq.Role)
	if err != nil {
		c.Fail(http.StatusBadRequest, "unknown role")
		return nil, false
	}
	if !c.Allow(authz.RoleAssign, authz.Resource{Scopes: map[string]string{rq.ScopeKind: rq.ScopeID}}) ||
		!authz.Holds(c.P, role.Permissions, rq.ScopeKind, rq.ScopeID) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "cannot assign a role with permissions you do not hold")
		return nil, false
	}
	return role, true
}

func (s *Server) createUser(c *Call) {
	if !c.requireTenant() {
		return
	}
	var in struct {
		Email, DisplayName, Password string
		Role                         roleReq `json:"role"`
	}
	if !c.Decode(&in) {
		return
	}
	email, ok := normEmail(in.Email)
	if !ok || strings.TrimSpace(in.DisplayName) == "" {
		c.Fail(http.StatusBadRequest, "valid email and display name required")
		return
	}
	if err := authn.CheckPolicy(in.Password); err != nil {
		c.Fail(http.StatusBadRequest, err.Error())
		return
	}
	if !c.Allow(authz.UserManage, authz.Resource{}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	if _, ok := s.checkAssignable(c, &in.Role); !ok {
		return
	}
	hash, err := authn.HashPassword(in.Password)
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	ctx := c.R.Context()
	uid := graph.NewID("u")
	if !c.BeginAudit("user", uid) {
		return
	}
	if err := s.g.PutEmail(ctx, email, graph.EmailEntry{TenantID: c.T.ID, UserID: uid}); err != nil {
		if err == graph.ErrExists {
			c.Failed("conflict")
			c.Fail(http.StatusConflict, "email already registered")
			return
		}
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	bid := graph.NewID("b")
	fail := func(err error) {
		if cleanupErr := s.g.DeleteEmail(ctx, email); cleanupErr != nil {
			c.Partial()
		} else {
			c.Failed("internal_error")
		}
		c.Internal(err)
	}
	if err := c.T.CreateUser(ctx, graph.User{ID: uid, Email: email, DisplayName: strings.TrimSpace(in.DisplayName), Status: "active", PwHash: hash}); err != nil {
		fail(err)
		return
	}
	if err := c.T.AddBinding(ctx, graph.Binding{ID: bid, UserID: uid, Role: in.Role.Role, ScopeKind: in.Role.ScopeKind, ScopeID: in.Role.ScopeID}); err != nil {
		c.Partial()
		c.Internal(err)
		return
	}
	c.SetAuditObject("user", uid)
	c.Succeeded()
	c.JSON(http.StatusCreated, userResp{uid, email, strings.TrimSpace(in.DisplayName), "active",
		[]bindingResp{{bid, in.Role.Role, in.Role.ScopeKind, in.Role.ScopeID}}})
}

func (s *Server) assignRole(c *Call) {
	if !c.requireTenant() {
		return
	}
	var in roleReq
	if !c.Decode(&in) {
		return
	}
	ctx := c.R.Context()
	uid := c.R.PathValue("id")
	if _, err := c.T.GetUser(ctx, uid); err != nil {
		c.NotFoundOr(err)
		return
	}
	if _, ok := s.checkAssignable(c, &in); !ok {
		return
	}
	bid := graph.NewID("b")
	if !c.BeginAudit("role_binding", bid) {
		return
	}
	if err := c.T.AddBinding(ctx, graph.Binding{ID: bid, UserID: uid, Role: in.Role, ScopeKind: in.ScopeKind, ScopeID: in.ScopeID}); err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	c.SetAuditRole(uid, in.Role, in.ScopeKind, in.ScopeID)
	c.SetAuditObject("role_binding", bid)
	c.Succeeded()
	c.JSON(http.StatusCreated, bindingResp{bid, in.Role, in.ScopeKind, in.ScopeID})
}

// removeRole enforces that a tenant never loses its last institution admin.
func (s *Server) removeRole(c *Call) {
	if !c.requireTenant() || !c.Allow(authz.RoleAssign, authz.Resource{}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	ctx := c.R.Context()
	b, err := c.T.GetBinding(ctx, c.R.PathValue("binding"))
	if err != nil || b.UserID != c.R.PathValue("id") {
		c.Fail(http.StatusNotFound, "not found")
		return
	}
	role, err := c.T.GetRole(ctx, b.Role)
	if err != nil {
		c.Internal(err)
		return
	}
	if !authz.Holds(c.P, role.Permissions, b.ScopeKind, b.ScopeID) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "cannot remove a role with permissions you do not hold")
		return
	}
	if b.Role == "institution_admin" && b.ScopeKind == authz.ScopeTenant {
		all, err := c.T.Bindings(ctx, "")
		if err != nil {
			c.Internal(err)
			return
		}
		others := 0
		for _, o := range all {
			if o.ID != b.ID && o.Role == "institution_admin" && o.ScopeKind == authz.ScopeTenant {
				if u, err := c.T.GetUser(ctx, o.UserID); err == nil && u.Status == "active" {
					others++
				}
			}
		}
		if others == 0 {
			c.Fail(http.StatusConflict, "cannot remove the last institution admin")
			return
		}
	}
	if !c.BeginAudit("role_binding", b.ID) {
		return
	}
	if err := c.T.DeleteBinding(ctx, b.ID); err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	c.SetAuditRole(b.UserID, b.Role, b.ScopeKind, b.ScopeID)
	c.SetAuditObject("role_binding", b.ID)
	c.Succeeded()
	c.W.WriteHeader(http.StatusNoContent)
}

// deleteTenant permanently removes an institution and everything under it. Only
// platform principals hold tenant:delete. The caller must echo the institution's
// short name, so a mistyped id cannot destroy the wrong tenant.
func (s *Server) deleteTenant(c *Call) {
	if !c.P.Platform || !c.Allow(authz.TenantDelete, authz.Resource{}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	var in struct {
		ConfirmSlug string `json:"confirmSlug"`
	}
	if !c.Decode(&in) {
		return
	}
	ctx := c.R.Context()
	id := c.R.PathValue("id")
	t, err := s.g.Tenant(ctx, id)
	if err != nil {
		c.NotFoundOr(err)
		return
	}
	if in.ConfirmSlug == "" || in.ConfirmSlug != t.Info().Slug {
		c.Fail(http.StatusBadRequest, "confirmSlug must equal the institution's short name")
		return
	}
	users, err := t.ListUsers(ctx)
	if err != nil {
		c.Internal(err)
		return
	}
	// The graph delete cascades to users, roles, bindings, courses and enrolments.
	if !c.BeginAudit("tenant", id) {
		return
	}
	if err := s.g.DeleteInstitution(ctx, id); err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	// Free the emails so they can be registered again. Existing sessions are
	// rejected from now on because authentication requires the tenant to exist.
	// This must not depend on session cleanup succeeding.
	for _, u := range users {
		if err := s.g.DeleteEmail(ctx, u.Email); err != nil {
			c.Partial()
			c.Internal(err)
			return
		}
	}
	// Then remove the tenant's login sessions. If this fails the tenant and its emails are
	// already gone, so report a partial outcome; the periodic sweep removes what is left.
	if _, err := s.g.DeleteSessionsByTenant(ctx, id); err != nil {
		c.Partial()
		c.Internal(err)
		return
	}
	c.SetAuditObject("tenant", id)
	c.Succeeded()
	c.W.WriteHeader(http.StatusNoContent)
}
