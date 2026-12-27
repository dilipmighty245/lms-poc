# Carbon LMS — Plan 01: Sign-in and Learning Module

**Date:** 25 December 2026\
**Status:** Implemented on the recommended defaults for D2 to D7 (see section 10). Audit ledger and OpenAPI follow-up designed in `features/plan1-audit-openapi` (D1 decided, section 10).\
**Scope:** Sign-in plus the five screens of `01_learning.html` (Overview, Course catalogue, My learning, Course overview, Lesson player), with a real backend, real RBAC and the Nexus graph as the system of record.\
**Builds on:** [architecture.md](architecture.md). Where this plan narrows or changes that document, it says so.

## 1. Ground rules

1. **Production code only.** No mock data, no fixtures in application code, no demo role switcher, no `localStorage` state. Every number on screen comes from a stored record or is not shown.
2. **No data means an empty state.** A new tenant has no courses until someone creates one through a real API. Tests create their data through those same APIs.
3. **Nexus graph is the system of record** for everything in this scope. Anything that does not fit the graph (see 4.3) is called out, not silently moved.
4. **Authorisation is server-side and deny-by-default.** The prototype's role-to-screen map is navigation only. It is not an authorisation model and is not ported.
5. **Tenant comes from the verified identity**, never from a header, query parameter or UI selector.

## 2. RBAC — what the prototype says and what we build

### 2.1 What the prototype actually defines

The prototype has eight roles and one `roles` map from role to visible screens. That is the whole model. There are no permissions, no scopes and no data rules. Relevant facts for this scope:

| Role | Prototype screens in this scope | Notes |
| --- | --- | --- |
| Student | dashboard, catalogue, learning, course, lesson (plus quiz, labs, wallet and others, out of scope) | The only role that "learns". |
| Teacher | none of the five; has teacher, cohorts, roster, grading | Cannot browse the catalogue in the prototype. Probably an omission: a teacher needs to see courses they teach. Decision D3. |
| Institution Admin | catalogue | Manages users, roles, branding. |
| Content Author | none; has author, builder, publish | Needed because courses must come from somewhere. |
| Platform Admin | none; has tenants, provisioning, graph | Must not see learner data by default. |
| Examiner, Lab Admin, Parent / Mentor | none | Defined in the model now, no permissions granted yet beyond profile. |

Two gaps the prototype cannot answer, which production must: **who may see whose data** (a student sees only their own enrolments; a teacher sees learners in cohorts they teach) and **who may change what** (publishing, role assignment, tenant provisioning).

### 2.2 Model

Authorisation is `Allow(principal, action, resource)`, evaluated in one package (`internal/authz`) and called by every handler. No handler checks a role name.

- **Permission:** a fixed, code-defined string `resource:action`, for example `course:read`, `course:create`, `course:publish`, `enrolment:create`, `enrolment:read`, `progress:write`, `user:manage`, `role:assign`, `tenant:provision`. The set lives in code and is versioned with the API. Tenants cannot invent permissions.
- **Role:** a named set of permissions, stored as a graph node under the tenant. The eight system roles are created when a tenant is provisioned (real data, written by the provisioning flow, not a seed script). Custom roles are a later phase.
- **Role binding:** a graph node linking a user to a role **with a scope**. Scope kinds: `tenant`, `campus`, `department`, `cohort`, `course`. A Teacher binding is scoped to cohorts; an Institution Admin binding is tenant-wide.
- **Resource rules (the ABAC part):** some permissions apply to `self` only. `enrolment:read` for a Student means their own enrolments. The authoriser receives the resource's owner and ancestors (tenant, course, cohort) and checks them against the binding's scope. A permission without a matching scope is a deny.
- **Platform principals are separate.** Platform Admin has no tenant and holds only `tenant:*` and platform operations. A platform role name never grants access to tenant learner data. Support access, if ever needed, is an explicit, time-boxed, audited grant.
- **Effective permissions are resolved per request from the graph**, not baked into the token. The token carries subject, tenant and session ID only, so a role change or user suspension takes effect immediately. Resolution is cached briefly and invalidated on role-binding changes.
- **Frontend gets `GET /me`**: identity, tenant, effective permissions. It uses them to hide navigation and controls. The server still enforces everything. Hiding a button is never the control.

Invariants to encode now because they are hard to retrofit: a user cannot assign a role carrying more permissions than they hold; an actor cannot remove the last Institution Admin of a tenant; separation of duties (the grader of an evaluation cannot be its examiner) is expressed as a check hook in the authoriser even though grading is out of scope.

