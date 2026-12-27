//go:build integration

package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

type actionOutcomeFailureStore struct {
	audit.Store
	mu     sync.Mutex
	action string
	armed  bool
}

func (s *actionOutcomeFailureStore) Append(ctx context.Context, event audit.Event) (audit.Event, error) {
	s.mu.Lock()
	if s.armed && event.Action == s.action && event.Phase == "outcome" {
		s.armed = false
		s.mu.Unlock()
		return audit.Event{}, errors.New("injected action outcome failure")
	}
	s.mu.Unlock()
	return s.Store.Append(ctx, event)
}

func (s *actionOutcomeFailureStore) arm(action string) {
	s.mu.Lock()
	s.action = action
	s.armed = true
	s.mu.Unlock()
}

func TestLoginUnresolvedIntentNamesPersistedSession(t *testing.T) {
	if os.Getenv("LMS_AUDIT_DSN") == "" {
		t.Skip("LMS_AUDIT_DSN is required")
	}
	base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	store := &actionOutcomeFailureStore{Store: base}
	e := newCrashEnv(t, store)
	store.arm("auth.login")
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/login", strings.NewReader(`{"email":"`+e.adminEM+`","password":"`+e.adminPW+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status=%d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	var sessionID string
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "lms_refresh" {
			sessionID = strings.SplitN(cookie.Value, ".", 2)[0]
		}
	}
	if sessionID == "" {
		t.Fatal("login did not set refresh session cookie")
	}
	items, err := store.Unresolved(e.ctx, audit.PlatformChain, 0)
	if err != nil {
		t.Fatal(err)
	}
	var objectID string
	for _, item := range items {
		if item.Action == "auth.login" && item.ObjectID != nil && *item.ObjectID == sessionID {
			if item.ObjectID != nil {
				objectID = *item.ObjectID
			}
			break
		}
	}
	if objectID == "" {
		t.Fatalf("unresolved auth.login intent has no object id: %#v", items)
	}
	if objectID != sessionID {
		t.Fatalf("auth.login object id %q differs from persisted session %q", objectID, sessionID)
	}
	if _, err := e.g.GetSession(e.ctx, objectID); err != nil {
		t.Fatalf("auth.login session is not persisted: %v", err)
	}
}

func TestTenantAndUserUnresolvedIntentsNameObjects(t *testing.T) {
	if os.Getenv("LMS_AUDIT_DSN") == "" {
		t.Skip("LMS_AUDIT_DSN is required")
	}
	base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	store := &actionOutcomeFailureStore{Store: base}
	e := newCrashEnv(t, store)
	slug := strings.ReplaceAll(strings.ToLower("ids-"+e.slug), "_", "-")
	store.arm("tenant.provision")
	var created struct {
		ID string `json:"id"`
	}
	email := "tenant-" + slug + "@example.test"
	if code := e.call(e.adminTK, http.MethodPost, "/api/platform/tenants", map[string]string{"name": "Audit IDs", "slug": slug, "country": "GB", "adminEmail": email, "adminName": "Tenant Admin", "adminPassword": e.adminPW}, &created); code != http.StatusCreated {
		t.Fatalf("tenant status=%d", code)
	}
	tenantID := created.ID
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = e.g.DeleteInstitution(cleanup, tenantID)
		_, _ = e.g.DeleteSessionsByTenant(cleanup, tenantID)
		_ = e.g.DeleteEmail(cleanup, email)
	})
	checkUnresolvedObject(t, e, store, audit.PlatformChain, "tenant.provision", created.ID)
	adminToken := e.login(email, e.adminPW)
	userEmail := strings.ToLower("user-" + slug + "@example.test")
	store.arm("user.create")
	created.ID = ""
	if code := e.call(adminToken, http.MethodPost, "/api/users", map[string]any{"email": userEmail, "displayName": "Audit User", "password": e.adminPW, "role": map[string]string{"role": "student"}}, &created); code != http.StatusCreated {
		t.Fatalf("user status=%d", code)
	}
	checkUnresolvedObject(t, e, store, tenantID, "user.create", created.ID)
}

func TestStaffLessonReadAuditUsesStoredLessonID(t *testing.T) {
	if os.Getenv("LMS_AUDIT_DSN") == "" {
		t.Skip("LMS_AUDIT_DSN is required")
	}
	base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	e := newCrashEnv(t, base)
	var course struct {
		ID string `json:"id"`
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses", map[string]any{"title": "Lesson audit IDs", "modules": []any{map[string]any{"title": "Module", "lessons": []any{map[string]any{"title": "Lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, &course); code != http.StatusCreated {
		t.Fatalf("course status=%d", code)
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+course.ID+"/publish", nil, nil); code != http.StatusOK {
		t.Fatalf("publish status=%d", code)
	}
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	lesson := lessonID(t, tenant, e.ctx, course.ID)
	studentID := graph.NewID("lesson-student")
	studentEmail := studentID + "@example.test"
	passwordHash, err := authn.HashPassword(e.adminPW)
	if err != nil {
		t.Fatal(err)
	}
	if err := tenant.CreateUser(e.ctx, graph.User{ID: studentID, Email: studentEmail, DisplayName: "Student", Status: "active", PwHash: passwordHash}); err != nil {
		t.Fatal(err)
	}
	if err := e.g.PutEmail(e.ctx, studentEmail, graph.EmailEntry{TenantID: e.tenant, UserID: studentID}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.AddBinding(e.ctx, graph.Binding{ID: graph.NewID("b"), UserID: studentID, Role: "student", ScopeKind: "tenant", ScopeID: e.tenant}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = e.g.DeleteEmail(cleanup, studentEmail)
		_, _ = e.g.DeleteSessionsBySubject(cleanup, studentID)
	})
	studentToken := e.login(studentEmail, e.adminPW)
	var enrollment struct {
		ID string `json:"id"`
	}
	if code := e.call(studentToken, http.MethodPost, "/api/courses/"+course.ID+"/enrolments", nil, &enrollment); code != http.StatusCreated {
		t.Fatalf("enrolment status=%d", code)
	}
	if code := e.call(e.token, http.MethodGet, "/api/enrolments/"+enrollment.ID+"/lessons/"+lesson, nil, nil); code != http.StatusOK {
		t.Fatalf("staff lesson read status=%d", code)
	}
	events, _, err := base.List(e.ctx, e.tenant, audit.Filter{Action: "lesson.read", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var intent, outcome *audit.Event
	for i := range events {
		event := &events[i]
		if event.ObjectID == nil || *event.ObjectID != lesson {
			continue
		}
		if event.Phase == "intent" {
			intent = event
		}
		if event.Phase == "outcome" {
			outcome = event
		}
	}
	if intent == nil || outcome == nil || intent.ObjectType != "lesson" || outcome.ObjectType != "lesson" || intent.OperationID != outcome.OperationID {
		t.Fatalf("lesson.read pair for stored lesson %q missing: %#v", lesson, events)
	}
}

func TestRefreshRotationAndLogoutAreImmediatelyEnforced(t *testing.T) {
	if os.Getenv("LMS_AUDIT_DSN") == "" {
		t.Skip("LMS_AUDIT_DSN is required")
	}
	base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	e := newCrashEnv(t, base)
	for i := 0; i < 10; i++ {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			_, oldCookie := loginWithRefreshCookie(t, e)
			resp := refreshWithCookie(t, e, oldCookie)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("initial refresh status=%d", resp.StatusCode)
			}
			if len(resp.Cookies()) == 0 || resp.Cookies()[0].Value == oldCookie.Value {
				t.Fatal("refresh did not rotate cookie")
			}
			resp.Body.Close()
			stale := refreshWithCookie(t, e, oldCookie)
			if stale.StatusCode != http.StatusUnauthorized {
				t.Fatalf("stale refresh status=%d", stale.StatusCode)
			}
			stale.Body.Close()
			oldID := strings.SplitN(oldCookie.Value, ".", 2)[0]
			stored, err := e.g.GetSession(e.ctx, oldID)
			if err != nil || !stored.Revoked {
				t.Fatalf("reused session state=%+v err=%v", stored, err)
			}
			token, logoutCookie := logoutSession(t, e)
			logoutReq, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/logout", nil)
			if err != nil {
				t.Fatal(err)
			}
			logoutReq.Header.Set("Authorization", "Bearer "+token)
			logoutReq.AddCookie(logoutCookie)
			logoutResp, err := http.DefaultClient.Do(logoutReq)
			if err != nil {
				t.Fatal(err)
			}
			logoutResp.Body.Close()
			if logoutResp.StatusCode != http.StatusNoContent {
				t.Fatalf("logout status=%d", logoutResp.StatusCode)
			}
			logoutID := strings.SplitN(logoutCookie.Value, ".", 2)[0]
			refused := refreshWithCookie(t, e, logoutCookie)
			if refused.StatusCode != http.StatusUnauthorized {
				t.Fatalf("post-logout refresh status=%d", refused.StatusCode)
			}
			refused.Body.Close()
			stored, err = e.g.GetSession(e.ctx, logoutID)
			if err != nil || !stored.Revoked {
				t.Fatalf("logged-out session state=%+v err=%v", stored, err)
			}
		})
	}
}

func logoutSession(t *testing.T, e *crashEnv) (string, *http.Cookie) {
	t.Helper()
	sid := graph.NewID("logout-session")
	refresh, hash := authn.NewRefreshToken()
	if err := e.g.PutSession(e.ctx, graph.Session{ID: sid, SubjectID: e.adminID, TenantID: graph.PlatformTenant, RefreshHash: hash, ExpiresAt: time.Now().Add(authn.RefreshTTL).Unix()}); err != nil {
		t.Fatal(err)
	}
	signer, err := authn.NewSigner(e.seed)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := signer.Issue(e.adminID, graph.PlatformTenant, sid, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return token, &http.Cookie{Name: "lms_refresh", Value: sid + "." + refresh, Path: "/api/auth"}
}

func loginWithRefreshCookie(t *testing.T, e *crashEnv) (string, *http.Cookie) {
	t.Helper()
	body := `{"email":"` + e.adminEM + `","password":"` + e.adminPW + `"}`
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/login", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status=%d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "lms_refresh" {
			return out.AccessToken, cookie
		}
	}
	t.Fatal("login has no refresh cookie")
	return "", nil
}

func refreshWithCookie(t *testing.T, e *crashEnv, cookie *http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/refresh", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func checkUnresolvedObject(t *testing.T, e *crashEnv, store *actionOutcomeFailureStore, chain, action, id string) {
	t.Helper()
	items, err := store.Unresolved(e.ctx, chain, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Action == action && item.ObjectID != nil && *item.ObjectID == id && id != "" {
			return
		}
	}
	t.Fatalf("%s unresolved intent does not name object %q: %#v", action, id, items)
}
