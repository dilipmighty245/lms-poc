# Carbon LMS — Plan 08: Institution and Teaching Management

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The seven screens of `08_institution.html`: Institution dashboard, Institution & branding, Campuses & departments, Users & roles, Teaching dashboard, Cohorts, Learner roster.\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (M0 to M2). Phase-1 introduces the Institution, User, Role and RoleBinding nodes, the authoriser and the minimal tenant and user creation APIs. **This plan owns everything an institution administrator or teacher does with them**, and reconciles with phase-1 rather than duplicating it.

## 1. Ground rules

Same as phase-1. The administrative surfaces here are the ones that can quietly break RBAC (role assignment) and privacy (rosters, exports, bulk import), so the invariants from phase-1 section 2.2 are tested again at this layer.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Institution dashboard | Learners, faculty, courses, devices KPIs, activity chart, admin shortcuts | Aggregates over real records |
| Institution & branding | Name, tenant slug, contact email, type (university, school, training academy, corporate academy), brand colour, logo upload, brand preview, *Saurient platform branding retained* | White-label with a fixed platform mark |
| Campuses & departments | Campus, department, labs count, status, Add department | A hierarchy: institution, campus, department, labs |
| Users & roles | Name, role, status, Add user (name and role only) | Role assignment is by name. No email, no invitation, no scope |
| Teaching dashboard | Courses, learners, submissions awaiting evaluation, support flags, assessment queue, cohort performance, links to authoring tools | A teacher's work queue |
| Cohorts | Cohort, programme, learner count, status (Active or Pending), Create cohort, link to roster | A cohort is a course delivery group with a schedule |
| Learner roster | Learner, ID, attendance, progress, status (including *Needs review*), Export CSV | A cohort's learners with progress and attendance |

Role map: Institution Admin has `admin`, `institution`, `campuses`, `users`, `cohorts`, `author`, `catalogue`, `credentialrules`, `credentials`, `analytics`, `audit`, `settings`. Teacher has `teacher`, `cohorts`, `roster`. Gaps the prototype cannot answer: how a user is invited and verified, how roles carry a scope (a campus, a department, a cohort), how learners enter the system (self-registration, invitation, bulk import, a school management system), how a learner leaves or transfers, who sees a roster (a teacher of that cohort only, presumably), **where attendance data comes from** (no attendance model exists elsewhere in the product), and retention of learner records. The Institution Admin has no roster access in the map, although an admin plainly needs to manage cohort membership.

## 3. RBAC

This module defines the permissions that manage identity and scope.

| Permission | Meaning |
| --- | --- |
| `institution:read`, `institution:edit` | Institution profile and branding |
| `structure:read`, `structure:manage` | Campuses and departments |
| `user:read`, `user:invite`, `user:edit`, `user:suspend`, `user:remove` | User lifecycle |
| `role:read`, `role:assign`, `role:revoke` | Role bindings |
| `cohort:read`, `cohort:manage`, `cohort:enrol` | Cohorts and membership |
| `roster:read` | See learners in a cohort with progress |
| `roster:export` | Export learner data |
| `import:run` | Bulk user import |

| Role | Permissions | Scope |
| --- | --- | --- |
| Institution Admin | all user, role, structure, cohort, institution permissions, roster:read, import:run | Tenant |
| Teacher | cohort:read, roster:read | Cohorts they are bound to |
| Lab Admin | structure:read | Campus or lab scope |
| Everyone | user:read on self, profile edit | Self |

Invariants (extending phase-1):

- **No privilege escalation:** an actor cannot grant a role containing any permission they do not hold, or at a wider scope than theirs.
- **Last administrator:** the last Institution Admin of a tenant cannot be removed, suspended or downgraded.
- **Scope is part of the binding.** Teacher access to a roster is a binding to a cohort or department, never a global role name.
- **Platform Admin does not manage tenant users.** Tenant administrators own their directory. Platform support access is a separate, audited grant (plan 09).
- `roster:export` is separate from `roster:read` and carries rate limits and audit.
- Role changes take effect on the next request, because permissions are resolved per request (phase-1).

## 4. Data model

Extends the phase-1 Institution tree.

```
Institution
├─ Profile                  (name, slug, type, country, contact, brand: colour, logo ref, state)
├─ Campuses → Departments   (name, head user ref, labs refs → plan 05, state)
├─ Users                    (phase-1 node, extended: state invited|active|suspended|removed,
│                             externalID for imports, createdVia invite|import|admin)
├─ Invitations              (email hash or address ref, role bindings to apply, expiry, state)
├─ RoleBindings             (phase-1, scope kinds: tenant | campus | department | cohort | course)
└─ Cohorts                  (name, course version ref, schedule, state pending|active|closed)
   └─ Memberships           (user, role in cohort learner|teacher, from, to)
```

Rules:

- **Slug** is unique platform-wide, immutable after creation (it appears in URLs and in tenant routing), and validated against a reserved list.
- **Branding is data, not code.** Colour is validated for contrast on the platform palette. Logo is stored in object storage after type and size checks. SVG is rejected or sanitised. The Saurient mark is added by the platform and cannot be removed by tenant settings.
- **Users are never hard-deleted while referenced** by evaluations, credentials or audit. Removal means deactivation and, on a verified erasure request, anonymisation of personal fields while keeping the reference (retention design in plan 10).
- **Invitations** are single-use, expiring, and bound to the intended role bindings. The token is stored hashed.
- **Membership has dates.** Transfers end one membership and start another, so progress history stays attributable.
- **Attendance** is not modelled in this plan. It needs a source of truth (D4). Until then the column is not shown.
- **Aggregates for dashboards** are computed from records on demand or from periodic rollups, and carry a freshness time. They are never stored as hand-edited figures.

