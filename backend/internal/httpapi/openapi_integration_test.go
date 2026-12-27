//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

type conformanceEnv struct {
	t      *testing.T
	d      *openAPIDoc
	srv    *httptest.Server
	client *http.Client
}

func (e *conformanceEnv) call(token, method, path string, input any, want int) map[string]any {
	e.t.Helper()
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			e.t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, body)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	pathItem := e.d.paths()[pathTemplate(e.d.paths(), path)]
	op := entries(pathItem)[strings.ToLower(method)]
	if op == nil {
		e.t.Fatalf("%s %s missing from spec", method, path)
	}
	responses := entries(field(op, "responses"))
	response := responses[fmt.Sprint(resp.StatusCode)]
	if response == nil {
		e.t.Errorf("%s %s returned undeclared status %d", method, path, resp.StatusCode)
	}
	if resp.StatusCode != want {
		e.t.Errorf("%s %s status = %d, want %d (body %s)", method, path, resp.StatusCode, want, b)
	}
	var decoded any
	if len(b) > 0 {
		if err := json.Unmarshal(b, &decoded); err != nil {
			e.t.Errorf("%s %s invalid JSON: %v", method, path, err)
			return nil
		}
	}
	if response != nil && len(b) > 0 {
		schema := responseSchema(e.d, response)
		if err := validateSchema(e.d, schema, decoded, method+" "+path); err != nil {
			e.t.Errorf("%s %s response: %v", method, path, err)
		}
	}
	value, _ := decoded.(map[string]any)
	if array, ok := decoded.([]any); ok {
		value = map[string]any{"items": array}
	}
	return value
}

func pathTemplate(paths map[string]*yaml.Node, path string) string {
	path = strings.SplitN(path, "?", 2)[0]
	parts := strings.Split(path, "/")
	for pattern := range paths {
		want := strings.Split(pattern, "/")
		if len(want) != len(parts) {
			continue
		}
		matches := true
		for i := range want {
			if strings.HasPrefix(want[i], "{") && strings.HasSuffix(want[i], "}") {
				continue
			}
			if want[i] != parts[i] {
				matches = false
				break
			}
		}
		if matches {
			return pattern
		}
	}
	return path
}