### 2.3 Enforcement and proof

- Every route registers with a required permission. **A CI test fails if any route lacks one.**
- A table-driven matrix test: role × action × resource-relation (own, same cohort, other cohort, other tenant) with the expected allow or deny. This is the executable form of the RBAC spec.
- Cross-tenant tests for read, list, write and watch are the exit gate for the foundation, as architecture.md already requires.

## 3. Graph data model (Nexus)

New `lms-poc/datamodel` using the same DSL and compiler flow as carbon-poc (`nexus-sdk` from `graph-framework-for-microservices`, generated CRDs and clientset). Sketch:

```
Root
├─ Platform            (platform admins, platform settings, signing key references)
└─ Directory
   └─ Institution      (id, name, slug, country, status, branding)
      ├─ Users                 (id, email, display name, status, credential ref)
      ├─ Roles                 (name, permissions[], system flag)
      ├─ RoleBindings          (user, role, scopeKind, scopeID)
      ├─ Courses               (id, title, category, status)
      │  └─ CourseVersions     (number, state draft|published|retired, outcomes)
      │     └─ Modules         (order, title)
      │        └─ Lessons      (order, title, kind, body, minutes)
      └─ Enrolments            (user, course, pinned version, status, enrolledAt)
         └─ LessonCompletions  (lesson, completedAt)
```

Decisions inside the model:

- **Published course versions are immutable.** Editing creates a successor draft. An enrolment pins the version it started on, so progress never changes meaning underneath a learner.
- **Progress is derived**, not stored: completed lessons over total lessons of the pinned version, computed on read. Nothing hand-edited.
- **Credentials and password material** use Nexus secret specs, as carbon-poc does for `User`, and never appear in API responses or logs.
- **Tenant isolation is not provided by the graph.** carbon-poc's design notes record that its CRDs are cluster-scoped and a `tenant_id` field is not an authorisation boundary. So all graph access goes through a **tenant-scoped repository** that starts from the Institution node and walks down. No code fetches a node by ID alone. A node reached through a different tenant's path is a not-found.
- **Size discipline:** per-learner completion nodes are bounded (tens to low hundreds per enrolment), which is acceptable in etcd. Anything unbounded or high-volume (audit, attempts, telemetry) stays out of the graph. See D1.

## 4. Backend

Go, as in carbon-poc (same module style, Go toolchain, `cmd/api` entry point). One deployable, internal packages: `authn`, `authz`, `tenancy`, `catalogue`, `enrolment`, `progress`, `audit`, plus a thin `httpapi`.

### 4.1 Authentication

carbon-poc's auth is **not** reused as is. It has a hard-coded fallback JWT secret, a single SHA-256 pass for passwords, a 24-hour token with the role inside, and role checks by substring match. Production requirements:

- Password hashing with argon2id (or bcrypt at a defensible cost), per-user salt, constant-time compare, lockout and rate limiting on sign-in.
- Access tokens signed with an asymmetric key (EdDSA or RS256), 15 minutes or less, with a rotating refresh token held in an `HttpOnly`, `Secure`, `SameSite` cookie. The service refuses to start if no signing key is configured. There is no default secret.
- Claims: `sub`, `tenant`, `sid`, `exp`. Nothing about roles.
- Sign-in is behind an interface so OIDC (the architecture's target, with MFA for privileged roles) can replace it without touching handlers. See D2.
- MFA (TOTP) required for Institution Admin and Platform Admin.

### 4.2 API (REST, OpenAPI first)

The OpenAPI document (`backend/api/openapi.yaml`) is written and reviewed before handlers. Every operation carries `x-permission` and, if it mutates or is a privileged read, `x-audit`. A Go test compares the route registry with the spec in both directions. The frontend types are generated from it with `@hey-api/openapi-ts` pinned to 0.99.0 (`openapi-typescript` is in maintenance) into `ui/src/generated/`, committed, with a CI regeneration check. Response conformance tests cover the main flows, because a route-metadata match does not prove the payloads agree.

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `POST /auth/login`, `/auth/refresh`, `/auth/logout` | none / session | Rate limited. Generic error messages. |
| `GET /me` | authenticated | Identity, tenant, effective permissions. |
| `GET /courses`, `GET /courses/{id}` | `course:read` | Published versions only for learners. |
| `POST /courses/{id}/enrolments` | `enrolment:create` | Self-enrol, idempotent per user and course. |
| `GET /me/enrolments` | `enrolment:read` (self) | Includes derived progress. |
| `GET /enrolments/{id}/outline` | `enrolment:read` | Pinned version modules and lessons with completion state. |
| `GET /lessons/{id}` | `lesson:read` | Only for an enrolled learner or a course-scoped staff role. |
| `PUT /lessons/{id}/completion` | `progress:write` (self) | Idempotent. |
| `GET /me/dashboard` | authenticated | Aggregates of real records only. |
| Course create, edit draft, publish | `course:create`, `course:publish` | See 4.4. |
| Tenant provision, user create, role assign | `tenant:provision`, `user:manage`, `role:assign` | Foundation APIs the above depend on. |
| `GET /audit/events` | `audit:read` (tenant chain), `platform:audit:read` (platform chain) | Cursor pagination `{events, nextCursor}`. The read is itself audited. See 4.3. |

Every mutating call, and every privileged read of another person's data (user list, another learner's outline and lesson completion, the audit read itself), writes an audit event. Login, refresh, logout, bootstrap and startup seeding are covered too, with an anonymous or system actor where no principal is verified yet.