## 5. Backend

Modules `directory` and `cohorts` inside the single deployable.

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `GET/PATCH /institution` | `institution:read`, `institution:edit` | Slug is read-only |
| `PUT /institution/branding` | `institution:edit` | Validates colour and logo |
| `POST /campuses`, `/departments`, `PATCH` | `structure:manage` | Deactivate rather than delete when referenced |
| `POST /users/invitations` | `user:invite` | Email delivery through plan 11's notification service |
| `POST /invitations/{token}/accept` | unauthenticated, token | Sets credentials, rate limited |
| `PATCH /users/{id}` | `user:edit` | Name, state. No role changes here |
| `POST /users/{id}/suspend`, `/reactivate` | `user:suspend` | Ends sessions immediately |
| `POST /role-bindings`, `DELETE /role-bindings/{id}` | `role:assign`, `role:revoke` | Escalation and last-admin checks |
| `POST /imports` | `import:run` | See below |
| `POST /cohorts`, `PATCH`, `POST .../close` | `cohort:manage` | Course version pinned |
| `PUT /cohorts/{id}/memberships` | `cohort:enrol` | Also creates enrolments (phase-1) |
| `GET /cohorts/{id}/roster` | `roster:read` | Paginated, scoped |
| `GET .../roster/export` | `roster:export` | Audited, rate limited |
| `GET /dashboard/institution`, `/dashboard/teaching` | by role | Derived aggregates only |

**Bulk import** is a security-sensitive surface. It accepts CSV with a size limit, validates every row before applying any (all or nothing, with a row-level error report), never executes or interprets cells (guarding against formula injection in later exports), applies only roles the importer may grant, creates invitations rather than passwords, and is idempotent by `externalID`.

**Export hygiene:** exported CSV cells starting with `=`, `+`, `-` or `@` are prefixed to prevent spreadsheet formula injection.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Institution dashboard | Counts and activity from real records with a freshness label | The "Demo tenant" subtitle and fixed KPIs. Devices KPI hidden until plan 05 exists |
| Institution & branding | Real profile, validated colour, logo upload with preview, fixed platform mark | Fixed name, slug and `example.invalid` email. Slug is displayed read-only |
| Campuses & departments | Real hierarchy with labs from plan 05 when present, add, deactivate | The fixed Accra rows and lab counts |
| Users & roles | Real directory, invitation flow, role and scope assignment with the escalation guard explained in errors, suspend and reactivate | Add-by-name-and-role dialog, fixed rows |
| Teaching dashboard | Real queues from plans 03 and 06 for the teacher's cohorts, cohort aggregates | Fixed 100 learners and 12 submissions. Cards whose modules do not exist are hidden |
| Cohorts | Real cohorts, pinned course version, schedule, membership | Fixed CL-01 to CL-03 rows |
| Learner roster | Real learners with progress from plan 01, state, export if permitted | Attendance column until D4 is settled. Fixed ST-001 style IDs |

## 7. Dependencies and out of scope

- Needs phase-1 M1 and M2, the notification service in plan 11 for invitations, and plan 01 data for progress.
- Out of scope: single sign-on and directory sync (follows phase-1 decision D2), fee and billing management, timetabling, attendance capture, parent portals, learner transfer between tenants, and multi-campus reporting beyond counts.

## 8. Testing and gates

- **Escalation matrix:** every role assigner × role × scope, with each over-grant denied.
- **Last-admin test:** removal, suspension and role downgrade of the last admin all fail, including under concurrent requests.
- **Scope test:** a teacher bound to cohort A cannot read the roster, export or membership of cohort B or another tenant.
- **Import tests:** malformed rows, duplicate external IDs, oversized file, formula-like cells, a role the importer cannot grant, partial failure leaving nothing applied.
- **Invitation tests:** reuse, expiry, wrong tenant and brute force are all rejected.
- **Suspension test:** a suspended user's existing session fails on the next request.
- **Branding tests:** SVG with script, huge image, low-contrast colour, attempt to remove the platform mark.
- Playwright journey: admin invites a teacher and a learner, creates a cohort, enrols both, teacher sees the roster, learner does not.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| N1 | Institution profile, branding, campuses, departments | Branding tests pass |
| N2 | Users, invitations, role bindings with escalation and last-admin guards | Escalation and last-admin tests pass |
| N3 | Cohorts, memberships, rosters, exports | Scope and export tests pass |
| N4 | Bulk import | Import tests pass |
| N5 | Dashboards and frontend for the seven screens | Playwright journey passes |

## 10. Decisions needed

1. **Learner onboarding.** Invitation and bulk import only (recommended), or also self-registration with admin approval?
2. **Roster access for admins.** Give Institution Admin `roster:read` tenant-wide (recommended, with audit), or only through cohort bindings?
3. **Attendance.** Is it in the product? If so, who records it and where does it live? Recommendation: leave it out of this release.
4. **Retention and erasure.** Per-institution retention periods, and the anonymisation rule for removed users (needs legal review, see plan 10).
5. **Slug and custom domain.** Immutable slug under a platform domain (assumed), or custom domains per institution?
6. **External identity.** Defer SSO and directory sync (assumed) or include it for universities from the start?

## 11. Risks

- **Privilege escalation** through role assignment is the main way RBAC fails in practice. The escalation matrix is a gate.
- **Mass personal-data exposure** through exports and imports, particularly for minors. Rate limits, audit and the separate export permission are the controls.
- **Orphaned records:** removing a user who owns evaluations or credentials. Deactivation and anonymisation keep references valid.
- **Tenant slug squatting or confusion** with reserved names. Validate and reserve.
- **Scope creep** into a student information system. This plan stops at identity, structure, cohorts and rosters.
