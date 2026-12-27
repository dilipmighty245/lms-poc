//go:build integration

package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
	"lms-poc/internal/httpapi"
)

type crashStore struct {
	audit.Store
	mu        sync.Mutex
	failPhase string
	failOnce  bool
}

type terminatingStore struct {
	audit.Store
	point string
}

func (s *terminatingStore) Append(ctx context.Context, e audit.Event) (audit.Event, error) {
	if s.point == "after-intent" && e.Phase == "intent" {
		written, err := s.Store.Append(ctx, e)
		if err != nil {
			return written, err
		}
		os.Exit(3)
	}
	if s.point == "before-outcome" && e.Phase == "outcome" {
		os.Exit(3)
	}
	return s.Store.Append(ctx, e)
}

func (s *crashStore) Append(ctx context.Context, e audit.Event) (audit.Event, error) {
	s.mu.Lock()
	if s.failOnce && e.Phase == s.failPhase {
		s.failOnce = false
		s.mu.Unlock()
		return audit.Event{}, errors.New("injected audit append failure")
	}
	s.mu.Unlock()
	return s.Store.Append(ctx, e)
}

type crashEnv struct {
	t       *testing.T
	ctx     context.Context
	g       *graph.Graph
	store   audit.Store
	srv     *httptest.Server
	server  *httpapi.Server
	adminID string
	adminEM string
	adminPW string
	adminTK string
	tenant  string
	slug    string
	token   string
	seed    string
}

func (e *crashEnv) call(token, method, path string, in, out any) int {
	e.t.Helper()
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			e.t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, e.srv.URL+path, &body)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			e.t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func (e *crashEnv) login(email, password string) string {
	var out struct{ AccessToken string }
	if code := e.call("", http.MethodPost, "/api/auth/login", map[string]string{"email": email, "password": password}, &out); code != http.StatusOK {
		e.t.Fatalf("login status = %d", code)
	}
	return out.AccessToken
}

