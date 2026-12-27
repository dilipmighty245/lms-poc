# Carbon LMS — Prototype Gaps

**Date:** 25 December 2026\
**Status:** Working register. Update as gaps are closed.\
**Source:** `Carbon_LMS_Module_Wise_HTML.zip` (13 Dec 2026). Each gap is something the prototype does not define, contradicts, or fakes, and that production needs settled. The module plans ([plan 01](plan-01-learning.md), [02](plan-02-course-authoring.md) to [11](plan-11-access-support.md)) carry the detail and the decision for each.

The prototype is a UX and scope statement. Its role map is a navigation list only, and every figure in it is synthetic.

## 1. Cross-cutting

| # | Gap | Why it matters | Where handled |
| --- | --- | --- | --- |
| X1 | The role map is the whole access model: role to screens, with no permissions, scopes or data rules | Cannot answer who sees whose data or who may change what | Plan 01, section 2 |
| X2 | A role switcher and a password-less "demo workspace" sign-in stand in for authentication | Not an authorisation boundary. Must be removed | Plan 01, plan 11 |
| X3 | State, gates and scoring run in the browser with `localStorage` | Every gate and score must move server-side | All plans |
| X4 | Every number, name and status is a fixture (100 learners, 98% quality, Alex Learner, etc.) | Must not be read as requirements. Screens show real data or are hidden | All plans |
| X5 | No retention, erasure or consent model for learner data, though learners may be children | Needs design and legal review. No compliance claim is made | Plans 06, 08, 10, 11 |
| X6 | No tenancy tier decision: the prototype assumes a graph runtime per institution | Cost against small schools. The graph itself gives no isolation | Plan 01 D6, plan 09 |
| X7 | No notification coverage for several roles | Lab Admin, Examiner, Platform Admin and Content Author have events to be told about | Plan 11 |

## 2. Roles

| # | Gap | Where handled |
| --- | --- | --- |
| R1 | **"Assigned credential officer" is named in the credential policy but is not one of the eight roles** | Plan 07, D1 |
| R2 | The Examiner is given the registry, and so the issue button, which contradicts "issuance by a separately authorised principal" | Plan 07 |
| R3 | A single "Platform Admin" role covers provisioning, security and destructive actions. The plans split it into operator, security and owner (**an addition, not in the prototype**) | Plan 09, D1 |
| R4 | Teacher has no catalogue screen, though a teacher must see the courses they teach | Plan 01, D3 |
| R5 | Teacher is given `publish`, letting one person write and release content unreviewed | Plan 02 |
| R6 | Institution Admin has no roster access, though they manage cohort membership | Plan 08, D2 |
| R7 | Teacher, Institution Admin and Examiner have none of the lab screens, though a teacher grading evidence must see it | Plan 04 |
| R8 | No machine principals are modelled: devices, the VEERA Bridge and the Learning Agent | Plans 05, 06 |
| R9 | No model for linking a Parent / Mentor to a learner | Plan 06, D5 |

## 3. Module gaps

### 01 Learning (plan 01)
- No enrolment rules: whether any learner may enrol in any published course (plan 01, D7).
- Lessons have no video, transcript or attachment source. The prototype says "no video file attached".
- The catalogue has no content until an authoring path exists.
- Progress figures have no definition. They are derived from completed lessons of the pinned course version.

### 02 Course authoring
- Who may draft versus publish, and whether a second person reviews.
- How a course is retired, and what happens to enrolled learners when a successor is published.
- Team ownership ("Faculty team") is shown but not modelled.
- The publication checklist shows static "Ready" rows, including for modules that do not exist yet.
- Learning outcomes are free text, but assessments, rubrics and credentials need structured outcome IDs.

### 03 Assessment
- **The quiz scores in the browser and ships the answer key to the client.** Not acceptable in production.
- No review or approval of questions before use.
- No moderation or second marker.
- Learners have no screen for their own results or feedback.
- No appeal or correction path, though corrections must create a new evaluation version.
- No attempt window, timer authority or file-upload handling.

### 04 Practical labs
- Who assigns a project to a cohort, and who may book a lab.
- How a physical device is proven to be the one the learner holds.
- What happens when a session ends or a device drops.
- Simulator data is labelled synthetic on screen but the label is not a record field.
- The "never actuate industrial equipment" warning is text only.

### 05 Device cloud
- No device-side role for the Bridge, and no teacher view of device health.
- No rule for who may export telemetry.
- "No real device credentials are generated" is the gap to close: pairing and identity are unmodelled.
- Sample interval, firmware and heartbeat values are illustrative.

### 06 Learning intelligence
- How consent for mentor sharing is granted, by whom for under-age learners, how long it lasts and how it is revoked.
- Whether a teacher sees recommendations before the learner.
- "Skill alignment" percentages for career pathways need a skill framework that does not exist.
- The competency model and the rule definitions are not specified.

