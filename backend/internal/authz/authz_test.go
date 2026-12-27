package authz

import "testing"

func grantsFor(role, scopeKind, scopeID string) []Grant {
	var g []Grant
	for _, p := range SystemRoles[role] {
		g = append(g, Grant{Perm: p, ScopeKind: scopeKind, ScopeID: scopeID})
	}
	return g
}

// The executable form of the RBAC spec: role x action x resource relation.
func TestMatrix(t *testing.T) {
	const me, other = "u_me", "u_other"
	own := Resource{OwnerID: me, Scopes: map[string]string{"course": "c1"}}
	others := Resource{OwnerID: other, Scopes: map[string]string{"course": "c1"}}
	otherCourse := Resource{OwnerID: other, Scopes: map[string]string{"course": "c2"}}

	cases := []struct {
		name   string
		grants []Grant
		perm   string
		res    Resource
		want   bool
	}{
		{"student reads own enrolment", grantsFor("student", "tenant", ""), EnrolmentRead, own, true},
		{"student cannot read another's enrolment", grantsFor("student", "tenant", ""), EnrolmentRead, others, false},
		{"student cannot write another's progress", grantsFor("student", "tenant", ""), ProgressWrite, others, false},
		{"student writes own progress", grantsFor("student", "tenant", ""), ProgressWrite, own, true},
		{"student cannot create courses", grantsFor("student", "tenant", ""), CourseCreate, Resource{}, false},
		{"student cannot manage users", grantsFor("student", "tenant", ""), UserManage, Resource{}, false},
		{"student self perm with no owner denied", grantsFor("student", "tenant", ""), EnrolmentRead, Resource{}, false},
		{"teacher scoped to c1 reads c1 enrolments", grantsFor("teacher", "course", "c1"), EnrolmentRead, others, true},
		{"teacher scoped to c1 denied on c2", grantsFor("teacher", "course", "c1"), EnrolmentRead, otherCourse, false},
		{"teacher cannot write progress", grantsFor("teacher", "course", "c1"), ProgressWrite, others, false},
		{"author publishes", grantsFor("content_author", "tenant", ""), CoursePublish, Resource{}, true},
		{"author cannot manage users", grantsFor("content_author", "tenant", ""), UserManage, Resource{}, false},
		{"admin manages users", grantsFor("institution_admin", "tenant", ""), UserManage, Resource{}, true},
		{"admin reads own tenant audit", grantsFor("institution_admin", "tenant", ""), AuditRead, Resource{}, true},
		{"student cannot read audit", grantsFor("student", "tenant", ""), AuditRead, Resource{}, false},
		{"platform permission is not a tenant permission", grantsFor("institution_admin", "tenant", ""), PlatformAuditRead, Resource{}, false},
		{"admin cannot write another's progress", grantsFor("institution_admin", "tenant", ""), ProgressWrite, others, false},
		{"admin cannot provision tenants", grantsFor("institution_admin", "tenant", ""), TenantProvision, Resource{}, false},
		{"examiner has nothing yet", grantsFor("examiner", "tenant", ""), CourseRead, Resource{}, false},
		{"no grants denies", nil, CourseRead, Resource{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := Principal{UserID: me, TenantID: "t1", Grants: tc.grants}
			if got := Allow(p, tc.perm, tc.res); got != tc.want {
				t.Fatalf("Allow(%s) = %v, want %v", tc.perm, got, tc.want)
			}
		})
	}
	if Allow(Principal{Grants: grantsFor("institution_admin", "tenant", "")}, UserManage, Resource{}) {
		t.Fatal("principal without a user id must be denied")
	}
}

func TestPlatformHoldsNoTenantPerms(t *testing.T) {
	p := Principal{UserID: "p", Platform: true}
	for _, perm := range PlatformPermissions {
		p.Grants = append(p.Grants, Grant{Perm: perm, ScopeKind: ScopeTenant})
	}
	for _, perm := range []string{CourseRead, EnrolmentRead, LessonRead, UserManage, AuditRead} {
		if Allow(p, perm, Resource{OwnerID: "p"}) {
			t.Fatalf("platform principal must not hold %s", perm)
		}
	}
}

func TestAuditPermissionsAreValidAndPlatformScoped(t *testing.T) {
	if !ValidPermission(AuditRead) || !ValidPermission(PlatformAuditRead) {
		t.Fatal("audit permissions must be valid")
	}
	p := Principal{UserID: "p", Platform: true, Grants: []Grant{{Perm: PlatformAuditRead, ScopeKind: ScopeTenant}}}
	if !Allow(p, PlatformAuditRead, Resource{}) || Allow(p, AuditRead, Resource{}) {
		t.Fatal("platform audit permission must be distinct from tenant audit permission")
	}
}

func TestNoEscalation(t *testing.T) {
	admin := Principal{UserID: "a", Grants: grantsFor("institution_admin", "tenant", "")}
	for name, perms := range SystemRoles {
		if !Holds(admin, perms, ScopeTenant, "") {
			t.Errorf("institution admin must be able to assign system role %s", name)
		}
	}
	author := Principal{UserID: "b", Grants: grantsFor("content_author", "tenant", "")}
	if Holds(author, SystemRoles["institution_admin"], ScopeTenant, "") {
		t.Error("author must not be able to assign institution_admin")
	}
	scoped := Principal{UserID: "c", Grants: []Grant{{Perm: CourseRead, ScopeKind: ScopeCourse, ScopeID: "c1"}}}
	if Holds(scoped, []string{CourseRead}, ScopeTenant, "") || Holds(scoped, []string{CourseRead}, ScopeCourse, "c2") {
		t.Error("a course-scoped grant must not cover tenant scope or another course")
	}
}

func TestSystemRolePermissionsAreValid(t *testing.T) {
	for name, perms := range SystemRoles {
		for _, p := range perms {
			if !ValidPermission(p) {
				t.Errorf("role %s has undefined permission %q", name, p)
			}
		}
	}
}

func TestOnlyPlatformCanDeleteTenants(t *testing.T) {
	for name, perms := range SystemRoles {
		for _, p := range perms {
			if p == TenantDelete || p == TenantProvision {
				t.Errorf("tenant role %s must not carry %s", name, p)
			}
		}
	}
	platform := Principal{UserID: "p", Platform: true, Grants: []Grant{{Perm: TenantDelete, ScopeKind: ScopeTenant}}}
	if !Allow(platform, TenantDelete, Resource{}) {
		t.Error("platform admin must be able to delete tenants")
	}
}
