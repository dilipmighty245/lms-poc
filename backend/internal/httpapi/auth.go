package httpapi

import (
	"crypto/subtle"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/authz"
	"lms-poc/internal/graph"
)

const (
	refreshCookie = "lms_refresh"
	maxFailures   = 5
	lockFor       = 15 * time.Minute
)

func normEmail(e string) (string, bool) {
	e = strings.ToLower(strings.TrimSpace(e))
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 254 {
		return "", false
	}
	return e, true
}

func (s *Server) register() {
	s.route("GET", "/healthz", Public, noAudit("liveness"), s.health)

	s.route("POST", "/api/auth/login", Public, audited("auth.attempt"), s.login)
	s.route("POST", "/api/auth/refresh", Public, audited("auth.attempt"), s.refresh)
	s.route("POST", "/api/auth/password/change", Authenticated, audited("auth.password.change"), s.changePassword)
	s.route("POST", "/api/auth/logout", Authenticated, audited("auth.logout"), s.logout)
	s.route("POST", "/api/platform/bootstrap", Public, audited("auth.attempt"), s.bootstrap)

	s.route("GET", "/api/me", Authenticated, noAudit("self-scoped read"), s.me)
	s.route("GET", "/api/me/dashboard", Authenticated, noAudit("self-scoped read"), s.dashboard)
	s.route("GET", "/api/me/enrolments", authz.EnrolmentRead, noAudit("self-scoped read"), s.myEnrolments)

	s.route("POST", "/api/platform/tenants", authz.TenantProvision, audited("tenant.provision"), s.provisionTenant)
	s.route("GET", "/api/platform/tenants", authz.TenantProvision, audited("tenant.list"), s.listTenants)
	s.route("DELETE", "/api/platform/tenants/{id}", authz.TenantDelete, audited("tenant.delete"), s.deleteTenant)

	s.route("GET", "/api/users", authz.UserManage, audited("user.list"), s.listUsers)
	s.route("POST", "/api/users", authz.UserManage, audited("user.create"), s.createUser)
	s.route("GET", "/api/roles", authz.RoleAssign, noAudit("static role catalogue"), s.listRoles)
	s.route("POST", "/api/users/{id}/roles", authz.RoleAssign, audited("role.assign"), s.assignRole)
	s.route("DELETE", "/api/users/{id}/roles/{binding}", authz.RoleAssign, audited("role.remove"), s.removeRole)

	s.route("GET", "/api/courses", authz.CourseRead, noAudit("course catalogue"), s.listCourses)
	s.route("GET", "/api/courses/{id}", authz.CourseRead, noAudit("course catalogue"), s.getCourse)
	s.route("POST", "/api/courses", authz.CourseCreate, audited("course.create"), s.createCourse)
	s.route("GET", "/api/courses/{id}/draft", authz.CourseEdit, noAudit("draft content"), s.getDraft)
	s.route("PUT", "/api/courses/{id}/draft", authz.CourseEdit, audited("course.edit"), s.saveDraft)
	s.route("POST", "/api/courses/{id}/publish", authz.CoursePublish, audited("course.publish"), s.publish)

	s.route("POST", "/api/courses/{id}/enrolments", authz.EnrolmentCreate, audited("enrolment.create"), s.enrol)
	s.route("GET", "/api/enrolments/{id}/outline", authz.EnrolmentRead, audited("enrolment.read"), s.outline)
	s.route("GET", "/api/enrolments/{id}/lessons/{lesson}", authz.LessonRead, audited("lesson.read"), s.lesson)
	s.route("PUT", "/api/enrolments/{id}/lessons/{lesson}/completion", authz.ProgressWrite, audited("progress.complete"), s.complete)

	s.route("GET", "/api/audit/events", Authenticated, audited("audit.read"), s.auditEvents)
	s.route("GET", "/api/audit/verify", Authenticated, audited("audit.verify"), s.auditVerify)
}

func (s *Server) health(c *Call) { c.JSON(http.StatusOK, map[string]string{"status": "ok"}) }

