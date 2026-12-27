package httpapi

import (
	"net/http"
	"time"

	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

func (s *Server) changePassword(c *Call) {
	var in struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !c.Decode(&in) {
		return
	}
	if !c.BeginAudit("session", c.Session) {
		return
	}
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	ctx := c.R.Context()
	var email, hash string
	var failed *int
	var locked *int64
	var save func() error
	var change func(string)
	tenantID := c.P.TenantID
	if c.P.Platform {
		tenantID = graph.PlatformTenant
		a, err := s.g.GetPlatformAdmin(ctx, c.P.UserID)
		if err != nil {
			c.Failed("internal_error")
			c.Internal(err)
			return
		}
		email, hash, failed, locked = a.Email, a.PwHash, &a.Failed, &a.LockedUntil
		save = func() error { return s.g.UpdatePlatformAdmin(ctx, *a) }
		change = func(hash string) { a.PwHash = hash; a.MustChangePassword = false; a.Failed = 0; a.LockedUntil = 0 }
	} else {
		u, err := c.T.GetUser(ctx, c.P.UserID)
		if err != nil {
			c.Failed("internal_error")
			c.Internal(err)
			return
		}
		email, hash, failed, locked = u.Email, u.PwHash, &u.Failed, &u.LockedUntil
		save = func() error { return c.T.UpdateUser(ctx, *u) }
		change = func(hash string) { u.PwHash = hash; u.Failed = 0; u.LockedUntil = 0 }
	}
	if !s.limit.allow(clientIP(c.R)) || !s.limit.allow("e:"+email) {
		c.Denied("rate_limited")
		c.Fail(http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	now := time.Now()
	if now.Unix() < *locked {
		c.Denied("lockout")
		c.Fail(http.StatusUnauthorized, "invalid current password")
		return
	}
	if len(in.CurrentPassword) > 256 || !authn.VerifyPassword(in.CurrentPassword, hash) {
		*failed++
		reason := "bad_credentials"
		if *failed >= maxFailures {
			*locked = now.Add(lockFor).Unix()
			*failed = 0
			reason = "lockout"
		}
		if err := save(); err != nil {
			reportWriteError(c, err)
			c.Internal(err)
			return
		}
		c.Denied(reason)
		c.Fail(http.StatusUnauthorized, "invalid current password")
		return
	}
	if err := authn.CheckPolicy(in.NewPassword); err != nil {
		c.Failed("validation_failed")
		c.Fail(http.StatusBadRequest, err.Error())
		return
	}
	if in.NewPassword == in.CurrentPassword {
		c.Failed("validation_failed")
		c.Fail(http.StatusBadRequest, "new password must differ from current password")
		return
	}
	newHash, err := authn.HashPassword(in.NewPassword)
	if err != nil {
		c.Failed("internal_error")
		c.Internal(err)
		return
	}
	// Revoke first: a partial failure must not clear a mandatory-change flag while
	// old sessions remain usable. Login and refresh issuance are serialized above.
	deleted, err := s.g.DeleteOtherSessions(ctx, c.P.UserID, tenantID, c.Session)
	if err != nil {
		c.Partial()
		c.Internal(err)
		return
	}
	change(newHash)
	if err := save(); err != nil {
		if deleted > 0 {
			c.Partial()
		} else {
			reportWriteError(c, err)
		}
		c.Internal(err)
		return
	}
	c.Succeeded()
	c.W.WriteHeader(http.StatusNoContent)
}