### 07 Credentials
- **The verification token is a fixed, readable string.** A guessable sequential token would be an enumeration hole.
- No expiry, renewal or supersession in the screens.
- No model of what a returned review does.
- No credential format or signing approach.
- Simulator-only evidence is accepted ("Source: Synthetic simulator") with no policy on whether it may back a credential.

### 08 Institution
- How users are invited and verified, and how learners enter and leave the system.
- Roles carry no scope (campus, department, cohort).
- **Attendance appears on the roster with no source of truth.** It does not exist elsewhere in the product.
- No bulk import or export hygiene.
- No retention rules for learner records.

### 09 Platform
- No suspend, reactivate, offboard or delete lifecycle.
- No break-glass or support-access model.
- Region is a dropdown, not a placement constraint.
- **The graph explorer's sample query reads a learner (`learner(id: "ST-001")`),** which would let a platform operator read learner data if built literally.

### 10 Governance
- Audit scope: Lab Admin and Examiner both see "audit" but should see different events.
- Whether the audit can be altered or deleted, and how long it is kept.
- Which settings belong to the institution and which to the platform, and what "Child learner access" changes.
- Minimum group sizes for analytics. Small cohorts of children could be re-identified.
- Cyber Shield lists six *target controls* as cards, which a reader could take for active features.

### 11 Access and support
- Password reset, MFA enrolment and recovery, session management, and account export or deletion.
- Who answers support requests, and the delivery channel for notifications.
- Language and time-zone effects on content.
- The all-screens directory and "Reset local demo" are prototype aids with no production equivalent.

## 4. Open source gap

`cybershield_design.md` in `carbon-poc` exists only on the branch `docs/utility-intelligence-cybershield`, which was not readable from the local checkout. Plan 10 relies on architecture.md for Cyber Shield and lists reconciliation as a decision.

## 5. Closed implementation gaps and remaining gaps