type session struct {
	AccessToken string    `json:"accessToken"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// issue creates a session record, sets the refresh cookie and returns an access token.
func (s *Server) issue(c *Call, sid, sub, tenant string) {
	ctx := c.R.Context()
	refresh, hash := authn.NewRefreshToken()
	now := time.Now()
	if err := s.g.PutSession(ctx, graph.Session{ID: sid, SubjectID: sub, TenantID: tenant, RefreshHash: hash,
		ExpiresAt: now.Add(authn.RefreshTTL).Unix()}); err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	s.respondSession(c, sub, tenant, sid, refresh, now)
}

func (s *Server) respondSession(c *Call, sub, tenant, sid, refresh string, now time.Time) {
	tok, exp, err := s.signer.Issue(sub, tenant, sid, now)
	if err != nil {
		c.Partial()
		c.Internal(err)
		return
	}
	http.SetCookie(c.W, &http.Cookie{Name: refreshCookie, Value: sid + "." + refresh, Path: "/api/auth",
		MaxAge: int(authn.RefreshTTL.Seconds()), HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	c.JSON(http.StatusOK, session{AccessToken: tok, ExpiresAt: exp})
	c.Succeeded()
}

func (s *Server) login(c *Call) {
	var in struct{ Email, Password string }
	if !c.Decode(&in) {
		return
	}
	if !c.BeginAuditAs("auth.attempt", "session", "", "anonymous", "", audit.PlatformChain) {
		return
	}
	const generic = "invalid email or password"
	email, ok := normEmail(in.Email)
	if !ok || in.Password == "" || len(in.Password) > 256 {
		authn.DummyVerify(in.Password)
		c.Denied("bad_credentials")
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	if !s.limit.allow(clientIP(c.R)) || !s.limit.allow("e:"+email) {
		c.Denied("rate_limited")
		c.Fail(http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	ctx := c.R.Context()
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	entry, err := s.g.LookupEmail(ctx, email)
	if err != nil {
		authn.DummyVerify(in.Password)
		c.Denied("bad_credentials")
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	now := time.Now()
	if entry.TenantID == graph.PlatformTenant {
		a, err := s.g.GetPlatformAdmin(ctx, entry.UserID)
		if err != nil {
			c.Denied("bad_credentials")
			c.Fail(http.StatusUnauthorized, generic)
			return
		}
		if a.Status != "active" || now.Unix() < a.LockedUntil || !authn.VerifyPassword(in.Password, a.PwHash) {
			if a.Status == "active" && now.Unix() >= a.LockedUntil {
				a.Failed++
				if a.Failed >= maxFailures {
					a.LockedUntil, a.Failed = now.Add(lockFor).Unix(), 0
				}
				if err := s.g.UpdatePlatformAdmin(ctx, *a); err != nil {
					c.Unknown()
					c.Internal(err)
					return
				}
			}
			if now.Unix() < a.LockedUntil {
				c.Denied("lockout")
			} else {
				c.Denied("bad_credentials")
			}
			c.Fail(http.StatusUnauthorized, generic)
			return
		}
		if a.Failed != 0 {
			a.Failed = 0
			if err := s.g.UpdatePlatformAdmin(ctx, *a); err != nil {
				c.Unknown()
				c.Internal(err)
				return
			}
		}
		c.Succeeded()
		sid := graph.NewID("s")
		if !c.BeginAuditAs("auth.login", "session", sid, "user", a.ID, audit.PlatformChain) {
			return
		}
		s.issue(c, sid, a.ID, graph.PlatformTenant)
		return
	}
	t, err := s.g.Tenant(ctx, entry.TenantID)
	if err != nil || t.Info().Status != "active" {
		c.Denied("bad_credentials")
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	u, err := t.GetUser(ctx, entry.UserID)
	if err != nil {
		c.Denied("bad_credentials")
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	if u.Status != "active" || now.Unix() < u.LockedUntil || !authn.VerifyPassword(in.Password, u.PwHash) {
		if u.Status == "active" && now.Unix() >= u.LockedUntil {
			u.Failed++
			if u.Failed >= maxFailures {
				u.LockedUntil, u.Failed = now.Add(lockFor).Unix(), 0
			}
			if err := t.UpdateUser(ctx, *u); err != nil {
				c.Unknown()
				c.Internal(err)
				return
			}
		}
		if now.Unix() < u.LockedUntil {
			c.Denied("lockout")
		} else {
			c.Denied("bad_credentials")
		}
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	if u.Failed != 0 {
		u.Failed = 0
		if err := t.UpdateUser(ctx, *u); err != nil {
			c.Unknown()
			c.Internal(err)
			return
		}
	}
	c.Succeeded()
	sid := graph.NewID("s")
	if !c.BeginAuditAs("auth.login", "session", sid, "user", u.ID, t.ID) {
		return
	}
	s.issue(c, sid, u.ID, t.ID)
}

// refresh rotates the refresh token. Presenting an old token revokes the session
// (reuse detection).
func (s *Server) refresh(c *Call) {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	if !c.BeginAuditAs("auth.attempt", "session", "", "anonymous", "", audit.PlatformChain) {
		return
	}
	ck, err := c.R.Cookie(refreshCookie)
	if err != nil {
		c.Denied("bad_credentials")
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	sid, tok, ok := strings.Cut(ck.Value, ".")
	if !ok {
		c.Denied("bad_credentials")
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	ctx := c.R.Context()
	sess, err := s.g.GetSession(ctx, sid)
	if err != nil || sess.Revoked || time.Now().Unix() > sess.ExpiresAt {
		c.Denied("bad_credentials")
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	if subtle.ConstantTimeCompare([]byte(authn.HashRefresh(tok)), []byte(sess.RefreshHash)) != 1 {
		sess.Revoked = true
		if err := s.g.UpdateSession(ctx, *sess); err != nil {
			c.Unknown()
		} else {
			c.Denied("lockout")
		}
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	c.Succeeded()
	chain := sess.TenantID
	if chain == "" || chain == graph.PlatformTenant {
		chain = audit.PlatformChain
	}
	if !c.BeginAuditAs("auth.refresh", "session", sid, "user", sess.SubjectID, chain) {
		return
	}
	newTok, newHash := authn.NewRefreshToken()
	sess.RefreshHash = newHash
	if err := s.g.UpdateSession(ctx, *sess); err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	s.respondSession(c, sess.SubjectID, sess.TenantID, sid, newTok, time.Now())
}

func (s *Server) logout(c *Call) {
	if !c.BeginAudit("session", c.Session) {
		return
	}
	ctx := c.R.Context()
	if sess, err := s.g.GetSession(ctx, c.Session); err == nil {
		sess.Revoked = true
		if err := s.g.UpdateSession(ctx, *sess); err != nil {
			reportWriteError(c, err)
			c.Internal(err)
			return
		}
	} else {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	c.Succeeded()
	http.SetCookie(c.W, &http.Cookie{Name: refreshCookie, Path: "/api/auth", MaxAge: -1, HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	c.W.WriteHeader(http.StatusNoContent)
}

// bootstrap creates the first platform admin from the one-time secret. The admin
// node has a fixed name, so creation is atomic and can succeed only once.
func (s *Server) bootstrap(c *Call) {
	var in struct{ Token, Email, DisplayName, Password string }
	if !c.Decode(&in) {
		return
	}
	if !c.BeginAuditAs("auth.attempt", "session", "", "anonymous", "", audit.PlatformChain) {
		return
	}
	if s.cfg.BootstrapToken == "" || subtle.ConstantTimeCompare([]byte(in.Token), []byte(s.cfg.BootstrapToken)) != 1 {
		c.Denied("bad_credentials")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	email, ok := normEmail(in.Email)
	if !ok || strings.TrimSpace(in.DisplayName) == "" {
		c.Failed("validation_failed")
		c.Fail(http.StatusBadRequest, "valid email and display name required")
		return
	}
	if err := authn.CheckPolicy(in.Password); err != nil {
		c.Failed("validation_failed")
		c.Fail(http.StatusBadRequest, err.Error())
		return
	}
	hash, err := authn.HashPassword(in.Password)
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	ctx := c.R.Context()
	c.Succeeded()
	if !c.BeginAuditAs("platform.bootstrap", "platform", graph.FounderID, "service", "bootstrap", audit.PlatformChain) {
		return
	}
	// The admin node has a fixed name and a salted hash unique to this call, so
	// exactly one bootstrap request can create it.
	err = s.g.CreatePlatformAdmin(ctx, graph.PlatformAdmin{ID: graph.FounderID, Email: email,
		DisplayName: strings.TrimSpace(in.DisplayName), Status: "active", PwHash: hash})
	if err == graph.ErrExists {
		c.Failed("conflict")
		c.Fail(http.StatusConflict, "platform already bootstrapped")
		return
	}
	if err != nil {
		reportWriteError(c, err)
		c.Internal(err)
		return
	}
	if err := s.g.PutEmail(ctx, email, graph.EmailEntry{TenantID: graph.PlatformTenant, UserID: graph.FounderID}); err != nil {
		if cleanupErr := s.g.DeletePlatformAdmin(ctx, graph.FounderID); cleanupErr != nil {
			c.Unknown()
		} else {
			c.Failed("internal_error")
		}
		if err == graph.ErrExists {
			c.Fail(http.StatusConflict, "email already registered")
			return
		}
		c.Internal(err)
		return
	}
	c.Succeeded()
	c.JSON(http.StatusCreated, map[string]string{"id": graph.FounderID})
}

type meResp struct {
	MustChangePassword bool     `json:"mustChangePassword"`
	ID                 string   `json:"id"`
	Email              string   `json:"email"`
	DisplayName        string   `json:"displayName"`
	Platform           bool     `json:"platform"`
	Tenant             *tenantR `json:"tenant,omitempty"`
	Permissions        []string `json:"permissions"`
	Roles              []string `json:"roles"`
}
type tenantR struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Country string `json:"country"`
}

func (s *Server) me(c *Call) {
	ctx := c.R.Context()
	out := meResp{ID: c.P.UserID, Platform: c.P.Platform, Permissions: authz.Effective(c.P), Roles: []string{}}
	if c.P.Platform {
		a, err := s.g.GetPlatformAdmin(ctx, c.P.UserID)
		if err != nil {
			c.NotFoundOr(err)
			return
		}
		out.Email, out.DisplayName, out.MustChangePassword = a.Email, a.DisplayName, a.MustChangePassword
		c.JSON(http.StatusOK, out)
		return
	}
	u, err := c.T.GetUser(ctx, c.P.UserID)
	if err != nil {
		c.NotFoundOr(err)
		return
	}
	in := c.T.Info()
	out.Email, out.DisplayName = u.Email, u.DisplayName
	out.Tenant = &tenantR{ID: in.ID, Name: in.Name, Slug: in.Slug, Country: in.Country}
	binds, err := c.T.Bindings(ctx, u.ID)
	if err != nil {
		c.Internal(err)
		return
	}
	seen := map[string]bool{}
	for _, b := range binds {
		if !seen[b.Role] {
			seen[b.Role] = true
			out.Roles = append(out.Roles, b.Role)
		}
	}
	c.JSON(http.StatusOK, out)
}
