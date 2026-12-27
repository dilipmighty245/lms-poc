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
- Forced password change for the default administrator is not implemented.
- Published course content has no content hash.
- Generated Nexus Update helpers delete the object after an unexpected update error, affecting user, platform admin and session updates; the role update path was replaced by a safe patch.
- `ui/tsconfig.tsbuildinfo` is tracked in git.
