package platform

import "github.com/dilipmighty245/graph-framework-for-microservices/nexus/nexus"

// Platform holds platform-level records. It never holds tenant learner data.
type Platform struct {
	nexus.Node

	Admins PlatformAdmin `nexus:"children"`
	// Sessions are refresh-session records for any principal (platform or tenant).
	Sessions Session `nexus:"children"`
}

var PlatformAdminSecretSpec = nexus.SecretSpec{}

// nexus-secret-spec:PlatformAdminSecretSpec
type PlatformAdmin struct {
	MustChangePassword bool `json:"mustChangePassword,omitempty" mapstructure:"mustChangePassword,omitempty"`
	nexus.Node

	Email       string `json:"email,omitempty" mapstructure:"email,omitempty"`
	DisplayName string `json:"displayName,omitempty" mapstructure:"displayName,omitempty"`
	Status      string `json:"status,omitempty" mapstructure:"status,omitempty"`
	PwHash      string `json:"pwHash,omitempty" mapstructure:"pwHash,omitempty"`
	Failed      int    `json:"failed,omitempty" mapstructure:"failed,omitempty"`
	LockedUntil int64  `json:"lockedUntil,omitempty" mapstructure:"lockedUntil,omitempty"`
}

type Session struct {
	nexus.Node

	SubjectID   string `json:"subjectID,omitempty" mapstructure:"subjectID,omitempty"`
	TenantID    string `json:"tenantID,omitempty" mapstructure:"tenantID,omitempty"` // empty => platform principal
	RefreshHash string `json:"refreshHash,omitempty" mapstructure:"refreshHash,omitempty"`
	ExpiresAt   int64  `json:"expiresAt,omitempty" mapstructure:"expiresAt,omitempty"`
	Revoked     bool   `json:"revoked,omitempty" mapstructure:"revoked,omitempty"`
}
