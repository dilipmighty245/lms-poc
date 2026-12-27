package audit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func validEvent() Event {
	return Event{SchemaVersion: 1, OperationID: "op-1", Phase: "intent", ChainID: "tenant-1", ActorType: "user", ActorID: str("user-1"), Action: "course.create", ObjectType: "course", ObjectID: str("course-1"), ReasonCode: "none", RequestID: "req-1", IPClass: "private"}
}

func str(v string) *string { return &v }

func TestCanonicalJSONV1Golden(t *testing.T) {
	e := Event{SchemaVersion: 1, EventID: "e1", OperationID: "o1", Phase: "intent", ChainID: "platform", Seq: 1, OccurredAt: time.Date(2026, 12, 27, 1, 2, 3, 456789000, time.FixedZone("x", 3600)), ActorType: "anonymous", Action: "auth.attempt", ObjectType: "platform", ReasonCode: "none", RequestID: "r1", IPClass: "unknown", PrevHash: zeroHash}
	got := string(CanonicalJSONV1(e))
	want := `{"action":"auth.attempt","actor_id":null,"actor_type":"anonymous","chain_id":"platform","event_id":"e1","ip_class":"unknown","object_id":null,"object_type":"platform","object_version":null,"occurred_at":"2026-12-27T00:02:03.456789Z","operation_id":"o1","phase":"intent","prev_hash":"0000000000000000000000000000000000000000000000000000000000000000","reason_code":"none","request_id":"r1","result":null,"role_code":null,"schema_version":1,"scope_id":null,"scope_kind":null,"seq":1,"subject_id":null,"tenant_id":null}`
	if got != want {
		t.Fatalf("canonical JSON mismatch\n got: %s\nwant: %s", got, want)
	}
}

func TestHashDeterministicAndSensitive(t *testing.T) {
	e := validEvent()
	h1 := Hash(e)
	if h1 != Hash(e) {
		t.Fatal("hash is not deterministic")
	}
	changes := map[string]func(*Event){
		"schema_version": func(e *Event) { e.SchemaVersion++ }, "event_id": func(e *Event) { e.EventID = "event-2" },
		"operation_id": func(e *Event) { e.OperationID = "op-2" }, "phase": func(e *Event) { e.Phase = "outcome"; e.Result = str("success") },
		"chain_id": func(e *Event) { e.ChainID = "tenant-2" }, "tenant_id": func(e *Event) { e.TenantID = str("tenant-1") },
		"seq": func(e *Event) { e.Seq++ }, "occurred_at": func(e *Event) { e.OccurredAt = time.Unix(1, 0) },
		"actor_type": func(e *Event) { e.ActorType = "system" }, "actor_id": func(e *Event) { e.ActorID = str("system-1") },
		"action": func(e *Event) { e.Action = "course.edit" }, "object_type": func(e *Event) { e.ObjectType = "lesson" },
		"object_id": func(e *Event) { e.ObjectID = str("lesson-1") }, "object_version": func(e *Event) { v := 2; e.ObjectVersion = &v },
		"subject_id": func(e *Event) { e.SubjectID = str("user-2") }, "role_code": func(e *Event) { e.RoleCode = str("teacher") },
		"scope_kind": func(e *Event) { e.ScopeKind = str("tenant") }, "scope_id": func(e *Event) { e.ScopeID = str("tenant-1") },
		"result": func(e *Event) { e.Phase = "outcome"; e.Result = str("success") }, "reason_code": func(e *Event) { e.ReasonCode = "internal_error" },
		"request_id": func(e *Event) { e.RequestID = "request-2" }, "ip_class": func(e *Event) { e.IPClass = "public" },
		"prev_hash": func(e *Event) { e.PrevHash = strings.Repeat("a", 64) },
	}
	for field, change := range changes {
		t.Run(field, func(t *testing.T) {
			changed := validEvent()
			change(&changed)
			if h1 == Hash(changed) {
				t.Fatalf("hash did not change when %s changed", field)
			}
		})
	}
}

