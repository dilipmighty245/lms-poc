package main

import "testing"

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