### 4.3 What does not go in the graph: the audit ledger (decided, D1)

Audit events are an append-only, unbounded log, so they live in **PostgreSQL**, not etcd. Decided 27 December 2026.

- **Intent before change.** A Nexus write and a PostgreSQL write cannot share a transaction. For each audited operation the API first commits an `intent` event, then performs the Nexus writes, then commits an `outcome` event linked by `operation_id` (`success`, `denied`, `error`, `partial`, `unknown`, `no_op`). If the intent cannot be committed the request is refused with 503 and nothing changes, including sign-in. A crash after the intent leaves an intent with no outcome, which is flagged as unresolved and alerted on. It is never silently complete. Plan 10's wording "same transaction as the state change" is amended to this guarantee.
- **Hash chain.** One chain per tenant and one platform chain. Appends take a per-chain advisory lock, read the head, insert `seq = head + 1` and commit, then release before any Nexus work. `UNIQUE(chain_id, seq)`.
- **Append-only by privilege.** The runtime role has INSERT and SELECT only. A separate migration owner role runs a one-shot migrate command.
- **Identifiers, not personal data.** The event schema is an allow-list (plan 10). No emails, names, slugs, free text, tokens or raw IPs.
- **Not in this slice:** externally signed checkpoints, partitioning and retention expiry. Until they exist the documented claim is only: append-only for the application role and locally verifiable. A database owner can rewrite history undetectably.
- **Existing tenants.** Roles are stored per tenant at provisioning, so a one-time migration command adds `audit:read` to each tenant's `institution_admin` role.

### 4.4 Getting real content in without mocks

The catalogue is empty on day one. Without authoring there is nothing to show and no honest way to test. The plan therefore includes a **minimal** authoring path, narrower than the prototype's authoring module:

- API plus a thin UI to create a course, add modules and text lessons, and publish version 1.
- No video upload, no rubric, no versioned diff UI. Lesson `kind` is `text` (markdown) or `link` (external media URL). The prototype's own lesson shows "no video file attached", so this is faithful.

Without this, the alternative is a bulk import CLI. Decision D4.

## 5. Frontend

- **Stack:** React 18, Vite, TypeScript, Tailwind and react-router, matching `carbon-poc/digital-passport-app` so patterns, tooling and Playwright setup carry over. Add TanStack Query for server state and a client generated from the OpenAPI file.
- **Design:** reuse the prototype's tokens (navy `#112e40`, green `#087f69`, mint, the card, KPI and course-cover patterns) as Tailwind theme values. The prototype is the visual spec, not code to copy: it is 1.1 MB of inline HTML per page.
- **Auth:** access token in memory only, refresh via cookie, route guards driven by `/me` permissions, a global 401/403 handler.
- **Remove from the prototype:** role switcher, demo workspace selector, "reset local demo", the screen directory, all "demo" wording.

Screen-by-screen, what is real and what is dropped:

| Screen | Real data shown | Dropped until its module exists |
| --- | --- | --- |
| Sign in | Email and password, tenant resolved from the account | Role picker, "demo workspace" |
| Overview | Active courses, course progress, continue-learning cards from enrolments | "Practical labs" and "Skills demonstrated" KPIs, Learning Agent card, "Upcoming activities" (need labs, wallet, agent, assessment) |
| Course catalogue | Published courses, search, category filter (server-side) | Nothing |
| My learning | Enrolments with progress, last activity, status | Nothing |
| Course overview | Syllabus from the pinned or latest published version, enrol and resume | "View projects" link |
| Lesson player | Lesson body, module outline, mark complete | Video player, "Take knowledge check" link, transcript |

