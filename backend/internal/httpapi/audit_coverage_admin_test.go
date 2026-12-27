//go:build integration

package httpapi_test

import (
	"context"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/authz"
	"lms-poc/internal/graph"
)

func TestRouteAuditCoverageAdmin(t *testing.T) {
	store, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	e := newCrashEnv(t, store)
	platform, tenant := audit.PlatformChain, e.tenant
	chains := map[string]bool{platform: true, tenant: true}

	checkPair := func(chain, action, objectType, objectID, result, reason string, since int64, actorID string) []audit.Event {
		t.Helper()
		events, _, err := store.List(e.ctx, chain, audit.Filter{Action: action, Actor: actorID, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		var got []audit.Event
		for _, event := range events {
			if event.Seq > since {
				got = append(got, event)
			}
		}
		sort.Slice(got, func(i, j int) bool { return got[i].Seq < got[j].Seq })
		if len(got) != 2 || got[0].Phase != "intent" || got[1].Phase != "outcome" {
			t.Fatalf("%s %s events = %#v; want linked intent and outcome", chain, action, got)
		}
		in, out := got[0], got[1]
		if in.OperationID == "" || in.OperationID != out.OperationID || in.RequestID == "" || in.RequestID != out.RequestID || in.ActorType != "user" || out.ActorType != "user" || in.ActorID == nil || out.ActorID == nil || *in.ActorID != actorID || *out.ActorID != actorID {
			t.Fatalf("%s %s attribution = %#v", chain, action, got)
		}
		if in.ObjectType != objectType || out.ObjectType != objectType || (objectID != "" && (out.ObjectID == nil || *out.ObjectID != objectID)) || out.Result == nil || *out.Result != result || out.ReasonCode != reason {
			t.Fatalf("%s %s payload = %#v", chain, action, got)
		}
		return got
	}
	lastSeq := func(chain, action string) int64 {
		t.Helper()
		events, _, err := store.List(e.ctx, chain, audit.Filter{Action: action, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		var max int64
		for _, event := range events {
			if event.Seq > max {
				max = event.Seq
			}
		}
		return max
	}
	checkRolePair := func(action, bindingID, userID, roleCode, scopeKind, scopeID string, since int64) {
		t.Helper()
		pair := checkPair(tenant, action, "role_binding", bindingID, "success", "none", since, e.tenantAdminActor())
		event := pair[1]
		if event.SubjectID == nil || *event.SubjectID != userID || event.RoleCode == nil || *event.RoleCode != roleCode || event.ScopeKind == nil || *event.ScopeKind != scopeKind || (scopeID == "" && event.ScopeID != nil) || (scopeID != "" && (event.ScopeID == nil || *event.ScopeID != scopeID)) {
			t.Fatalf("%s role attribution = %#v", action, pair)
		}
	}

	t.Run("tenant_provision_list_and_delete", func(t *testing.T) {
		slug := strings.ReplaceAll(strings.ToLower(graph.NewID("coverage")), "_", "-")
		adminEmail := "tenant-" + slug + "@example.test"
		before := lastSeq(platform, "tenant.provision")
		var provisioned struct {
			ID string `json:"id"`
		}
		if code := e.call(e.adminTK, http.MethodPost, "/api/platform/tenants", map[string]string{"name": "Coverage Tenant", "slug": slug, "country": "GB", "adminEmail": adminEmail, "adminName": "Coverage Admin", "adminPassword": e.adminPW}, &provisioned); code != http.StatusCreated {
			t.Fatalf("provision status = %d", code)
		}
		checkPair(platform, "tenant.provision", "tenant", provisioned.ID, "success", "none", before, e.adminID)
		chains[platform] = true
		tenantToken := e.login(adminEmail, e.adminPW)
		signer, err := authn.NewSigner(e.seed)
		if err != nil {
			t.Fatal(err)
		}
		claims, err := signer.Verify(tenantToken)
		if err != nil {
			t.Fatal(err)
		}
		sessionID := claims.SID
		deleted := false
		t.Cleanup(func() {
			if deleted {
				return
			}
			if err := e.g.DeleteInstitution(e.ctx, provisioned.ID); err != nil {
				t.Errorf("tenant cleanup failed")
			}
			if _, err := e.g.DeleteSessionsByTenant(e.ctx, provisioned.ID); err != nil {
				t.Errorf("tenant session cleanup failed")
			}
			if err := e.g.DeleteEmail(e.ctx, adminEmail); err != nil {
				t.Errorf("tenant email cleanup failed")
			}
		})
		before = lastSeq(platform, "tenant.list")
		if code := e.call(e.adminTK, http.MethodGet, "/api/platform/tenants", nil, nil); code != http.StatusOK {
			t.Fatalf("tenant list status = %d", code)
		}
		checkPair(platform, "tenant.list", "tenant", "", "success", "none", before, e.adminID)

		wrongBefore := lastSeq(platform, "tenant.delete")
		if code := e.call(e.adminTK, http.MethodDelete, "/api/platform/tenants/"+provisioned.ID, map[string]string{"confirmSlug": "wrong"}, nil); code != http.StatusBadRequest {
			t.Fatalf("wrong confirmation status = %d", code)
		}
		if _, err := e.g.Tenant(e.ctx, provisioned.ID); err != nil {
			t.Fatalf("wrong confirmation changed tenant state: %v", err)
		}
		if lastSeq(platform, "tenant.delete") != wrongBefore {
			t.Fatal("wrong confirmation wrote a tenant.delete event")
		}
		before = lastSeq(platform, "tenant.delete")
		if code := e.call(e.adminTK, http.MethodDelete, "/api/platform/tenants/"+provisioned.ID, map[string]string{"confirmSlug": slug}, nil); code != http.StatusNoContent {
			t.Fatalf("delete status = %d", code)
		}
		deleted = true
		checkPair(platform, "tenant.delete", "tenant", provisioned.ID, "success", "none", before, e.adminID)
		if _, err := e.g.Tenant(e.ctx, provisioned.ID); err != graph.ErrNotFound {
			t.Fatalf("tenant remains after delete: %v", err)
		}
		if _, err := e.g.GetSession(e.ctx, sessionID); err != graph.ErrNotFound {
			t.Fatalf("tenant session remains after delete: %v", err)
		}
	})

	t.Run("user_and_role_routes", func(t *testing.T) {
		before := lastSeq(tenant, "user.list")
		if code := e.call(e.token, http.MethodGet, "/api/users", nil, nil); code != http.StatusOK {
			t.Fatalf("user list status = %d", code)
		}
		checkPair(tenant, "user.list", "user", "", "success", "none", before, e.tenantAdminActor())
		before = lastSeq(platform, "user.list")
		if code := e.call(e.adminTK, http.MethodGet, "/api/users", nil, nil); code != http.StatusForbidden {
			t.Fatalf("platform user list status = %d", code)
		}
		denied, _, err := store.List(e.ctx, platform, audit.Filter{Action: "user.list", Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		var rows []audit.Event
		for _, event := range denied {
			if event.Seq > before {
				rows = append(rows, event)
			}
		}
		if len(rows) != 1 || rows[0].Phase != "outcome" || rows[0].Result == nil || *rows[0].Result != "denied" || rows[0].ReasonCode != "permission_denied" || rows[0].ActorID == nil || *rows[0].ActorID != e.adminID {
			t.Fatalf("platform denied user.list = %#v", rows)
		}

		email := strings.ToLower(graph.NewID("coverage-user")) + "@example.test"
		before = lastSeq(tenant, "user.create")
		var created struct {
			ID    string `json:"id"`
			Roles []struct {
				ID string `json:"id"`
			} `json:"roles"`
		}
		input := map[string]any{"email": email, "displayName": "Coverage Student", "password": e.adminPW, "role": map[string]string{"role": "student", "scopeKind": authz.ScopeTenant}}
		if code := e.call(e.token, http.MethodPost, "/api/users", input, &created); code != http.StatusCreated {
			t.Fatalf("user create status = %d", code)
		}
		checkPair(tenant, "user.create", "user", created.ID, "success", "none", before, e.tenantAdminActor())
		before = lastSeq(tenant, "user.create")
		if code := e.call(e.token, http.MethodPost, "/api/users", input, nil); code != http.StatusConflict {
			t.Fatalf("duplicate user status = %d", code)
		}
		checkPair(tenant, "user.create", "user", "", "error", "conflict", before, e.tenantAdminActor())

		studentToken := e.login(email, e.adminPW)
		before = lastSeq(tenant, "user.create")
		if code := e.call(studentToken, http.MethodPost, "/api/users", map[string]string{"email": "denied-" + email, "displayName": "Denied", "password": e.adminPW}, nil); code != http.StatusForbidden {
			t.Fatalf("student user.create status = %d", code)
		}
		denied, _, err = store.List(e.ctx, tenant, audit.Filter{Action: "user.create", Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		rows = nil
		for _, event := range denied {
			if event.Seq > before {
				rows = append(rows, event)
			}
		}
		if len(rows) != 1 || rows[0].Phase != "outcome" || rows[0].Result == nil || *rows[0].Result != "denied" || rows[0].ReasonCode != "permission_denied" || rows[0].ActorID == nil || *rows[0].ActorID != created.ID {
			t.Fatalf("student denied user.create = %#v", rows)
		}

		before = lastSeq(tenant, "role.assign")
		var binding struct {
			ID string `json:"id"`
		}
		if code := e.call(e.token, http.MethodPost, "/api/users/"+created.ID+"/roles", map[string]string{"role": "teacher", "scopeKind": "tenant"}, &binding); code != http.StatusCreated {
			t.Fatalf("role assign status = %d", code)
		}
		checkRolePair("role.assign", binding.ID, created.ID, "teacher", "tenant", "", before)
		before = lastSeq(tenant, "role.remove")
		if code := e.call(e.token, http.MethodDelete, "/api/users/"+created.ID+"/roles/"+binding.ID, nil, nil); code != http.StatusNoContent {
			t.Fatalf("role remove status = %d", code)
		}
		checkRolePair("role.remove", binding.ID, created.ID, "teacher", "tenant", "", before)
	})

	for chain := range chains {
		verified, err := store.Verify(e.ctx, chain)
		if err != nil || !verified.OK {
			t.Errorf("chain %s verify = %#v, err=%v", chain, verified, err)
		}
	}
}

func (e *crashEnv) tenantAdminActor() string {
	e.t.Helper()
	claims, err := authn.NewSigner(e.seed)
	if err != nil {
		e.t.Fatal(err)
	}
	p, err := claims.Verify(e.token)
	if err != nil {
		e.t.Fatal(err)
	}
	return p.Subject
}
