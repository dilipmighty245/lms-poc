package audit

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestConnectionFailureClass(t *testing.T) {
	timeout := &net.OpError{Op: "dial", Net: "tcp", Err: timeoutError{}}
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	dns := &net.DNSError{Err: "no such host", Name: "postgres.invalid"}
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "password authentication", err: &pgconn.PgError{Code: "28P01"}, want: "authentication failed"},
		{name: "authorization", err: &pgconn.PgError{Code: "28000"}, want: "authentication failed"},
		{name: "database missing", err: &pgconn.PgError{Code: "3D000"}, want: "database missing"},
		{name: "other postgres error", err: &pgconn.PgError{Code: "XX000"}, want: "other"},
		{name: "context deadline", err: context.DeadlineExceeded, want: "timeout"},
		{name: "network timeout", err: timeout, want: "timeout"},
		{name: "network refused", err: refused, want: "network refused or unreachable"},
		{name: "dns failure", err: dns, want: "network refused or unreachable"},
		{name: "plain error", err: errors.New("broken"), want: "other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := connectionFailureClass(tt.err); got != tt.want {
				t.Fatalf("connectionFailureClass() = %q, want %q", got, tt.want)
			}
		})
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }
