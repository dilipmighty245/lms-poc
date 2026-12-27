package httpapi

import (
	"crypto/subtle"
	"net/http"
	"net/mail"
	"strings"
	"time"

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
	s.route("GET", "/healthz", Public, s.health)

	s.route("POST", "/api/auth/login", Public, s.login)
	s.route("POST", "/api/auth/refresh", Public, s.refresh)
	s.route("POST", "/api/auth/logout", Authenticated, s.logout)
	s.route("POST", "/api/platform/bootstrap", Public, s.bootstrap)

	s.route("GET", "/api/me", Authenticated, s.me)
	s.route("GET", "/api/me/dashboard", Authenticated, s.dashboard)
	s.route("GET", "/api/me/enrolments", authz.EnrolmentRead, s.myEnrolments)

	s.route("POST", "/api/platform/tenants", authz.TenantProvision, s.provisionTenant)
	s.route("GET", "/api/platform/tenants", authz.TenantProvision, s.listTenants)
	s.route("DELETE", "/api/platform/tenants/{id}", authz.TenantDelete, s.deleteTenant)

	s.route("GET", "/api/users", authz.UserManage, s.listUsers)
	s.route("POST", "/api/users", authz.UserManage, s.createUser)
	s.route("GET", "/api/roles", authz.RoleAssign, s.listRoles)
	s.route("POST", "/api/users/{id}/roles", authz.RoleAssign, s.assignRole)
	s.route("DELETE", "/api/users/{id}/roles/{binding}", authz.RoleAssign, s.removeRole)

	s.route("GET", "/api/courses", authz.CourseRead, s.listCourses)
	s.route("GET", "/api/courses/{id}", authz.CourseRead, s.getCourse)
	s.route("POST", "/api/courses", authz.CourseCreate, s.createCourse)
	s.route("GET", "/api/courses/{id}/draft", authz.CourseEdit, s.getDraft)
	s.route("PUT", "/api/courses/{id}/draft", authz.CourseEdit, s.saveDraft)
	s.route("POST", "/api/courses/{id}/publish", authz.CoursePublish, s.publish)

	s.route("POST", "/api/courses/{id}/enrolments", authz.EnrolmentCreate, s.enrol)
	s.route("GET", "/api/enrolments/{id}/outline", authz.EnrolmentRead, s.outline)
	s.route("GET", "/api/enrolments/{id}/lessons/{lesson}", authz.LessonRead, s.lesson)
	s.route("PUT", "/api/enrolments/{id}/lessons/{lesson}/completion", authz.ProgressWrite, s.complete)
}

func (s *Server) health(c *Call) { c.JSON(http.StatusOK, map[string]string{"status": "ok"}) }

