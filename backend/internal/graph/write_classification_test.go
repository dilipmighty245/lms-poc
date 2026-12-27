package graph

import (
	"errors"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestClassifyCreateCourseError(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		wantPartial   bool
		wantAmbiguous bool
	}{
		{name: "server error is ambiguous", err: apierrors.NewInternalError(errors.New("server")), wantAmbiguous: true},
		{name: "not found remains typed", err: apierrors.NewNotFound(schema.GroupResource{Resource: "courses"}, "missing")},
		{name: "transport error is ambiguous", err: errors.New("connection lost"), wantAmbiguous: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyCreateCourseError(tt.err)
			var partial *PartialWriteError
			var ambiguous *AmbiguousWriteError
			if errors.As(got, &partial) != tt.wantPartial || errors.As(got, &ambiguous) != tt.wantAmbiguous {
				t.Fatalf("classification = %T (%v), partial=%v ambiguous=%v", got, got, errors.As(got, &partial), errors.As(got, &ambiguous))
			}
			if !tt.wantAmbiguous && !errors.Is(got, ErrNotFound) {
				t.Fatalf("classification = %v, want ErrNotFound", got)
			}
		})
	}
}