func newCrashEnv(t *testing.T, store audit.Store) *crashEnv {
	t.Helper()
	var injected *crashStore
	if fs, ok := store.(*crashStore); ok {
		injected = fs
		injected.mu.Lock()
		injected.failOnce = false
		injected.mu.Unlock()
	}
	for _, name := range []string{"KUBECONFIG", "LMS_AUDIT_DSN", "LMS_AUDIT_MIGRATE_DSN", "LMS_AUDIT_RUNTIME_PASSWORD"} {
		if os.Getenv(name) == "" {
			t.Skip(name + " is required")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	g, err := graph.Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	seed := authn.GenerateSeed()
	signer, err := authn.NewSigner(seed)
	if err != nil {
		t.Fatal(err)
	}
	e := &crashEnv{t: t, ctx: ctx, g: g, store: store, seed: seed, adminID: graph.NewID("pa"), adminEM: strings.ToLower(graph.NewID("audit")) + "@example.test", adminPW: "Crash-test-password-742!", slug: strings.ReplaceAll(strings.ToLower(graph.NewID("audit")), "_", "-")}
	hash, err := authn.HashPassword(e.adminPW)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.CreatePlatformAdmin(ctx, graph.PlatformAdmin{ID: e.adminID, Email: e.adminEM, DisplayName: "Audit Test Admin", Status: "active", PwHash: hash}); err != nil {
		t.Fatal(err)
	}
	if err := g.PutEmail(ctx, e.adminEM, graph.EmailEntry{TenantID: graph.PlatformTenant, UserID: e.adminID}); err != nil {
		_ = g.DeletePlatformAdmin(ctx, e.adminID)
		t.Fatal(err)
	}
	e.server = httpapi.New(g, signer, store, httpapi.Config{})
	e.srv = httptest.NewServer(e.server.Handler())
	t.Cleanup(e.srv.Close)
	t.Cleanup(func() {
		if e.tenant != "" {
			if err := g.DeleteInstitution(ctx, e.tenant); err != nil {
				t.Errorf("tenant cleanup failed")
			}
			// Deleting through the graph layer skips the handler, so remove the sessions here.
			if _, err := g.DeleteSessionsByTenant(ctx, e.tenant); err != nil {
				t.Errorf("tenant session cleanup failed")
			}
			if err := g.DeleteEmail(ctx, "tenant-"+e.slug+"@example.test"); err != nil {
				t.Errorf("tenant email cleanup failed")
			}
		}
		_ = g.DeletePlatformAdmin(ctx, e.adminID)
		_ = g.DeleteEmail(ctx, e.adminEM)
	})
	e.adminTK = e.login(e.adminEM, e.adminPW)
	var tenant struct{ ID string }
	if code := e.call(e.adminTK, http.MethodPost, "/api/platform/tenants", map[string]string{"name": "Audit test", "slug": e.slug, "country": "GB", "adminEmail": "tenant-" + e.slug + "@example.test", "adminName": "Tenant Admin", "adminPassword": e.adminPW}, &tenant); code != http.StatusCreated {
		t.Fatalf("tenant provision status = %d", code)
	}
	e.tenant = tenant.ID
	e.token = e.login("tenant-"+e.slug+"@example.test", e.adminPW)
	if injected != nil {
		injected.mu.Lock()
		injected.failOnce = true
		injected.mu.Unlock()
	}
	return e
}

func (e *crashEnv) createCourse(title string) int {
	return e.call(e.token, http.MethodPost, "/api/courses", map[string]any{"title": title, "modules": []map[string]any{{"title": "module", "lessons": []map[string]any{{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, nil)
}

func (e *crashEnv) events() []audit.Event {
	e.t.Helper()
	events, _, err := e.store.List(e.ctx, e.tenant, audit.Filter{Action: "course.create", Limit: 20})
	if err != nil {
		e.t.Fatal(err)
	}
	return events
}

func TestAuditCrashBoundaries(t *testing.T) {
	t.Run("intent_write_fails_refuses_change", func(t *testing.T) {
		base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(base.Close)
		fs := &crashStore{Store: base, failPhase: "intent", failOnce: true}
		e := newCrashEnv(t, fs)
		before := len(e.events())
		var failure struct{ Error string }
		if code := e.call(e.token, http.MethodPost, "/api/courses", map[string]any{"title": "intent failure", "modules": []map[string]any{{"title": "module", "lessons": []map[string]any{{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, &failure); code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d", code)
		}
		if failure.Error != "audit unavailable" {
			t.Fatalf("error = %q, want audit unavailable", failure.Error)
		}
		var listed struct{ Courses []struct{ Title string } }
		if code := e.call(e.token, http.MethodGet, "/api/courses", nil, &listed); code != http.StatusOK {
			t.Fatalf("list status = %d", code)
		}
		for _, course := range listed.Courses {
			if course.Title == "intent failure" {
				t.Fatal("course exists after failed intent")
			}
		}
		if got := len(e.events()); got != before {
			t.Fatalf("course.create events = %d, want %d", got, before)
		}
	})
	t.Run("outcome_write_fails_leaves_unresolved_intent", func(t *testing.T) {
		base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(base.Close)
		fs := &crashStore{Store: base, failPhase: "outcome", failOnce: true}
		e := newCrashEnv(t, fs)
		if code := e.createCourse("outcome failure"); code != http.StatusCreated {
			t.Fatalf("status = %d, want 201", code)
		}
		unresolved, err := fs.Unresolved(e.ctx, e.tenant, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(unresolved) != 1 || unresolved[0].Action != "course.create" {
			t.Fatalf("unresolved intents = %#v", unresolved)
		}
		if got := e.server.AuditOutcomeFailures(); got != 1 {
			t.Fatalf("outcome failures = %d, want 1", got)
		}
		var listed struct{ Courses []struct{ Title string } }
		if code := e.call(e.token, http.MethodGet, "/api/courses", nil, &listed); code != http.StatusOK {
			t.Fatalf("list status = %d", code)
		}
		found := false
		for _, course := range listed.Courses {
			found = found || course.Title == "outcome failure"
		}
		if !found {
			t.Fatal("course missing after outcome failure")
		}
	})
	t.Run("partial_course_write_recorded_as_partial", func(t *testing.T) {
		base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(base.Close)
		e := newCrashEnv(t, base)
		e.g.FailNextVersionWriteForTest(errors.New("injected version write failure"))
		if code := e.createCourse("partial failure"); code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", code)
		}
		var listed struct{ Courses []struct{ Title string } }
		if code := e.call(e.token, http.MethodGet, "/api/courses", nil, &listed); code != http.StatusOK {
			t.Fatalf("list status = %d", code)
		}
		found := false
		for _, course := range listed.Courses {
			found = found || course.Title == "partial failure"
		}
		if !found {
			t.Fatal("first course write was not retained")
		}
		events := e.events()
		if len(events) != 2 {
			t.Fatalf("events = %d, want 2", len(events))
		}
		if events[0].Phase != "outcome" || events[0].Result == nil || *events[0].Result != "partial" || events[0].ReasonCode != "partial_write" {
			t.Fatalf("unexpected outcome: %#v", events[0])
		}
	})
	t.Run("happy_path_has_one_linked_pair", func(t *testing.T) {
		base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(base.Close)
		e := newCrashEnv(t, base)
		var created struct{ ID string }
		if code := e.call(e.token, http.MethodPost, "/api/courses", map[string]any{"title": "happy course", "modules": []map[string]any{{"title": "module", "lessons": []map[string]any{{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, &created); code != http.StatusCreated {
			t.Fatalf("status = %d, want 201", code)
		}
		events := e.events()
		if len(events) != 2 {
			t.Fatalf("events = %d, want 2", len(events))
		}
		var intent, outcome audit.Event
		for _, event := range events {
			if event.Phase == "intent" {
				intent = event
			}
			if event.Phase == "outcome" {
				outcome = event
			}
		}
		if intent.OperationID == "" || intent.OperationID != outcome.OperationID || intent.RequestID != outcome.RequestID || outcome.Result == nil || *outcome.Result != "success" {
			t.Fatalf("unlinked events: %#v %#v", intent, outcome)
		}
		var me struct{ ID string }
		if code := e.call(e.token, http.MethodGet, "/api/me", nil, &me); code != http.StatusOK {
			t.Fatalf("me status = %d", code)
		}
		if intent.ActorType != "user" || intent.ActorID == nil || *intent.ActorID != me.ID || intent.TenantID == nil || *intent.TenantID != e.tenant || intent.IPClass != "loopback" {
			t.Fatalf("unexpected intent attribution: %#v", intent)
		}
		if outcome.ObjectType != "course" || outcome.ObjectID == nil || *outcome.ObjectID != created.ID {
			t.Fatalf("unexpected course object: %#v", outcome)
		}
		verified, err := base.Verify(e.ctx, e.tenant)
		if err != nil || !verified.OK {
			t.Fatalf("chain verify = %#v, err %v", verified, err)
		}
	})
	t.Run("terminated_after_intent_before_change", func(t *testing.T) {
		base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(base.Close)
		e := newCrashEnv(t, base)
		title := "terminated before change " + graph.NewID("case")
		terminateCourseProcess(t, e, "after-intent", title)
		assertTerminatedCourseState(t, e, title, false)
	})
	t.Run("terminated_after_change_before_outcome", func(t *testing.T) {
		base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(base.Close)
		e := newCrashEnv(t, base)
		title := "terminated after change " + graph.NewID("case")
		terminateCourseProcess(t, e, "before-outcome", title)
		assertTerminatedCourseState(t, e, title, true)
	})
}

// waitAuditStatus polls GET /api/audit/events until it returns want or 5 s pass. A role patch
// returns before this process's informer sees it, so an immediate read can still use the old role.
func (e *crashEnv) waitAuditStatus(token string, want int) int {
	e.t.Helper()
	var code int
	deadline := time.Now().Add(5 * time.Second)
	for {
		code = e.call(token, http.MethodGet, "/api/audit/events", nil, nil)
		if code == want || time.Now().After(deadline) {
			return code
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestAuditReadScopesAndUpgrade(t *testing.T) {
	store, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	e := newCrashEnv(t, store)
	before, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if code := e.call("", http.MethodGet, "/api/audit/events", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", code)
	}
	for _, action := range []string{"audit.read", "audit.verify"} {
		page, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: action, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range page {
			if event.Seq > before[0].Seq && event.ActorType == "anonymous" {
				t.Fatalf("anonymous request wrote event after head %d: %#v", before[0].Seq, event)
			}
		}
	}

	var tenantEvents struct {
		Events []audit.Event `json:"events"`
	}
	if code := e.call(e.token, http.MethodGet, "/api/audit/events?limit=200", nil, &tenantEvents); code != http.StatusOK {
		t.Fatalf("tenant list status = %d", code)
	}
	for _, event := range tenantEvents.Events {
		if event.ChainID != e.tenant {
			t.Fatalf("tenant received chain %q", event.ChainID)
		}
	}
	readEvents, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "audit.read", Limit: 20})
	if err != nil || len(readEvents) < 2 || readEvents[0].Phase != "outcome" || readEvents[1].Phase != "intent" {
		t.Fatalf("audit read not recorded as intent/outcome pair: %#v, err=%v", readEvents, err)
	}
	var verify struct {
		Chain string `json:"chain"`
		OK    bool   `json:"ok"`
	}
	if code := e.call(e.token, http.MethodGet, "/api/audit/verify", nil, &verify); code != http.StatusOK || verify.Chain != e.tenant || !verify.OK {
		t.Fatalf("tenant verify = status %d, result %#v", code, verify)
	}
	if code := e.call(e.adminTK, http.MethodGet, "/api/audit/events", nil, nil); code != http.StatusOK {
		t.Fatalf("platform list status = %d", code)
	}
	slugB := strings.ReplaceAll(strings.ToLower(graph.NewID("audit")), "_", "-")
	var tenantB struct {
		ID string `json:"id"`
	}
	if code := e.call(e.adminTK, http.MethodPost, "/api/platform/tenants", map[string]string{"name": "Audit test B", "slug": slugB, "country": "GB", "adminEmail": "tenant-" + slugB + "@example.test", "adminName": "Tenant B Admin", "adminPassword": e.adminPW}, &tenantB); code != http.StatusCreated {
		t.Fatalf("tenant B provision status = %d", code)
	}
	t.Cleanup(func() {
		if code := e.call(e.adminTK, http.MethodDelete, "/api/platform/tenants/"+tenantB.ID, map[string]string{"confirmSlug": slugB}, nil); code != http.StatusNoContent {
			t.Errorf("tenant B cleanup status = %d", code)
		}
	})
	tokenB := e.login("tenant-"+slugB+"@example.test", e.adminPW)
	if code := e.createCourse("audit isolation A " + graph.NewID("course")); code != http.StatusCreated {
		t.Fatalf("tenant A course status = %d", code)
	}
	if code := e.call(tokenB, http.MethodPost, "/api/courses", map[string]any{"title": "audit isolation B " + graph.NewID("course"), "modules": []map[string]any{{"title": "module", "lessons": []map[string]any{{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, nil); code != http.StatusCreated {
		t.Fatalf("tenant B course status = %d", code)
	}
	aEvents, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "course.create", Limit: 20})
	if err != nil || len(aEvents) == 0 {
		t.Fatalf("tenant A seed events = %d, err=%v", len(aEvents), err)
	}
	bEvents, _, err := store.List(e.ctx, tenantB.ID, audit.Filter{Action: "course.create", Limit: 20})
	if err != nil || len(bEvents) == 0 {
		t.Fatalf("tenant B seed events = %d, err=%v", len(bEvents), err)
	}
	foreignObject := *bEvents[0].ObjectID
	foreignActor := *bEvents[0].ActorID
	for _, path := range []string{"/api/audit/events?limit=200", "/api/audit/events?object=" + url.QueryEscape(foreignObject), "/api/audit/events?actor=" + url.QueryEscape(foreignActor)} {
		var isolated struct {
			Events []audit.Event `json:"events"`
		}
		if code := e.call(e.token, http.MethodGet, path, nil, &isolated); code != http.StatusOK {
			t.Fatalf("tenant A isolation query %q status = %d", path, code)
		}
		for _, event := range isolated.Events {
			if event.ChainID != e.tenant || event.ObjectID != nil && *event.ObjectID == foreignObject || event.ActorID != nil && *event.ActorID == foreignActor {
				t.Fatalf("tenant A query %q exposed foreign event: %#v", path, event)
			}
		}
	}
	pageCursor := ""
	for {
		var page struct {
			Events     []audit.Event `json:"events"`
			NextCursor string        `json:"nextCursor"`
		}
		path := "/api/audit/events?limit=200"
		if pageCursor != "" {
			path += "&cursor=" + url.QueryEscape(pageCursor)
		}
		if code := e.call(e.token, http.MethodGet, path, nil, &page); code != http.StatusOK {
			t.Fatalf("tenant A page status = %d", code)
		}
		for _, event := range page.Events {
			if event.ChainID != e.tenant || event.ObjectID != nil && *event.ObjectID == foreignObject || event.ActorID != nil && *event.ActorID == foreignActor {
				t.Fatalf("tenant A page exposed foreign event: %#v", event)
			}
		}
		if page.NextCursor == "" {
			break
		}
		pageCursor = page.NextCursor
	}
	var platformEventsResponse struct {
		Events []audit.Event `json:"events"`
	}
	if code := e.call(e.adminTK, http.MethodGet, "/api/audit/events?limit=200", nil, &platformEventsResponse); code != http.StatusOK {
		t.Fatalf("platform list status = %d", code)
	}
	if len(platformEventsResponse.Events) == 0 {
		t.Fatal("platform response contained no platform events")
	}
	for _, event := range platformEventsResponse.Events {
		if event.ChainID != audit.PlatformChain {
			t.Fatalf("platform principal received tenant event: %#v", event)
		}
	}
	if code := e.call(tokenB, http.MethodGet, "/api/audit/verify", nil, nil); code != http.StatusOK {
		t.Fatalf("tenant B verify status = %d", code)
	}
	var pageB struct {
		NextCursor string `json:"nextCursor"`
	}
	if code := e.call(tokenB, http.MethodGet, "/api/audit/events?limit=1", nil, &pageB); code != http.StatusOK || pageB.NextCursor == "" {
		t.Fatalf("tenant B page status=%d cursor=%q", code, pageB.NextCursor)
	}
	var filtered struct {
		Events []audit.Event `json:"events"`
	}
	if code := e.call(e.token, http.MethodGet, "/api/audit/events?object="+url.QueryEscape(tenantB.ID), nil, &filtered); code != http.StatusOK || len(filtered.Events) != 0 {
		t.Fatalf("tenant A filter exposed tenant B data: status=%d events=%#v", code, filtered.Events)
	}
	if code := e.call(e.token, http.MethodGet, "/api/audit/events?cursor="+url.QueryEscape(pageB.NextCursor), nil, nil); code != http.StatusBadRequest {
		t.Fatalf("cross-chain cursor status = %d, want 400", code)
	}

	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	role, err := tenant.GetRole(e.ctx, "institution_admin")
	if err != nil {
		t.Fatal(err)
	}
	old := make([]string, 0, len(role.Permissions))
	for _, permission := range role.Permissions {
		if permission != "audit:read" {
			old = append(old, permission)
		}
	}
	if err := tenant.SetSystemRolePermissions(e.ctx, "institution_admin", old); err != nil {
		t.Fatal(err)
	}
	if code := e.waitAuditStatus(e.token, http.StatusForbidden); code != http.StatusForbidden {
		t.Fatalf("unmigrated tenant status = %d, want 403", code)
	}
	changed, err := tenant.EnsureSystemRolePermission(e.ctx, "institution_admin", "audit:read")
	if err != nil || !changed {
		t.Fatalf("migration changed=%v err=%v", changed, err)
	}
	if code := e.waitAuditStatus(e.token, http.StatusOK); code != http.StatusOK {
		t.Fatalf("migrated tenant status = %d, want 200", code)
	}
	changed, err = tenant.EnsureSystemRolePermission(e.ctx, "institution_admin", "audit:read")
	if err != nil || changed {
		t.Fatalf("second migration changed=%v err=%v", changed, err)
	}
	var created struct {
		ID string `json:"id"`
	}
	studentEmail := "student-" + strings.ToLower(graph.NewID("audit")) + "@example.test"
	if code := e.call(e.token, http.MethodPost, "/api/users", map[string]any{"email": studentEmail, "displayName": "Audit Student", "password": e.adminPW, "role": map[string]string{"role": "student", "scopeKind": "tenant"}}, &created); code != http.StatusCreated {
		t.Fatalf("student create status = %d", code)
	}
	studentToken := e.login(studentEmail, e.adminPW)
	if code := e.call(studentToken, http.MethodGet, "/api/audit/events", nil, nil); code != http.StatusForbidden {
		t.Fatalf("student audit status = %d, want 403", code)
	}
	denials, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "audit.read", Limit: 30})
	if err != nil {
		t.Fatal(err)
	}
	denied := false
	for _, event := range denials {
		denied = denied || event.Phase == "outcome" && event.ActorID != nil && *event.ActorID == created.ID && event.Result != nil && *event.Result == "denied"
	}
	if !denied {
		t.Fatal("student denial was not recorded on the tenant chain")
	}
}

func TestTenantDeleteRemovesSessions(t *testing.T) {
	store, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	e := newCrashEnv(t, store)
	userID := graph.NewID("session-user")
	userEmail := userID + "@example.test"
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	userHash, err := authn.HashPassword(e.adminPW)
	if err != nil {
		t.Fatal(err)
	}
	if err := tenant.CreateUser(e.ctx, graph.User{ID: userID, Email: userEmail, DisplayName: "Session test user", Status: "active", PwHash: userHash}); err != nil {
		t.Fatal(err)
	}
	if err := e.g.PutEmail(e.ctx, userEmail, graph.EmailEntry{TenantID: e.tenant, UserID: userID}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = e.g.DeleteEmail(cleanupCtx, userEmail)
	})
	userToken := e.login(userEmail, e.adminPW)
	signer, err := authn.NewSigner(e.seed)
	if err != nil {
		t.Fatal(err)
	}
	adminClaims, err := signer.Verify(e.token)
	if err != nil {
		t.Fatal(err)
	}
	userClaims, err := signer.Verify(userToken)
	if err != nil {
		t.Fatal(err)
	}

	if code := e.call(e.adminTK, http.MethodDelete, "/api/platform/tenants/"+e.tenant, map[string]string{"confirmSlug": e.slug}, nil); code != http.StatusNoContent {
		t.Fatalf("tenant delete status = %d, want 204", code)
	}
	e.tenant = ""
	for _, id := range []string{adminClaims.SID, userClaims.SID} {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			_, err := e.g.GetSession(e.ctx, id)
			if err == graph.ErrNotFound {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if _, err := e.g.GetSession(e.ctx, id); err != graph.ErrNotFound {
			t.Fatalf("tenant session %s remains after deletion: %v", id, err)
		}
	}
	events, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "tenant.delete", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 2 || events[0].Phase != "outcome" || events[0].Result == nil || *events[0].Result != "success" {
		t.Fatalf("tenant.delete platform audit outcome = %#v", events)
	}

	adminID := graph.NewID("session-admin")
	if err := e.g.CreatePlatformAdmin(e.ctx, graph.PlatformAdmin{ID: adminID, Email: adminID + "@example.test", DisplayName: "Session delete admin", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = e.g.DeletePlatformAdmin(cleanupCtx, adminID)
	})
	adminSessionID := graph.NewID("session")
	if err := e.g.PutSession(e.ctx, graph.Session{ID: adminSessionID, SubjectID: adminID, TenantID: graph.PlatformTenant, ExpiresAt: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = e.g.DeleteSessionsBySubject(cleanupCtx, adminID)
	})
	if err := e.g.DeletePlatformAdmin(e.ctx, adminID); err != nil {
		t.Fatal(err)
	}
	waitSessionAbsent(t, e.g, adminSessionID)
}

func waitSessionAbsent(t *testing.T, g *graph.Graph, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err := g.GetSession(ctx, id)
		cancel()
		if err == graph.ErrNotFound {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session %s remains after deletion", id)
}

func TestRoleUpdate(t *testing.T) {
	base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	e := newCrashEnv(t, base)
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	original, err := tenant.GetRole(e.ctx, "institution_admin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tenant.SetSystemRolePermissions(e.ctx, original.Name, original.Permissions); err != nil {
			t.Errorf("restore role permissions: %v", err)
		}
	})
	updated := append(append([]string(nil), original.Permissions...), "audit:test-update")
	if err := tenant.SetSystemRolePermissions(e.ctx, original.Name, updated); err != nil {
		t.Fatal(err)
	}
	var got *graph.Role
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, err = tenant.GetRole(e.ctx, original.Name)
		if err == nil && reflect.DeepEqual(got.Permissions, updated) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil || got.Name != original.Name || !got.System || !reflect.DeepEqual(got.Permissions, updated) {
		t.Fatalf("updated role = %#v, err=%v", got, err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	if err := tenant.SetSystemRolePermissions(ctx, original.Name, []string{"audit:cancelled-update"}); err == nil {
		t.Fatal("cancelled role update succeeded")
	}
	got, err = tenant.GetRole(e.ctx, original.Name)
	if err != nil || got.Name != original.Name || !got.System || !reflect.DeepEqual(got.Permissions, updated) {
		t.Fatalf("role after failed update = %#v, err=%v", got, err)
	}
}

func TestDeniedRequestIsRecorded(t *testing.T) {
	base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	e := newCrashEnv(t, base)
	email := strings.ToLower(graph.NewID("student")) + "@example.test"
	var student struct{ ID string }
	input := map[string]any{"email": email, "displayName": "Audit Student", "password": "Student-password-742!", "role": map[string]string{"role": "student"}}
	if code := e.call(e.token, http.MethodPost, "/api/users", input, &student); code != http.StatusCreated {
		t.Fatalf("create student status = %d", code)
	}
	studentToken := e.login(email, "Student-password-742!")
	before, _, err := base.List(e.ctx, e.tenant, audit.Filter{Action: "course.create", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if code := e.call(studentToken, http.MethodPost, "/api/courses", map[string]any{"title": "denied course"}, nil); code != http.StatusForbidden {
		t.Fatalf("student create status = %d, want 403", code)
	}
	if code := e.call("", http.MethodPost, "/api/courses", map[string]any{"title": "anonymous course"}, nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous create status = %d, want 401", code)
	}
	after, _, err := base.List(e.ctx, e.tenant, audit.Filter{Action: "course.create", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("course.create events = %d, before %d; want exactly one denial", len(after), len(before))
	}
	event := after[0]
	if event.Phase != "outcome" || event.Result == nil || *event.Result != "denied" || event.ReasonCode != "permission_denied" || event.ActorID == nil || *event.ActorID != student.ID || event.ObjectType != "course" {
		t.Fatalf("unexpected denied event: %#v", event)
	}
	verified, err := base.Verify(e.ctx, e.tenant)
	if err != nil || !verified.OK {
		t.Fatalf("tenant chain verify = %#v, err %v", verified, err)
	}
}

func TestPlatformRefreshAuditUsesPlatformChain(t *testing.T) {
	store, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	e := newCrashEnv(t, store)
	before, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.refresh", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	var lastSeq int64
	for _, event := range before {
		if event.Seq > lastSeq {
			lastSeq = event.Seq
		}
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/login", bytes.NewBufferString(fmt.Sprintf(`{"email":%q,"password":%q}`, e.adminEM, e.adminPW)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(resp.Cookies()) == 0 {
		t.Fatalf("platform login status = %d, cookies = %d", resp.StatusCode, len(resp.Cookies()))
	}
	req, err = http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/refresh", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(resp.Cookies()[0])
	refreshed, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	refreshed.Body.Close()
	if refreshed.StatusCode != http.StatusOK {
		t.Fatalf("platform refresh status = %d", refreshed.StatusCode)
	}
	events, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.refresh", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	current := make([]audit.Event, 0, 2)
	for _, event := range events {
		if event.Seq > lastSeq {
			current = append(current, event)
		}
	}
	if len(current) != 2 || current[0].Phase != "outcome" || current[1].Phase != "intent" || current[0].OperationID != current[1].OperationID || current[0].RequestID != current[1].RequestID || current[0].ActorType != "user" || current[1].ActorType != "user" || current[0].ActorID == nil || current[1].ActorID == nil || *current[0].ActorID != e.adminID || *current[1].ActorID != e.adminID {
		t.Fatalf("platform refresh audit = %#v", current)
	}
}

func TestBootstrapValidationUsesErrorOutcome(t *testing.T) {
	store, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	e := newCrashEnv(t, store)
	signer, err := authn.NewSigner(e.seed)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(e.g, signer, store, httpapi.Config{BootstrapToken: "bootstrap-test-token"}).Handler())
	defer srv.Close()
	before, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.attempt", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	var lastSeq int64
	for _, event := range before {
		if event.Seq > lastSeq {
			lastSeq = event.Seq
		}
	}
	for _, input := range []map[string]string{
		{"token": "bootstrap-test-token", "email": "bad-email", "displayName": "Bootstrap", "password": "Bootstrap-password-742!"},
		{"token": "bootstrap-test-token", "email": "valid@example.test", "displayName": "  ", "password": "Bootstrap-password-742!"},
		{"token": "bootstrap-test-token", "email": "valid@example.test", "displayName": "Bootstrap", "password": "weak"},
	} {
		body, _ := json.Marshal(input)
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/platform/bootstrap", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("bootstrap validation status = %d", resp.StatusCode)
		}
	}
	events, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.attempt", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	validationErrors := 0
	for _, event := range events {
		if event.Seq > lastSeq && event.Result != nil && *event.Result == "error" && event.ReasonCode == "validation_failed" {
			validationErrors++
		}
	}
	if validationErrors != 3 {
		t.Fatalf("validation errors = %d, want 3", validationErrors)
	}
}

func TestHelperAPIProcess(t *testing.T) {
	if os.Getenv("LMS_TEST_HELPER") != "1" {
		return
	}
	ctx := context.Background()
	g, err := graph.Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		os.Exit(4)
	}
	defer g.Close()
	base, err := audit.Open(ctx, os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		os.Exit(4)
	}
	t.Cleanup(base.Close)
	signer, err := authn.NewSigner(os.Getenv("LMS_TEST_SIGNER_SEED"))
	if err != nil {
		os.Exit(4)
	}
	s := httpapi.New(g, signer, &terminatingStore{Store: base, point: os.Getenv("LMS_TEST_KILL_POINT")}, httpapi.Config{})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(4)
	}
	fmt.Fprintln(os.Stdout, "http://"+listener.Addr().String())
	_ = http.Serve(listener, s.Handler())
	os.Exit(4)
}

func terminateCourseProcess(t *testing.T, e *crashEnv, point, title string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperAPIProcess$")
	cmd.Env = append(os.Environ(), "LMS_TEST_HELPER=1", "LMS_TEST_SIGNER_SEED="+e.seed, "LMS_TEST_KILL_POINT="+point)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitDone := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(waitDone)
	}()
	t.Cleanup(func() {
		select {
		case <-waitDone:
		default:
			_ = cmd.Process.Kill()
		}
		<-waitDone
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	type urlResult struct {
		line string
		err  error
	}
	urlReady := make(chan urlResult, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		urlReady <- urlResult{line: line, err: err}
	}()
	var line string
	select {
	case result := <-urlReady:
		if result.err != nil {
			t.Fatalf("helper URL read failed: %v", result.err)
		}
		line = result.line
	case <-ctx.Done():
		t.Fatalf("helper URL read timed out: %v", ctx.Err())
	}
	body, err := json.Marshal(map[string]any{"title": title, "modules": []map[string]any{{"title": "module", "lessons": []map[string]any{{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(line)+"/api/courses", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.token)
	resp, requestErr := http.DefaultClient.Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	if ctx.Err() != nil {
		t.Fatalf("helper request timed out: %v", ctx.Err())
	}
	if requestErr == nil {
		t.Fatal("request unexpectedly returned a response")
	}
	select {
	case <-waitDone:
		var exit *exec.ExitError
		if !errors.As(waitErr, &exit) || exit.ExitCode() != 3 {
			t.Fatalf("helper exit = %v, want exit code 3", waitErr)
		}
	case <-ctx.Done():
		t.Fatal("helper did not terminate within 20 seconds")
	}
}

func assertTerminatedCourseState(t *testing.T, e *crashEnv, title string, exists bool) {
	t.Helper()
	unresolved, err := e.store.Unresolved(e.ctx, e.tenant, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundIntent := false
	for _, event := range unresolved {
		foundIntent = foundIntent || event.Action == "course.create"
	}
	if !foundIntent {
		t.Fatalf("course.create intent is not unresolved: %#v", unresolved)
	}
	foundCourse := false
	deadline := time.Now().Add(10 * time.Second)
	for {
		var listed struct{ Courses []struct{ Title string } }
		if code := e.call(e.token, http.MethodGet, "/api/courses", nil, &listed); code != http.StatusOK {
			t.Fatalf("list status = %d", code)
		}
		foundCourse = false
		for _, course := range listed.Courses {
			foundCourse = foundCourse || course.Title == title
		}
		if foundCourse == exists || !exists || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if exists && !foundCourse {
		t.Fatalf("course %q did not appear in the catalogue within 10 seconds after helper write", title)
	}
	if foundCourse != exists {
		t.Fatalf("course exists = %v, want %v", foundCourse, exists)
	}
}