func TestValidateAllowListsAndRejectsPII(t *testing.T) {
	e := validEvent()
	if err := Validate(e); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}
	for _, id := range []string{"550e8400-e29b-41d4-a716-446655440000", "default-admin", "platform", "e_0123456789abcdef0123"} {
		candidate := validEvent()
		candidate.EventID = id
		candidate.OperationID = id
		candidate.ChainID = id
		candidate.RequestID = id
		candidate.TenantID = str(id)
		candidate.ActorID = str(id)
		candidate.ObjectID = str(id)
		candidate.SubjectID = str(id)
		candidate.ScopeID = str(id)
		if err := Validate(candidate); err != nil {
			t.Errorf("valid identifier %q rejected: %v", id, err)
		}
	}
	cases := []struct {
		name   string
		change func(*Event)
	}{
		{"email event id", func(e *Event) { e.EventID = "person@example.com" }},
		{"email operation id", func(e *Event) { e.OperationID = "person@example.com" }},
		{"email chain id", func(e *Event) { e.ChainID = "person@example.com" }},
		{"email tenant id", func(e *Event) { e.TenantID = str("person@example.com") }},
		{"email actor id", func(e *Event) { e.ActorID = str("person@example.com") }},
		{"email phase", func(e *Event) { e.Phase = "person@example.com" }},
		{"email actor type", func(e *Event) { e.ActorType = "person@example.com" }},
		{"email action", func(e *Event) { e.Action = "person@example.com" }},
		{"email object type", func(e *Event) { e.ObjectType = "person@example.com" }},
		{"email object id", func(e *Event) { e.ObjectID = str("person@example.com") }},
		{"email subject id", func(e *Event) { e.SubjectID = str("person@example.com") }},
		{"email role code", func(e *Event) { e.RoleCode = str("person@example.com") }},
		{"email scope kind", func(e *Event) { e.ScopeKind = str("person@example.com") }},
		{"email scope id", func(e *Event) { e.ScopeID = str("person@example.com") }},
		{"email result", func(e *Event) { e.Phase = "outcome"; e.Result = str("person@example.com") }},
		{"email reason code", func(e *Event) { e.ReasonCode = "person@example.com" }},
		{"email request id", func(e *Event) { e.RequestID = "person@example.com" }},
		{"email ip class", func(e *Event) { e.IPClass = "person@example.com" }},
		{"url", func(e *Event) { e.ObjectID = str("https://example.com/x") }},
		{"long id", func(e *Event) { e.OperationID = strings.Repeat("a", 129) }},
		{"raw ipv4 id", func(e *Event) { e.ObjectID = str("127.0.0.1") }},
		{"raw ipv6 id", func(e *Event) { e.ObjectID = str("::1") }},
		{"uppercase id", func(e *Event) { e.ObjectID = str("Alice") }},
		{"email id", func(e *Event) { e.ObjectID = str("alice@example.org") }},
		{"domain id", func(e *Event) { e.ObjectID = str("example.org") }},
		{"whitespace id", func(e *Event) { e.ObjectID = str("a b") }},
		{"empty chain id", func(e *Event) { e.ChainID = "" }},
		{"empty optional id", func(e *Event) { e.ActorID = str("") }},
		{"unknown action", func(e *Event) { e.Action = "course.delete" }},
		{"intent result", func(e *Event) { e.Result = str("success") }},
		{"bad phase", func(e *Event) { e.Phase = "anything" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := validEvent()
			tc.change(&bad)
			if Validate(bad) == nil {
				t.Fatal("invalid event accepted")
			}
		})
	}
}

func TestCursorRoundTripAndCrossChain(t *testing.T) {
	cursor := encodeCursor("tenant-1", 42)
	chain, seq, err := decodeCursor(cursor, "tenant-1")
	if err != nil || chain != "tenant-1" || seq != 42 {
		t.Fatalf("round trip: %q %d %v", chain, seq, err)
	}
	if _, _, err := decodeCursor(cursor, "tenant-2"); err != ErrBadCursor {
		t.Fatalf("cross-chain cursor error = %v", err)
	}
	if _, err := json.Marshal(validEvent()); err != nil {
		t.Fatal(err)
	}
}
