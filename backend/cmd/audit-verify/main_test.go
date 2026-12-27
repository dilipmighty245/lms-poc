package main

import (
	"bytes"
	"testing"
)

func TestMissingDSNErrorIsPrinted(t *testing.T) {
	err := runWithEnv(func(string) string { return "" })
	if err == nil || err.Error() != "audit DSN is not set" {
		t.Fatalf("runWithEnv() error = %v, want audit DSN is not set", err)
	}
	var output bytes.Buffer
	writeError(&output, err)
	if got, want := output.String(), "audit-verify: audit DSN is not set\n"; got != want {
		t.Fatalf("writeError() = %q, want %q", got, want)
	}
}

func TestAuditDSN(t *testing.T) {
	tests := []struct {
		name    string
		verify  string
		runtime string
		want    string
	}{
		{name: "verify DSN takes precedence", verify: "verify", runtime: "runtime", want: "verify"},
		{name: "runtime DSN fallback", runtime: "runtime", want: "runtime"},
		{name: "missing DSN", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := auditDSN(func(key string) string {
				if key == "LMS_AUDIT_VERIFY_DSN" {
					return tt.verify
				}
				return tt.runtime
			})
			if got != tt.want {
				t.Fatalf("auditDSN() = %q, want %q", got, tt.want)
			}
		})
	}
}
