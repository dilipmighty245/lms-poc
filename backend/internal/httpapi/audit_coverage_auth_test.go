//go:build integration

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"lms-poc/internal/audit"
)

func TestRouteAuditCoverageAuth(t *testing.T) {
	store, err := audit.Open(context.Background(), getenvAuditDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	e := newCrashEnv(t, store)

	chains := map[string]bool{audit.PlatformChain: true, e.tenant: true}
	checkPair := func(chain, action, email, password string) {
		t.Helper()
		before, _, err := store.List(e.ctx, chain, audit.Filter{Action: action, Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		var req bytes.Buffer
		_ = json.NewEncoder(&req).Encode(map[string]string{"email": email, "password": password})
		r, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/login", &req)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login status = %d", resp.StatusCode)
		}
		after, _, err := store.List(e.ctx, chain, audit.Filter{Action: action, Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		fresh := newerEvents(after, before)
		if len(fresh) != 2 || fresh[0].Phase != "outcome" || fresh[1].Phase != "intent" {
			t.Fatalf("%s pair = %#v", action, fresh)
		}
		if fresh[0].OperationID != fresh[1].OperationID || fresh[0].RequestID != fresh[1].RequestID {
			t.Fatalf("%s pair ids differ", action)
		}
		if fresh[0].ChainID != chain || fresh[1].ChainID != chain || fresh[0].Result == nil || *fresh[0].Result != "success" {
			t.Fatalf("%s attribution/result = %#v", action, fresh)
		}
	}
	checkPair(audit.PlatformChain, "auth.login", e.adminEM, e.adminPW)
	checkPair(e.tenant, "auth.login", "tenant-"+e.slug+"@example.test", e.adminPW)

	denied := func(email, password, reason string) {
		t.Helper()
		before, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.attempt", Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		var req bytes.Buffer
		_ = json.NewEncoder(&req).Encode(map[string]string{"email": email, "password": password})
		r, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/login", &req)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("denied login status = %d", resp.StatusCode)
		}
		after, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.attempt", Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		fresh := newerEvents(after, before)
		var outcome *audit.Event
		for i := range fresh {
			event := &fresh[i]
			if event.Phase == "outcome" && event.Result != nil && *event.Result == "denied" && event.ReasonCode == reason {
				outcome = event
				break
			}
		}
		if outcome == nil {
			t.Fatalf("denied auth.attempt not recorded: %#v", fresh)
		}
		var intent *audit.Event
		for i := range fresh {
			event := &fresh[i]
			if event.Phase == "intent" && event.OperationID == outcome.OperationID {
				intent = event
				break
			}
		}
		if intent == nil || intent.RequestID != outcome.RequestID {
			t.Fatalf("auth.attempt pair missing or mismatched: %#v", fresh)
		}
		for _, event := range []audit.Event{*intent, *outcome} {
			if event.ActorType != "anonymous" || event.ActorID != nil || event.TenantID != nil {
				t.Fatalf("unexpected anonymous attribution: %#v", event)
			}
			b, _ := json.Marshal(event)
			if strings.Contains(strings.ToLower(string(b)), strings.ToLower(email)) {
				t.Fatalf("email stored in auth event: %s", b)
			}
		}
	}
	// Refresh verifies the account before emitting the account-chain pair.
	checkRefresh := func(email, password, chain string) string {
		t.Helper()
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/login", strings.NewReader(fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)))
		req.Header.Set("Content-Type", "application/json")
		loginResp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		loginResp.Body.Close()
		if loginResp.StatusCode != http.StatusOK || len(loginResp.Cookies()) == 0 {
			t.Fatalf("login for refresh: status=%d cookies=%d", loginResp.StatusCode, len(loginResp.Cookies()))
		}
		before, _, err := store.List(e.ctx, chain, audit.Filter{Action: "auth.refresh", Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		req, _ = http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/refresh", nil)
		req.AddCookie(loginResp.Cookies()[0])
		refreshResp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		refreshResp.Body.Close()
		if refreshResp.StatusCode != http.StatusOK {
			t.Fatalf("refresh status = %d", refreshResp.StatusCode)
		}
		after, _, err := store.List(e.ctx, chain, audit.Filter{Action: "auth.refresh", Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		fresh := newerEvents(after, before)
		if len(fresh) != 2 || fresh[0].Phase != "outcome" || fresh[1].Phase != "intent" || fresh[0].Result == nil || *fresh[0].Result != "success" || fresh[0].ChainID != chain || fresh[1].ChainID != chain || fresh[0].ActorType != "user" || fresh[1].ActorType != "user" || fresh[0].OperationID != fresh[1].OperationID || fresh[0].RequestID != fresh[1].RequestID {
			t.Fatalf("%s refresh pair = %#v", chain, fresh)
		}
		return loginResp.Cookies()[0].Value
	}
	oldTenantCookie := checkRefresh("tenant-"+e.slug+"@example.test", e.adminPW, e.tenant)
	checkRefresh(e.adminEM, e.adminPW, audit.PlatformChain)
	beforeAttempt, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.attempt", Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/auth/refresh", nil)
	parts := strings.SplitN(oldTenantCookie, ".", 2)
	if len(parts) != 2 {
		t.Fatalf("refresh cookie = %q", oldTenantCookie)
	}
	// The first refresh above rotated the token; reuse of its original value must revoke that session.
	req.AddCookie(&http.Cookie{Name: "lms_refresh", Value: oldTenantCookie})
	reuseResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	reuseResp.Body.Close()
	if reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused refresh status = %d", reuseResp.StatusCode)
	}
	sess, err := e.g.GetSession(e.ctx, parts[0])
	if err != nil || !sess.Revoked {
		t.Fatalf("reused token session = %#v, %v", sess, err)
	}
	afterAttempt, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.attempt", Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	foundLockout := false
	freshAttempts := newerEvents(afterAttempt, beforeAttempt)
	for _, event := range freshAttempts {
		if event.Phase == "outcome" && event.Result != nil && *event.Result == "denied" && event.ReasonCode == "lockout" {
			foundLockout = true
			matched := false
			for _, intent := range freshAttempts {
				if intent.Phase == "intent" && intent.OperationID == event.OperationID && intent.RequestID == event.RequestID {
					matched = true
				}
			}
			if !matched {
				t.Fatalf("reused refresh auth.attempt pair missing: %#v", freshAttempts)
			}
		}
	}
	if !foundLockout {
		t.Fatal("reused refresh token did not record lockout denial")
	}

	// Logout records a successful pair on the verified account chain.
	logoutToken := e.login("tenant-"+e.slug+"@example.test", e.adminPW)
	beforeLogout, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "auth.logout", Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if code := e.call(logoutToken, http.MethodPost, "/api/auth/logout", nil, nil); code != http.StatusNoContent {
		t.Fatalf("logout status = %d", code)
	}
	afterLogout, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "auth.logout", Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	logoutPair := newerEvents(afterLogout, beforeLogout)
	if len(logoutPair) != 2 || logoutPair[0].Phase != "outcome" || logoutPair[1].Phase != "intent" || logoutPair[0].Result == nil || *logoutPair[0].Result != "success" || logoutPair[0].ChainID != e.tenant || logoutPair[1].ChainID != e.tenant || logoutPair[0].ActorType != "user" || logoutPair[1].ActorType != "user" || logoutPair[0].OperationID != logoutPair[1].OperationID || logoutPair[0].RequestID != logoutPair[1].RequestID {
		t.Fatalf("logout pair = %#v", logoutPair)
	}

	// Authentication middleware must reject before an audited handler writes any event.
	platformBefore, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	var maxSeq int64
	for _, event := range platformBefore {
		if event.Seq > maxSeq {
			maxSeq = event.Seq
		}
	}
	if code := e.call("", http.MethodPost, "/api/courses", map[string]any{"title": "unauthorized"}, nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated course create status = %d", code)
	}
	platformAfter, _, err := store.List(e.ctx, audit.PlatformChain, audit.Filter{Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	var afterMaxSeq int64
	for _, event := range platformAfter {
		if event.Seq > afterMaxSeq {
			afterMaxSeq = event.Seq
		}
	}
	if afterMaxSeq != maxSeq {
		t.Fatalf("unauthenticated audited route changed platform chain head: before=%d after=%d", maxSeq, afterMaxSeq)
	}
	for _, event := range platformAfter {
		if event.Seq > maxSeq && event.ActorType == "anonymous" {
			t.Fatalf("unauthenticated audited route wrote event: %#v", event)
		}
	}
	denied("unknown-"+e.slug+"@example.test", e.adminPW, "bad_credentials")
	for i := 0; i < 4; i++ {
		denied(e.adminEM, "wrong-password", "bad_credentials")
	}
	denied(e.adminEM, "wrong-password", "lockout")

	for chain := range chains {
		v, err := store.Verify(e.ctx, chain)
		if err != nil || !v.OK {
			t.Fatalf("Verify(%q) = %#v, %v", chain, v, err)
		}
	}
}

func newerEvents(after, before []audit.Event) []audit.Event {
	var max int64
	for _, event := range before {
		if event.Seq > max {
			max = event.Seq
		}
	}
	var out []audit.Event
	for _, event := range after {
		if event.Seq > max {
			out = append(out, event)
		}
	}
	return out
}

func getenvAuditDSN() string { return strings.TrimSpace(os.Getenv("LMS_AUDIT_DSN")) }