Dropped items are hidden, not stubbed. The KPI row shows only what can be computed. Greeting uses the real display name.

## 6. Testing and quality gates

- **Go:** unit tests; the RBAC matrix; cross-tenant isolation suite; route-permission coverage test; handler tests against a real Nexus backend on etcd, as carbon-poc's `e2e-no-mocks` target does.
- **Playwright e2e** against the real API and graph. Fixtures are created through the public APIs in test setup, never imported from application code.
- **Security checks:** no default secrets, no secrets in logs or responses, rate limit and lockout tests, token expiry and refresh rotation tests.
- **Accessibility:** keyboard navigation and labelled controls on the six screens. Not a compliance claim.

## 7. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| M0 | Repo scaffold, datamodel compiled, etcd and Nexus running locally, OpenAPI draft, `make` targets | Datamodel builds; a node round-trips through the tenant-scoped repository |
| M1 | Platform bootstrap (first platform admin from a one-time secret), tenant provisioning with system roles, user creation, authn, `/me` | A tenant is provisioned and its admin signs in. Cross-tenant read, write, list and watch denied |
| M2 | Authz package, role bindings, RBAC matrix, audit | Matrix passes; CI fails on any route without a permission |
| M3 | Minimal authoring and publish; catalogue and course APIs | A published course appears in the catalogue for a learner |
| M4 | Enrolment, outline, lesson, completion, dashboard APIs | A learner enrols, completes lessons, and progress is derived correctly |
| M5 | Frontend: sign-in plus the five screens on the real API | Playwright journey: sign in, browse, enrol, complete a lesson, see progress. Student cannot reach staff routes by URL or API call |
| M6 | Hardening: MFA for admins, rate limits, key rotation runbook, deployment manifests | Security checklist signed off |

No estimates: they need discovery, especially the Nexus compile flow and local etcd setup.

## 8. Decisions needed

- **D1. Audit store.** **Decided: PostgreSQL ledger**, intent before change, fail closed (section 4.3).
- **D2. Identity.** Local password auth behind an interface for the first slice (recommended), or integrate an OIDC provider from day one? Which provider?
- **D3. Teacher catalogue access.** The prototype gives Teachers no catalogue screen. Should they see courses they teach, scoped by cohort? (Recommended, but cohorts are not in this scope, so initially scope by course.)
- **D4. Content source.** Minimal authoring UI plus API (recommended), or API and import CLI only?
- **D5. Repository layout.** Backend and frontend together in `lms-poc` (assumed here), consuming the Nexus compiler from the sibling `graph-framework-for-microservices` checkout the way carbon-poc does. architecture.md leans toward a separate repo from carbon-poc, which this satisfies.
- **D6. Tenancy tier for local and pilot.** One shared graph with application-level tenant scoping (assumed for this slice) versus a graph runtime per tenant (the silo model). The tenant-scoped repository makes either possible but the first is far cheaper to develop against.
- **D7. Self-enrolment.** Can any learner enrol in any published course, or only where a cohort or admin enrols them? This changes `enrolment:create` from a Student permission to a staff one.

## 9. Risks specific to this slice

- **Nexus is the least-known dependency.** The compile flow needs the sibling compiler repo, and carbon-poc has shown that cluster-scoped CRDs give no isolation. Mitigation: M0 proves the round trip and the tenant-scoped repository before anything else.
- **Per-request permission resolution** reads the graph on every call. Mitigation: short cache invalidated by binding changes, and a load check before M5.
- **An empty product on first open.** With no mock data the first run shows empty states. That is intended, but demos need a script that uses the real APIs to create a tenant and a course.
- **Learner privacy.** Learners may be children. Nothing in this slice shares data with mentors or the public, and none should be added without the consent design in architecture.md section 4.3.

## 10. Status of decisions (27 December 2026)

| # | Decision | State |
| --- | --- | --- |
| D1 | Audit store | **Decided:** PostgreSQL, intent before change |
| D2 | Identity | Built on the recommended default: local passwords behind an interface. Not formally approved |
| D3 | Teacher catalogue access | Built on the recommended default (scoped by course). Not formally approved |
| D4 | Content source | Built on the recommended default (minimal authoring UI and API). Not formally approved |
| D5 | Repository layout | Decided by the user: `backend/` and `ui/` as separate packages in `lms-poc` |
| D6 | Tenancy tier | Built on the shared graph with application-level scoping. Not formally approved |
| D7 | Self-enrolment | Built as self-enrolment by any learner. **Still open** |
