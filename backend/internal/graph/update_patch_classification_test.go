package graph

import (
	"context"
	"errors"
	"net"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestClassifyUpdatePatchErrors(t *testing.T) {
	networkErr := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
	tests := []struct {
		name      string
		err       error
		ambiguous bool
	}{
		{"deadline", context.DeadlineExceeded, true},
		{"transport", networkErr, true},
		{"timeout status", apierrors.NewTimeoutError("timeout", 1), true},
		{"server error status", apierrors.NewInternalError(errors.New("server error")), true},
		{"invalid", apierrors.NewInvalid(schema.GroupKind{Group: "test", Kind: "Thing"}, "x", nil), false},
		{"not found", apierrors.NewNotFound(schema.GroupResource{Group: "test", Resource: "things"}, "x"), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for name, classify := range map[string]func(error) error{
				"session":        classifyUpdatePatchError,
				"user":           classifyUpdatePatchError,
				"platform admin": classifyUpdatePatchError,
			} {
				got := classify(tc.err)
				var ambiguous *AmbiguousWriteError
				if errors.As(got, &ambiguous) != tc.ambiguous {
					t.Errorf("%s classification = %T, ambiguous=%v; want ambiguous=%v", name, got, ambiguous != nil, tc.ambiguous)
				}
				if tc.name == "not found" && got != ErrNotFound {
					t.Errorf("%s classification = %v, want ErrNotFound", name, got)
				}
			}
		})
	}
}
