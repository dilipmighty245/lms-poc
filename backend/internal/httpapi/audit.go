package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/authz"
)

func (s *Server) auditEvents(c *Call) {
	chain, permission := auditChain(c.P), auditPermission(c.P)
	if !c.Allow(permission, authz.Resource{}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	f, ok := auditFilter(c.R)
	if !ok {
		c.Fail(http.StatusBadRequest, "invalid audit query")
		return
	}
	if !c.BeginAudit("audit_chain", "") {
		return
	}
	events, next, err := c.S.store.List(c.R.Context(), chain, f)
	if err != nil {
		if err == audit.ErrBadCursor {
			c.Failed("validation_failed")
			c.Fail(http.StatusBadRequest, "invalid audit cursor")
			return
		}
		c.Failed("internal_error")
		c.Fail(http.StatusServiceUnavailable, "audit unavailable")
		return
	}
	for i := range events {
		events[i].OccurredAt = events[i].OccurredAt.UTC()
	}
	c.Succeeded()
	c.JSON(http.StatusOK, struct {
		Events     []audit.Event `json:"events"`
		NextCursor string        `json:"nextCursor,omitempty"`
	}{events, next})
}

func (s *Server) auditVerify(c *Call) {
	chain, permission := auditChain(c.P), auditPermission(c.P)
	if !c.Allow(permission, authz.Resource{}) {
		c.AuditDenied("permission_denied")
		c.Fail(http.StatusForbidden, "forbidden")
		return
	}
	if !c.BeginAudit("audit_chain", "") {
		return
	}
	result, err := c.S.store.Verify(c.R.Context(), chain)
	if err != nil {
		c.Failed("internal_error")
		c.Fail(http.StatusServiceUnavailable, "audit unavailable")
		return
	}
	c.Succeeded()
	c.JSON(http.StatusOK, struct {
		Chain       string `json:"chain"`
		OK          bool   `json:"ok"`
		Checked     int    `json:"checked"`
		FirstBadSeq int64  `json:"firstBadSeq"`
	}{result.Chain, result.OK, result.Checked, result.FirstBadSeq})
}

func auditChain(p authz.Principal) string {
	if p.Platform {
		return audit.PlatformChain
	}
	return p.TenantID
}

func auditPermission(p authz.Principal) string {
	if p.Platform {
		return authz.PlatformAuditRead
	}
	return authz.AuditRead
}

func auditFilter(r *http.Request) (audit.Filter, bool) {
	q := r.URL.Query()
	f := audit.Filter{Object: q.Get("object"), Actor: q.Get("actor"), Action: q.Get("action"), Cursor: q.Get("cursor"), Limit: 50}
	if raw := q.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			return audit.Filter{}, false
		}
		f.Limit = limit
	}
	if raw := q.Get("from"); raw != "" {
		v, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return audit.Filter{}, false
		}
		f.From = v.UTC()
	}
	if raw := q.Get("to"); raw != "" {
		v, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return audit.Filter{}, false
		}
		f.To = v.UTC()
	}
	if raw := q.Get("unresolved"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return audit.Filter{}, false
		}
		f.Unresolved = v
	}
	return f, true
}
