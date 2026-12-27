package graph

import (
	"reflect"
	"testing"
)

func TestEnsurePermission(t *testing.T) {
	got, changed := EnsurePermission([]string{"course:read", "user:manage"}, "audit:read")
	if !changed || !reflect.DeepEqual(got, []string{"course:read", "user:manage", "audit:read"}) {
		t.Fatalf("EnsurePermission() = %v, %v", got, changed)
	}
	got, changed = EnsurePermission(got, "audit:read")
	if changed || !reflect.DeepEqual(got, []string{"course:read", "user:manage", "audit:read"}) {
		t.Fatalf("idempotent EnsurePermission() = %v, %v", got, changed)
	}
}
