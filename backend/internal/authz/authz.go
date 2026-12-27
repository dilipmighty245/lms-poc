// Package authz is the single place authorisation decisions are made.
// Every handler calls Allow; no handler inspects a role name.
package authz

import "sort"

// Permissions are fixed in code and versioned with the API. Tenants cannot invent them.
const (
	CourseRead        = "course:read"
	CourseCreate      = "course:create"
	CourseEdit        = "course:edit"
	CoursePublish     = "course:publish"
	EnrolmentCreate   = "enrolment:create"
	EnrolmentRead     = "enrolment:read"
	LessonRead        = "lesson:read"
	ProgressWrite     = "progress:write"
	UserManage        = "user:manage"
	RoleAssign        = "role:assign"
	TenantDelete      = "tenant:delete"
	TenantProvision   = "tenant:provision"
	AuditRead         = "audit:read"
	PlatformAuditRead = "platform:audit:read"
)

// SelfSuffix marks a permission that only applies to resources the principal owns.
const SelfSuffix = ":self"

// Scope kinds a binding can carry.
const (
	ScopeTenant = "tenant"
	ScopeCourse = "course"
)

var allPermissions = map[string]bool{
	CourseRead: true, CourseCreate: true, CourseEdit: true, CoursePublish: true,
	EnrolmentCreate: true, EnrolmentRead: true, LessonRead: true, ProgressWrite: true,
	UserManage: true, RoleAssign: true, TenantProvision: true, TenantDelete: true,
	AuditRead: true, PlatformAuditRead: true,
}

// ValidPermission reports whether p (optionally with the :self suffix) is defined.
func ValidPermission(p string) bool {
	if len(p) > len(SelfSuffix) && p[len(p)-len(SelfSuffix):] == SelfSuffix {
		p = p[:len(p)-len(SelfSuffix)]
	}
	return allPermissions[p]
}

// SystemRoles are created for every tenant at provisioning.
var SystemRoles = map[string][]string{
	"student": {CourseRead, EnrolmentCreate + SelfSuffix, EnrolmentRead + SelfSuffix, LessonRead + SelfSuffix, ProgressWrite + SelfSuffix},
	// Teacher: course-scoped bindings. Cohorts are out of scope for plan 01 (decision D3).
	"teacher":        {CourseRead, LessonRead, EnrolmentRead},
	"content_author": {CourseRead, CourseCreate, CourseEdit, CoursePublish, LessonRead},
	// The :self learner permissions let an admin assign the student role without
	// escalating: they only ever apply to the admin's own enrolments.
	"institution_admin": {CourseRead, CourseCreate, CourseEdit, CoursePublish, LessonRead, EnrolmentRead, UserManage, RoleAssign,
		EnrolmentCreate + SelfSuffix, ProgressWrite + SelfSuffix, AuditRead},
	// Defined now, no permissions granted yet (plan 01 §2.1).
	"examiner":      {},
	"lab_admin":     {},
	"parent_mentor": {},
}

// PlatformPermissions are held only by platform principals, never via tenant roles.
// Deleting an institution destroys all of its data, so it is a separate permission
// that no tenant role can carry.
var PlatformPermissions = []string{TenantProvision, TenantDelete, PlatformAuditRead}

type Grant struct {
	Perm      string
	ScopeKind string
	ScopeID   string
}

// Principal is resolved per request from the graph; the token never carries roles.
type Principal struct {
	UserID   string
	TenantID string // empty for platform principals
	Platform bool
	Grants   []Grant
}

// Resource describes what is being accessed. Scopes maps scope kind -> id for
// the resource and its ancestors, e.g. {"course": "c_1"}.
type Resource struct {
	OwnerID string
	Scopes  map[string]string
}

// Allow is deny-by-default: it returns true only if some grant matches the
// permission, the ownership rule (for :self) and the scope.
func Allow(p Principal, perm string, res Resource) bool {
	if p.UserID == "" {
		return false
	}
	for _, g := range p.Grants {
		switch g.Perm {
		case perm:
		case perm + SelfSuffix:
			if res.OwnerID == "" || res.OwnerID != p.UserID {
				continue
			}
		default:
			continue
		}
		if scopeMatches(g, res) {
			return true
		}
	}
	return false
}

func scopeMatches(g Grant, res Resource) bool {
	if g.ScopeKind == ScopeTenant {
		return true
	}
	id, ok := res.Scopes[g.ScopeKind]
	return ok && id != "" && id == g.ScopeID
}

// Holds reports whether the principal holds every permission in perms at a scope
// that covers (scopeKind, scopeID). Used for the no-escalation invariant: a user
// cannot assign a role carrying permissions they do not hold themselves.
func Holds(p Principal, perms []string, scopeKind, scopeID string) bool {
	for _, want := range perms {
		ok := false
		for _, g := range p.Grants {
			// Holding "x" covers "x:self"; holding "x:self" covers only itself.
			if g.Perm != want && g.Perm+SelfSuffix != want {
				continue
			}
			if g.ScopeKind == ScopeTenant || (g.ScopeKind == scopeKind && g.ScopeID == scopeID) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// Effective returns the sorted, de-duplicated permission names (all scopes) for /me.
func Effective(p Principal) []string {
	set := map[string]bool{}
	for _, g := range p.Grants {
		set[g.Perm] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