func TestResponseConformance(t *testing.T) {
	for _, key := range []string{"KUBECONFIG", "LMS_AUDIT_DSN"} {
		if os.Getenv(key) == "" {
			t.Skip(key + " is required")
		}
	}
	d, _ := loadOpenAPI(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g, err := graph.Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	store, err := audit.Open(ctx, os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	seed := authn.GenerateSeed()
	signer, err := authn.NewSigner(seed)
	if err != nil {
		t.Fatal(err)
	}
	suffix := strings.ReplaceAll(strings.ToLower(graph.NewID("oc")), "_", "-")
	adminID, adminEmail, password := graph.NewID("pa"), suffix+"@example.test", "Conformance-password-742!"
	hash, err := authn.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.CreatePlatformAdmin(ctx, graph.PlatformAdmin{ID: adminID, Email: adminEmail, DisplayName: "Conformance", Status: "active", PwHash: hash}); err != nil {
		t.Fatal(err)
	}
	if err := g.PutEmail(ctx, adminEmail, graph.EmailEntry{TenantID: graph.PlatformTenant, UserID: adminID}); err != nil {
		_ = g.DeletePlatformAdmin(ctx, adminID)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := g.DeletePlatformAdmin(cleanupCtx, adminID); err != nil {
			t.Errorf("platform admin cleanup failed: %v", err)
		}
		if err := g.DeleteEmail(cleanupCtx, adminEmail); err != nil {
			t.Errorf("platform admin email cleanup failed: %v", err)
		}
	})
	cfg := Config{CookieSecure: false}
	srv := httptest.NewServer(New(g, signer, store, cfg).Handler())
	t.Cleanup(srv.Close)
	e := &conformanceEnv{t: t, d: d, srv: srv, client: srv.Client()}
	login := func(email string) (string, *http.Response) {
		b, _ := json.Marshal(map[string]string{"email": email, "password": password})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/auth/login", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := e.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login %s status = %d", email, resp.StatusCode)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		checkResponse(t, d, http.MethodPost, "/api/auth/login", resp.StatusCode, raw, value)
		return value["accessToken"].(string), resp
	}
	platform, loginResp := login(adminEmail)
	if len(loginResp.Cookies()) == 0 {
		t.Fatal("login did not set refresh cookie")
	}
	cookie := loginResp.Cookies()[0]
	if cookie.Name != "lms_refresh" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure != cfg.CookieSecure {
		t.Errorf("refresh cookie = %#v", cookie)
	}
	refreshReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/auth/refresh", nil)
	refreshReq.AddCookie(cookie)
	refreshResp, err := e.client.Do(refreshReq)
	if err != nil {
		t.Fatal(err)
	}
	refreshBody, _ := io.ReadAll(refreshResp.Body)
	_ = refreshResp.Body.Close()
	if refreshResp.StatusCode != http.StatusOK {
		t.Fatalf("refresh status = %d, body = %s", refreshResp.StatusCode, refreshBody)
	}
	var refreshed map[string]any
	_ = json.Unmarshal(refreshBody, &refreshed)
	checkResponse(t, d, http.MethodPost, "/api/auth/refresh", refreshResp.StatusCode, refreshBody, refreshed)
	newCookie := refreshResp.Cookies()[0]
	if newCookie.Name != "lms_refresh" || !newCookie.HttpOnly || newCookie.SameSite != http.SameSiteStrictMode || newCookie.Secure != cfg.CookieSecure {
		t.Errorf("refreshed cookie = %#v", newCookie)
	}
	platform = refreshed["accessToken"].(string)
	e.call(platform, http.MethodGet, "/api/platform/tenants", nil, http.StatusOK)
	provisioned := e.call(platform, http.MethodPost, "/api/platform/tenants", map[string]any{"name": "Conformance", "slug": "cf-" + suffix, "country": "GB", "adminEmail": "tenant-" + suffix + "@example.test", "adminName": "Tenant Admin", "adminPassword": password}, http.StatusCreated)
	if provisioned == nil {
		t.Fatal("tenant provision missing body")
	}
	tenantID := provisioned["id"].(string)
	tenantEmail := "tenant-" + suffix + "@example.test"
	tenantDeleted := false
	t.Cleanup(func() {
		if tenantDeleted {
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := g.DeleteInstitution(cleanupCtx, tenantID); err != nil {
			t.Errorf("tenant cleanup failed: %v", err)
		}
		if _, err := g.DeleteSessionsByTenant(cleanupCtx, tenantID); err != nil {
			t.Errorf("tenant session cleanup failed: %v", err)
		}
		if err := g.DeleteEmail(cleanupCtx, tenantEmail); err != nil {
			t.Errorf("tenant email cleanup failed: %v", err)
		}
	})
	var tenants []map[string]any
	list := e.call(platform, http.MethodGet, "/api/platform/tenants", nil, http.StatusOK)
	for _, item := range list["items"].([]any) {
		tenant := item.(map[string]any)
		if tenant["slug"] == "cf-"+suffix {
			tenants = append(tenants, tenant)
		}
	}
	if len(tenants) != 1 {
		t.Fatalf("created tenant count = %d", len(tenants))
	}
	if tenants[0]["id"] != tenantID {
		t.Fatalf("provisioned tenant ID = %v, listed ID = %v", tenantID, tenants[0]["id"])
	}
	admin, _ := login(tenantEmail)
	e.call(admin, http.MethodGet, "/api/me", nil, http.StatusOK)
	e.call(admin, http.MethodGet, "/api/me/dashboard", nil, http.StatusOK)
	e.call(admin, http.MethodGet, "/api/me/enrolments", nil, http.StatusOK)
	e.call(admin, http.MethodGet, "/api/courses", nil, http.StatusOK)
	created := e.call(admin, http.MethodPost, "/api/courses", map[string]any{"title": "Conformance course", "modules": []any{map[string]any{"title": "Module", "lessons": []any{map[string]any{"title": "Lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, http.StatusCreated)
	courseID := created["id"].(string)
	e.call(admin, http.MethodGet, "/api/courses", nil, http.StatusOK)
	e.call(admin, http.MethodGet, "/api/courses/"+courseID+"/draft", nil, http.StatusOK)
	e.call(admin, http.MethodPut, "/api/courses/"+courseID+"/draft", map[string]any{"title": "Conformance course updated", "modules": []any{map[string]any{"title": "Module", "lessons": []any{map[string]any{"title": "Lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, http.StatusOK)
	e.call(admin, http.MethodPost, "/api/courses/"+courseID+"/publish", nil, http.StatusOK)
	e.call(admin, http.MethodGet, "/api/courses/"+courseID, nil, http.StatusOK)
	user := e.call(admin, http.MethodPost, "/api/users", map[string]any{"email": "student-" + suffix + "@example.test", "displayName": "Student", "password": password, "role": map[string]string{"role": "student"}}, http.StatusCreated)
	e.call(admin, http.MethodGet, "/api/users", nil, http.StatusOK)
	e.call(admin, http.MethodGet, "/api/roles", nil, http.StatusOK)
	roleName := "content_author"
	binding := e.call(admin, http.MethodPost, "/api/users/"+user["id"].(string)+"/roles", map[string]string{"role": roleName}, http.StatusCreated)
	e.call(admin, http.MethodDelete, "/api/users/"+user["id"].(string)+"/roles/"+binding["id"].(string), nil, http.StatusNoContent)
	student, _ := login("student-" + suffix + "@example.test")
	enrol := e.call(student, http.MethodPost, "/api/courses/"+courseID+"/enrolments", nil, http.StatusCreated)
	enrolID := enrol["id"].(string)
	outline := e.call(student, http.MethodGet, "/api/enrolments/"+enrolID+"/outline", nil, http.StatusOK)
	lessonID := firstLessonID(outline)
	e.call(student, http.MethodGet, "/api/enrolments/"+enrolID+"/lessons/"+lessonID, nil, http.StatusOK)
	e.call(student, http.MethodPut, "/api/enrolments/"+enrolID+"/lessons/"+lessonID+"/completion", nil, http.StatusOK)
	e.call(platform, http.MethodGet, "/api/audit/events?limit=10", nil, http.StatusOK)
	e.call(platform, http.MethodGet, "/api/audit/events?cursor=bad", nil, http.StatusBadRequest)
	e.call(platform, http.MethodGet, "/api/audit/verify", nil, http.StatusOK)
	e.call("", http.MethodGet, "/api/me", nil, http.StatusUnauthorized)
	e.call(platform, http.MethodGet, "/api/courses", nil, http.StatusForbidden)
	e.call(admin, http.MethodGet, "/api/courses/c_missing", nil, http.StatusNotFound)
	e.call(admin, http.MethodPost, "/api/users", map[string]any{"email": "student-" + suffix + "@example.test", "displayName": "Duplicate", "password": password, "role": map[string]string{"role": "student"}}, http.StatusConflict)
	e.call(platform, http.MethodDelete, "/api/platform/tenants/"+tenantID, map[string]string{"confirmSlug": "cf-" + suffix}, http.StatusNoContent)
	tenantDeleted = true
	logoutReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/auth/logout", nil)
	logoutReq.AddCookie(newCookie)
	logoutReq.Header.Set("Authorization", "Bearer "+platform)
	logoutResp, err := e.client.Do(logoutReq)
	if err != nil {
		t.Fatal(err)
	}
	logoutBody, _ := io.ReadAll(logoutResp.Body)
	_ = logoutResp.Body.Close()
	checkResponse(t, d, http.MethodPost, "/api/auth/logout", logoutResp.StatusCode, logoutBody, nil)
	if logoutResp.StatusCode != http.StatusNoContent {
		t.Errorf("logout status = %d, want %d", logoutResp.StatusCode, http.StatusNoContent)
	}
	if len(logoutResp.Cookies()) == 0 {
		t.Error("logout did not clear refresh cookie")
	} else {
		logoutCookie := logoutResp.Cookies()[0]
		if logoutCookie.Name != "lms_refresh" || !logoutCookie.HttpOnly || logoutCookie.SameSite != http.SameSiteStrictMode || logoutCookie.Secure != cfg.CookieSecure {
			t.Errorf("logout cookie = %#v", logoutCookie)
		}
	}
}

func firstLessonID(outline map[string]any) string {
	modules := outline["modules"].([]any)
	lessons := modules[0].(map[string]any)["lessons"].([]any)
	return lessons[0].(map[string]any)["id"].(string)
}

func checkResponse(t *testing.T, d *openAPIDoc, method, path string, status int, body []byte, value any) {
	t.Helper()
	op := entries(d.paths()[path])[strings.ToLower(method)]
	response := entries(field(op, "responses"))[fmt.Sprint(status)]
	if response == nil {
		t.Errorf("%s %s returned undeclared status %d", method, path, status)
		return
	}
	if len(body) == 0 {
		return
	}
	schema := responseSchema(d, response)
	if err := validateSchema(d, schema, value, method+" "+path); err != nil {
		t.Errorf("%s %s response: %v", method, path, err)
	}
}
