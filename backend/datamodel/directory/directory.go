package directory

import "github.com/dilipmighty245/graph-framework-for-microservices/nexus/nexus"

type Directory struct {
	nexus.Node

	Institutions Institution `nexus:"children"`
	// EmailIndex maps a hashed email to its tenant, so sign-in resolves the
	// tenant from the account. Node names cannot hold raw emails (label rules).
	EmailIndex EmailIndex `nexus:"children"`
}

type EmailIndex struct {
	nexus.Node

	TenantID string `json:"tenantID,omitempty" mapstructure:"tenantID,omitempty"`
	UserID   string `json:"userID,omitempty" mapstructure:"userID,omitempty"`
}

// Institution is a tenant. Everything beneath it is tenant data; all access goes
// through a repository that starts at this node.
type Institution struct {
	nexus.Node

	InstitutionID string `json:"institutionID,omitempty" mapstructure:"institutionID,omitempty"`
	Name          string `json:"name,omitempty" mapstructure:"name,omitempty"`
	Slug          string `json:"slug,omitempty" mapstructure:"slug,omitempty"`
	Country       string `json:"country,omitempty" mapstructure:"country,omitempty"`
	Status        string `json:"status,omitempty" mapstructure:"status,omitempty"`

	Users        User        `nexus:"children"`
	Roles        Role        `nexus:"children"`
	RoleBindings RoleBinding `nexus:"children"`
	Courses      Course      `nexus:"children"`
	Enrolments   Enrolment   `nexus:"children"`
}

var UserSecretSpec = nexus.SecretSpec{}

// nexus-secret-spec:UserSecretSpec
type User struct {
	nexus.Node

	UserID      string `json:"userID,omitempty" mapstructure:"userID,omitempty"`
	Email       string `json:"email,omitempty" mapstructure:"email,omitempty"`
	DisplayName string `json:"displayName,omitempty" mapstructure:"displayName,omitempty"`
	Status      string `json:"status,omitempty" mapstructure:"status,omitempty"`
	PwHash      string `json:"pwHash,omitempty" mapstructure:"pwHash,omitempty"`
	Failed      int    `json:"failed,omitempty" mapstructure:"failed,omitempty"`
	LockedUntil int64  `json:"lockedUntil,omitempty" mapstructure:"lockedUntil,omitempty"`
}

type Role struct {
	nexus.Node

	RoleName    string   `json:"roleName,omitempty" mapstructure:"roleName,omitempty"`
	Permissions []string `json:"permissions,omitempty" mapstructure:"permissions,omitempty"`
	System      bool     `json:"system,omitempty" mapstructure:"system,omitempty"`
}

type RoleBinding struct {
	nexus.Node

	BindingID string `json:"bindingID,omitempty" mapstructure:"bindingID,omitempty"`
	UserID    string `json:"userID,omitempty" mapstructure:"userID,omitempty"`
	RoleName  string `json:"roleName,omitempty" mapstructure:"roleName,omitempty"`
	ScopeKind string `json:"scopeKind,omitempty" mapstructure:"scopeKind,omitempty"` // tenant|course|cohort|department|campus
	ScopeID   string `json:"scopeID,omitempty" mapstructure:"scopeID,omitempty"`
}

type Course struct {
	nexus.Node

	CourseID         string `json:"courseID,omitempty" mapstructure:"courseID,omitempty"`
	Title            string `json:"title,omitempty" mapstructure:"title,omitempty"`
	Category         string `json:"category,omitempty" mapstructure:"category,omitempty"`
	Summary          string `json:"summary,omitempty" mapstructure:"summary,omitempty"`
	LatestVersion    int    `json:"latestVersion,omitempty" mapstructure:"latestVersion,omitempty"`
	PublishedVersion int    `json:"publishedVersion,omitempty" mapstructure:"publishedVersion,omitempty"`
	CreatedBy        string `json:"createdBy,omitempty" mapstructure:"createdBy,omitempty"`
	CreatedAt        int64  `json:"createdAt,omitempty" mapstructure:"createdAt,omitempty"`

	Versions CourseVersion `nexus:"children"`
}

// CourseVersion: once State is "published" it is immutable.
type CourseVersion struct {
	// ContentHash is set together with publication and never recomputed for published versions.
	ContentHash string `json:"contentHash,omitempty" mapstructure:"contentHash,omitempty"`
	nexus.Node

	Number      int      `json:"number,omitempty" mapstructure:"number,omitempty"`
	State       string   `json:"state,omitempty" mapstructure:"state,omitempty"` // draft|published|retired
	Outcomes    []string `json:"outcomes,omitempty" mapstructure:"outcomes,omitempty"`
	PublishedAt int64    `json:"publishedAt,omitempty" mapstructure:"publishedAt,omitempty"`

	Modules Module `nexus:"children"`
}

type Module struct {
	nexus.Node

	ModuleID string `json:"moduleID,omitempty" mapstructure:"moduleID,omitempty"`
	Order    int    `json:"order,omitempty" mapstructure:"order,omitempty"`
	Title    string `json:"title,omitempty" mapstructure:"title,omitempty"`

	Lessons Lesson `nexus:"children"`
}

type Lesson struct {
	nexus.Node

	LessonID string `json:"lessonID,omitempty" mapstructure:"lessonID,omitempty"`
	Order    int    `json:"order,omitempty" mapstructure:"order,omitempty"`
	Title    string `json:"title,omitempty" mapstructure:"title,omitempty"`
	Kind     string `json:"kind,omitempty" mapstructure:"kind,omitempty"` // text|link
	Body     string `json:"body,omitempty" mapstructure:"body,omitempty"`
	Minutes  int    `json:"minutes,omitempty" mapstructure:"minutes,omitempty"`
}

type Enrolment struct {
	nexus.Node

	EnrolmentID  string `json:"enrolmentID,omitempty" mapstructure:"enrolmentID,omitempty"`
	UserID       string `json:"userID,omitempty" mapstructure:"userID,omitempty"`
	CourseID     string `json:"courseID,omitempty" mapstructure:"courseID,omitempty"`
	Version      int    `json:"version,omitempty" mapstructure:"version,omitempty"` // pinned
	Status       string `json:"status,omitempty" mapstructure:"status,omitempty"`
	EnrolledAt   int64  `json:"enrolledAt,omitempty" mapstructure:"enrolledAt,omitempty"`
	LastActivity int64  `json:"lastActivity,omitempty" mapstructure:"lastActivity,omitempty"`

	Completions LessonCompletion `nexus:"children"`
}

type LessonCompletion struct {
	nexus.Node

	LessonID    string `json:"lessonID,omitempty" mapstructure:"lessonID,omitempty"`
	CompletedAt int64  `json:"completedAt,omitempty" mapstructure:"completedAt,omitempty"`
}
