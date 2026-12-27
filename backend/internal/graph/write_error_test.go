package graph

import (
	"context"
	"errors"
	"net"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestCreateCourseFirstWriteErrorClassification(t *testing.T) {
	status := apierrors.NewInvalid(schema.GroupKind{Group: "directory.lms.io", Kind: "Course"}, "course-1", nil)
	conflict := apierrors.NewConflict(schema.GroupResource{Group: "directory.lms.io", Resource: "courses"}, "course-1", errors.New("conflict"))
	serverTimeout := apierrors.NewServerTimeout(schema.GroupResource{Group: "directory.lms.io", Resource: "courses"}, "create", 1)
	transport := &net.OpError{Op: "write", Net: "tcp", Err: errors.New("connection reset")}
	for _, tc := range []struct {
		name      string
		err       error
		ambiguous bool
	}{
		{"cancelled", context.Canceled, true},
		{"deadline", context.DeadlineExceeded, true},
		{"transport", transport, true},
		{"timeout", apierrors.NewTimeoutError("timed out", 1), true},
		{"server_timeout", serverTimeout, true},
		{"internal_error", apierrors.NewInternalError(errors.New("internal")), true},
		{"service_unavailable", apierrors.NewServiceUnavailable("unavailable"), true},
		{"too_many_requests", apierrors.NewTooManyRequests("rate limited", 1), true},
		{"invalid", status, false},
		{"conflict", conflict, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCreateCourseError(tc.err)
			var ambiguous *AmbiguousWriteError
			if errors.As(got, &ambiguous) != tc.ambiguous {
				t.Fatalf("classified error = %T %v, ambiguous = %v, want %v", got, got, errors.As(got, &ambiguous), tc.ambiguous)
			}
		})
	}
}
