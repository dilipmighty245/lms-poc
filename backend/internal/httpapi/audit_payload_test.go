//go:build integration

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"lms-poc/internal/audit"
	"lms-poc/internal/graph"
)

func TestAuditPayloadAllowList(t *testing.T) {
	for _, name := range []string{"KUBECONFIG", "LMS_AUDIT_DSN", "LMS_AUDIT_MIGRATE_DSN", "LMS_AUDIT_RUNTIME_PASSWORD"} {
		if os.Getenv(name) == "" {
			t.Skip(name + " is required")
		}
	}
	store, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	e := newCrashEnv(t, store)
	canaryPassword := "Canary-password-867!"
	canaryEmail := "canary.person@example.org"
	canarySlug := strings.ReplaceAll(strings.ToLower(e.slug+"canary"), "_", "-")
	studentEmail := "canary.student." + strings.ToLower(graph.NewID("audit")) + "@example.org"
	sentinels := []string{canaryEmail, studentEmail, "CanaryDisplayName", "CanaryTenantName", canarySlug, "CanaryCourseTitle", "CanarySummary", "CanaryLessonBody", "CanaryRoleName", canaryPassword, e.adminPW, "Canary-wrong-password", "CanaryRefreshToken"}

	var tenant struct{ ID string }
	if code := e.call(e.adminTK, http.MethodPost, "/api/platform/tenants", map[string]string{"name": "CanaryTenantName", "slug": canarySlug, "country": "GB", "adminEmail": canaryEmail, "adminName": "CanaryDisplayName", "adminPassword": canaryPassword}, &tenant); code != http.StatusCreated {
		t.Fatalf("canary tenant create status = %d", code)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = e.g.DeleteInstitution(ctx, tenant.ID)
		_, _ = e.g.DeleteSessionsByTenant(ctx, tenant.ID)
		_ = e.g.DeleteEmail(ctx, canaryEmail)
		_ = e.g.DeleteEmail(ctx, studentEmail)
	})
	canaryToken := e.login(canaryEmail, canaryPassword)
	if code := e.call("", http.MethodPost, "/api/auth/login", map[string]string{"email": canaryEmail, "password": "Canary-wrong-password"}, nil); code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d", code)
	}
	userInput := map[string]any{"email": studentEmail, "displayName": "CanaryDisplayName", "password": canaryPassword, "role": map[string]string{"role": "student", "scopeKind": "tenant"}}
	if code := e.call(canaryToken, http.MethodPost, "/api/users", userInput, nil); code != http.StatusCreated {
		t.Fatalf("canary user create status = %d", code)
	}
	studentToken := e.login(studentEmail, canaryPassword)
	refreshReq := httptest.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/login", bytes.NewBufferString(`{"email":"`+studentEmail+`","password":"`+canaryPassword+`"}`))
	refreshReq.Header.Set("Content-Type", "application/json")
	refreshResp := httptest.NewRecorder()
	e.server.Handler().ServeHTTP(refreshResp, refreshReq)
	if refreshResp.Code != http.StatusOK || len(refreshResp.Result().Cookies()) == 0 {
		t.Fatalf("refresh token login status = %d", refreshResp.Code)
	}
	sentinels = append(sentinels, refreshResp.Result().Cookies()[0].Value)
	if code := e.call(canaryToken, http.MethodPost, "/api/users", map[string]any{"email": canaryEmail, "displayName": "CanaryDisplayName", "password": canaryPassword, "role": map[string]string{"role": "student", "scopeKind": "tenant"}}, nil); code != http.StatusConflict {
		t.Fatalf("duplicate email status = %d", code)
	}
	if code := e.call(studentToken, http.MethodPost, "/api/users", map[string]any{"email": "canary-denied@example.org", "displayName": "CanaryDisplayName", "password": canaryPassword, "role": map[string]string{"role": "CanaryRoleName", "scopeKind": "tenant"}}, nil); code != http.StatusForbidden {
		t.Fatalf("denied create user status = %d", code)
	}
	var course struct {
		ID string `json:"id"`
	}
	body := map[string]any{"title": "CanaryCourseTitle", "summary": "CanarySummary", "modules": []map[string]any{{"title": "CanaryRoleName", "lessons": []map[string]any{{"title": "CanaryDisplayName", "kind": "text", "body": "CanaryLessonBody", "minutes": 1}}}}}
	reqBody, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, e.srv.URL+"/api/courses", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+canaryToken)
	req.Header.Set("X-Forwarded-For", "198.51.100.77")
	req.RemoteAddr = "127.0.0.1:1234"
	resp := httptest.NewRecorder()
	e.server.Handler().ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("canary course status = %d", resp.Code)
	}
	if err := json.NewDecoder(resp.Body).Decode(&course); err != nil {
		t.Fatal(err)
	}

	owner, err := pgxpool.New(context.Background(), os.Getenv("LMS_AUDIT_MIGRATE_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	for _, chain := range []string{audit.PlatformChain, e.tenant, tenant.ID} {
		rows, err := owner.Query(context.Background(), `SELECT to_jsonb(events)::text, ip_class, action FROM audit.events WHERE chain_id=$1 ORDER BY seq`, chain)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for rows.Next() {
			var row, ipClass, action string
			if err := rows.Scan(&row, &ipClass, &action); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			count++
			lower := strings.ToLower(row)
			for _, sentinel := range sentinels {
				if strings.Contains(lower, strings.ToLower(sentinel)) {
					t.Errorf("audit event on %s contains sentinel %q", chain, sentinel)
				}
			}
			if strings.Contains(row, "@") || regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`).MatchString(row) {
				t.Errorf("audit event on %s contains email or raw IP", chain)
			}
			var columns map[string]any
			if err := json.Unmarshal([]byte(row), &columns); err != nil {
				t.Fatal(err)
			}
			for column, value := range columns {
				if column != "occurred_at" {
					if text, ok := value.(string); ok && net.ParseIP(text) != nil {
						t.Errorf("audit event on %s column %s contains raw IP", chain, column)
					}
				}
			}
			if ipClass != "public" && ipClass != "private" && ipClass != "loopback" && ipClass != "unknown" {
				t.Errorf("audit event ip_class = %q", ipClass)
			}
			if chain == tenant.ID && action == "course.create" && ipClass != "loopback" {
				t.Errorf("X-Forwarded-For changed course ip_class to %q", ipClass)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		if count == 0 {
			t.Errorf("chain %s has no stored events", chain)
		}
	}
}