- Audit ledger gap: closed by the PostgreSQL append-only application ledger and verification API; see [README](../README.md#configuration).
- OpenAPI gap: closed by `backend/api/openapi.yaml` and the generated UI client; see [README](../README.md#make-targets-repo-root).
- Signed external checkpoints and retention are not implemented.
- MFA for administrators is not implemented.
- Default administrator password change: closed for newly seeded admins; the API gate, self-service password rotation, other-session revocation and UI flow are implemented. Existing admins are not retroactively flagged.
- Published content hash: closed for newly published versions; course detail and pinned enrolment outline return the stored SHA-256. Older published versions remain unchanged without a hash.
- Generated Nexus Update helpers can delete the object after an unexpected update error. This application-call gap is closed: the final enrolment activity call now uses a typed merge patch, a resource-version precondition and a cache wait. No generated `Update(...)` calls remain in `backend/internal/graph`.
- TypeScript build-state hygiene: closed in `6d1870a`; `ui/tsconfig.tsbuildinfo` is untracked and ignored. Two consecutive `make typecheck-ui` runs after the commit passed and left the working tree clean.

### Plan 01 hardening: next work

Finish this hardening sequence before expanding into another module. Implement one step at a time, run its acceptance checks, then commit locally before continuing. Do not push. Stop when an unresolved design decision is required.

1. **Build-state hygiene — complete.** See `6d1870a` above.
2. **Content hash at publish — complete.** Store a SHA-256 over a canonical encoding of the version tree: ordered outcomes, modules and lessons, including stable IDs, titles, kinds, minutes and bodies. Persist it on publication, keep it immutable, expose `contentHash` in course detail and enrolment outline responses, and leave drafts without a hash. Edit OpenAPI first, regenerate the UI client, and retain the existing `course.publish` audit outcome.
   - **Identity decision (approved):** include module and lesson IDs. Cross-course equality requires matching content and IDs; independently created courses with fresh IDs may hash differently. Keep course identity, version number, state and publication time outside the hash. This step retains the current authoring identity behavior; carrying IDs across edits remains part of Plan 02. Existing versions published before hash support are not rewritten.
   - **Acceptance passed:** graph and HTTP integration tests with race detection cover equal hashes across two courses with matching IDs, lesson edits, immutable published/retired versions, drafts without hashes, pinned outlines and unchanged successful `course.publish` outcomes. Course/version writes now use typed-clientset merge patches and post-patch cache waits. Unit tests, build, scoped vet (with and without integration tags), integration compilation and `make check` passed.
3. **Default administrator password change — complete.** Add `mustChangePassword` to platform admins, set only when a new default admin is seeded from `LMS_DEFAULT_ADMIN_PASSWORD`. Never overwrite an existing admin or flag bootstrap/provisioned admins.
   - Define authenticated `POST /api/auth/password/change` in OpenAPI first, accepting `currentPassword` and `newPassword`. Verify the current Argon2id password, enforce the existing password policy, reject reuse, rotate the hash, clear the flag, and revoke every other session of the subject. Apply login-style rate limits and count wrong current passwords toward lockout.
   - While flagged, allow only `/api/me`, `/api/auth/password/change`, `/api/auth/logout` and `/api/auth/refresh`; refuse other API operations with HTTP 403 and a stable error code. Return the flag from `/api/me`.
   - Add `auth.password.change` to the audit allow-list and route audit table test, using object type `session` or `user`. Events must contain no password material.
   - Route flagged users to a Change password screen with labelled fields and no other navigation, then to the platform page after success. Use the generated typed request transport.
   - **Acceptance passed:** real-stack tests with race detection cover seed-only flagging, the API gate, successful rotation, other-session revocation, old-password rejection, current-session preservation, unrelated-subject isolation, wrong-password lockout, rate limits and audit events without password material. The single Playwright run passed all seven tests, including the graph-created flagged-admin flow.
   - **Shared-stack test hygiene:** the session-sweep test selects only its own fixture subjects/tenant; browser setup creates and deletes throwaway graph admins and their sessions. `LMS_RUN_DIR` isolates test-stack logs/PID files; default ports and run files are preserved.

4. **Enrolment activity patch — complete.** The completion path patches only `lastActivity` and preserves the existing partial-write audit behavior if recording a completion succeeds before the activity update fails. Real-cluster regression tests passed for cancelled patches, server-side stale-version conflicts, preservation of enrolment fields/completions/unrelated metadata, immediate reads and idempotent completion retries. HTTP regression coverage confirms a partial completion retains the enrolment and progress, and retry returns the derived completed progress without changing the original completion timestamp. No datamodel or API contract changes are needed. Build, scoped vet (with and without integration tags), DB-free unit tests, the full integration suite with race detection, `make check` and the single Playwright run (7/7) passed. Audit restore matched 2,281 rows and verified all 80 chains; its seven unresolved intents older than five minutes match the deliberately interrupted operation types in the existing crash tests and were left in audit history. Shared-cluster counts returned to 2 institutions / 2 platform admins / 47 sessions; the isolated test stack was stopped.

**Validation and shared-stack boundaries**

- Keep unit tests DB-free. Integration tests use the `integration` tag, the real kind cluster (`backend/.kubeconfig`) and PostgreSQL (`lms-postgres`), with random fixture names and graph-layer tenant/admin cleanup, including sessions.
- Never modify the tenants `Northfield Technical College` or `Gowtham Model School`, admins `founder` or `default-admin`, or sessions not created by the test. Do not print secrets.
- Regenerate the datamodel and CRDs when changed (`make -C backend datamodel-build`, `make -C backend crds`); keep `backend/build` out of git. API changes require `make generate-api`, `make check-api` and `make typecheck-ui`.
- Final backend checks, from `backend/`: `go build ./...`; `go vet ./internal/... ./cmd/...`; `go vet -tags integration ./internal/... ./cmd/...`; `go test -count=1 ./internal/... ./cmd/...`. Run `make test-integration`, `make check` and `make check-audit-restore` from the repository root.
- Run the full integration suite on a quiet cluster. Before and after, run direct `kubectl --kubeconfig backend/.kubeconfig get <resource> -o name | wc -l` commands for institutions, platform admins and sessions; require unchanged counts.
- Run Playwright once against API/UI ports `18090`/`15180`, using the existing dev script overrides. Do not start services on `8090`/`5180`; stop only processes started for these checks. Observe the sign-in rate limit.
- Report each step's commit hash, diff stat, exact validation commands and exit codes, bounded output, and any checks that could not run. Remove or mark gaps closed only after acceptance passes.

**Deferred pending separate decisions:** administrator TOTP enrollment/recovery; campus/department/cohort scope rules; separation-of-duties hooks; structured learning-outcome IDs; external audit checkpoint signing and retention; implementation of Plans 02–11. Existing Plan 01 decisions D2–D4 and D6 remain formally unapproved, and D7 (self-enrolment policy) remains open; see [section 10](plan-01-learning.md#10-status-of-decisions-27-december-2026).

**Final validation (27 December 2026):** `go build ./...`, scoped `go vet` with and without integration tags, DB-free unit tests, `make test-integration` (race detection), `make check`, the Playwright suite once (7/7) and `make check-audit-restore` passed. The audit restore matched 1,130 rows and verified 42/42 chains. Institution/platform-admin/session counts returned to **2 / 2 / 47** after both integration and browser runs. The pre-existing bootstrap-dependent RBAC integration test skips on an already bootstrapped cluster; the new acceptance tests use random admins instead. Test API/UI processes on 18090/15180 were stopped. Remaining gaps and deferred decisions above are still open.