type session struct {
	AccessToken string    `json:"accessToken"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

// issue creates a session record, sets the refresh cookie and returns an access token.
func (s *Server) issue(c *Call, sub, tenant string) {
	ctx := c.R.Context()
	refresh, hash := authn.NewRefreshToken()
	sid := graph.NewID("s")
	now := time.Now()
	if err := s.g.PutSession(ctx, graph.Session{ID: sid, SubjectID: sub, TenantID: tenant, RefreshHash: hash,
		ExpiresAt: now.Add(authn.RefreshTTL).Unix()}); err != nil {
		c.Internal(err)
		return
	}
	s.respondSession(c, sub, tenant, sid, refresh, now)
}

func (s *Server) respondSession(c *Call, sub, tenant, sid, refresh string, now time.Time) {
	tok, exp, err := s.signer.Issue(sub, tenant, sid, now)
	if err != nil {
		c.Internal(err)
		return
	}
	http.SetCookie(c.W, &http.Cookie{Name: refreshCookie, Value: sid + "." + refresh, Path: "/api/auth",
		MaxAge: int(authn.RefreshTTL.Seconds()), HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	c.JSON(http.StatusOK, session{AccessToken: tok, ExpiresAt: exp})
}

func (s *Server) login(c *Call) {
	var in struct{ Email, Password string }
	if !c.Decode(&in) {
		return
	}
	const generic = "invalid email or password"
	email, ok := normEmail(in.Email)
	if !ok || in.Password == "" || len(in.Password) > 256 {
		authn.DummyVerify(in.Password)
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	if !s.limit.allow(clientIP(c.R)) || !s.limit.allow("e:"+email) {
		c.Fail(http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	ctx := c.R.Context()
	entry, err := s.g.LookupEmail(ctx, email)
	if err != nil {
		authn.DummyVerify(in.Password)
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	now := time.Now()
	if entry.TenantID == graph.PlatformTenant {
		a, err := s.g.GetPlatformAdmin(ctx, entry.UserID)
		if err != nil {
			c.Fail(http.StatusUnauthorized, generic)
			return
		}
		if a.Status != "active" || now.Unix() < a.LockedUntil || !authn.VerifyPassword(in.Password, a.PwHash) {
			if a.Status == "active" && now.Unix() >= a.LockedUntil {
				a.Failed++
				if a.Failed >= maxFailures {
					a.LockedUntil, a.Failed = now.Add(lockFor).Unix(), 0
				}
				_ = s.g.UpdatePlatformAdmin(ctx, *a)
			}
			c.Fail(http.StatusUnauthorized, generic)
			return
		}
		if a.Failed != 0 {
			a.Failed = 0
			_ = s.g.UpdatePlatformAdmin(ctx, *a)
		}
		s.issue(c, a.ID, graph.PlatformTenant)
		return
	}
	t, err := s.g.Tenant(ctx, entry.TenantID)
	if err != nil || t.Info().Status != "active" {
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	u, err := t.GetUser(ctx, entry.UserID)
	if err != nil {
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	if u.Status != "active" || now.Unix() < u.LockedUntil || !authn.VerifyPassword(in.Password, u.PwHash) {
		if u.Status == "active" && now.Unix() >= u.LockedUntil {
			u.Failed++
			if u.Failed >= maxFailures {
				u.LockedUntil, u.Failed = now.Add(lockFor).Unix(), 0
			}
			_ = t.UpdateUser(ctx, *u)
		}
		c.Fail(http.StatusUnauthorized, generic)
		return
	}
	if u.Failed != 0 {
		u.Failed = 0
		_ = t.UpdateUser(ctx, *u)
	}
	s.issue(c, u.ID, t.ID)
}

// refresh rotates the refresh token. Presenting an old token revokes the session
// (reuse detection).
func (s *Server) refresh(c *Call) {
	ck, err := c.R.Cookie(refreshCookie)
	if err != nil {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	sid, tok, ok := strings.Cut(ck.Value, ".")
	if !ok {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	ctx := c.R.Context()
	sess, err := s.g.GetSession(ctx, sid)
	if err != nil || sess.Revoked || time.Now().Unix() > sess.ExpiresAt {
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	if subtle.ConstantTimeCompare([]byte(authn.HashRefresh(tok)), []byte(sess.RefreshHash)) != 1 {
		sess.Revoked = true
		_ = s.g.UpdateSession(ctx, *sess)
		c.Fail(http.StatusUnauthorized, "authentication required")
		return
	}
	newTok, newHash := authn.NewRefreshToken()
	sess.RefreshHash = newHash
	if err := s.g.UpdateSession(ctx, *sess); err != nil {
		c.Internal(err)
		return
	}
	s.respondSession(c, sess.SubjectID, sess.TenantID, sid, newTok, time.Now())
}

func (s *Server) logout(c *Call) {
	ctx := c.R.Context()
	if sess, err := s.g.GetSession(ctx, c.Session); err == nil {
		sess.Revoked = true
		_ = s.g.UpdateSession(ctx, *sess)
	}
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
	if s.cfg.BootstrapToken == "" || subtle.ConstantTimeCompare([]byte(in.Token), []byte(s.cfg.BootstrapToken)) != 1 {
		c.Fail(http.StatusForbidden, "forbidden")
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
	hash, err := authn.HashPassword(in.Password)
	if err != nil {
		c.Internal(err)
		return
	}
	ctx := c.R.Context()
	// The admin node has a fixed name and a salted hash unique to this call, so
	// exactly one bootstrap request can create it.
	err = s.g.CreatePlatformAdmin(ctx, graph.PlatformAdmin{ID: graph.FounderID, Email: email,
		DisplayName: strings.TrimSpace(in.DisplayName), Status: "active", PwHash: hash})
	if err == graph.ErrExists {
		c.Fail(http.StatusConflict, "platform already bootstrapped")
		return
	}
	if err != nil {
		c.Internal(err)
		return
	}
	if err := s.g.PutEmail(ctx, email, graph.EmailEntry{TenantID: graph.PlatformTenant, UserID: graph.FounderID}); err != nil {
		_ = s.g.DeletePlatformAdmin(ctx, graph.FounderID) // we created it above, so undoing is safe
		if err == graph.ErrExists {
			c.Fail(http.StatusConflict, "email already registered")
			return
		}
		c.Internal(err)
		return
	}
	c.Audit("platform.bootstrap", graph.FounderID)
	c.JSON(http.StatusCreated, map[string]string{"id": graph.FounderID})
}

type meResp struct {
	ID          string   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"displayName"`
	Platform    bool     `json:"platform"`
	Tenant      *tenantR `json:"tenant,omitempty"`
	Permissions []string `json:"permissions"`
	Roles       []string `json:"roles"`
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
		out.Email, out.DisplayName = a.Email, a.DisplayName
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
