package graph

import (
	"context"
	"errors"
	"fmt"
)

// DeleteOtherSessions revokes only this tenant/subject's other sessions. Physical
// deletion also prevents a concurrent stale refresh patch from resurrecting one.
func (g *Graph) DeleteOtherSessions(ctx context.Context, subjectID, tenantID, keepID string) (int, error) {
	p, err := g.platform(ctx)
	if err != nil {
		return 0, err
	}
	all, err := p.GetAllSessions(ctx)
	if err != nil {
		return 0, mapErr(err)
	}
	deleted := 0
	var failures []error
	for _, n := range all {
		if n.Spec.SubjectID != subjectID || n.Spec.TenantID != tenantID || n.DisplayName() == keepID {
			continue
		}
		if err := g.deleteSession(ctx, n.Name); err != nil {
			failures = append(failures, fmt.Errorf("revoke other session: %w", err))
			continue
		}
		deleted++
		id := n.DisplayName()
		waitForCachedUpdate(ctx, func() bool { _, err := g.GetSession(ctx, id); return err == ErrNotFound })
	}
	return deleted, errors.Join(failures...)
}
