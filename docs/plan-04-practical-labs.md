# Carbon LMS — Plan 04: Projects and Practical Labs

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The four screens of `04_practical_labs.html`: Projects & labs, Live lab session, Evidence submission, Lab bookings.\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (M0 to M2), [plan-02-course-authoring.md](plan-02-course-authoring.md), [plan-03-assessment.md](plan-03-assessment.md) (submissions and evaluations). Device and telemetry details are owned by plan 05.

## 1. Ground rules

Same as phase-1. Two rules specific to this module, both from architecture.md:

1. **Simulator data is always labelled synthetic** and can never be presented as, or counted as, live hardware evidence.
2. **A browser never commands industrial equipment.** The prototype itself warns of this. It is enforced in the backend, not only in the UI text.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Projects & labs | Three project cards, each tagged "Approved demo simulator", with an Open practical link | Projects are curriculum objects with an approved environment |
| Live lab session | Device picker (a VEERA board or a SaurEdge gateway), connect and disconnect, power, voltage and sample count, a chart, **Capture sample**, an experiment guide, and a warning not to actuate industrial equipment | **Gate: capture is blocked until connected.** Samples are captured with context |
| Evidence submission | Manifest for a lab session: source (Simulator, marked Synthetic), learner observation, frozen project version, free text, file upload | **Gate: at least one captured sample is needed to submit.** Review path is lab session, evidence, teacher rubric, examiner |
| Lab bookings | Reserve a lab, cohort, date and session slot, with a list of sessions and Available or Reserved status | A scarce resource is booked by cohort |

Roles from the map: Student has `projects`, `lab`, `evidence`. **Lab Admin** has `labbookings`. Teacher, Institution Admin and Examiner have none of these. Gaps: who assigns a project to a cohort, who can see learners' sessions (a teacher grading evidence clearly must), how bookings relate to a learner starting a session, whether a Student can book, what happens when a session ends or a device drops, and how a physical device is proven to be the one the learner holds.

## 3. RBAC

| Permission | Meaning |
| --- | --- |
| `project:read`, `project:create`, `project:edit` | Practical definitions (authored as part of a course version, plan 02) |
| `session:start`, `session:capture`, `session:end` | Run a lab session |
| `session:read` | Read someone's session and its samples |
| `evidence:create`, `evidence:submit` | Build and submit a manifest |
| `evidence:read` | Read a submitted manifest |
| `booking:create`, `booking:cancel`, `booking:read`, `booking:manage` | Lab reservations |

| Role | Permissions | Scope |
| --- | --- | --- |
| Student | project:read, session:*, evidence:create and submit, booking:read, booking:create if D3 allows | Own sessions, enrolled courses, own cohort bookings |
| Teacher | project:read, session:read, evidence:read, booking:create | Cohorts they teach |
| Content Author | project:create, edit | Assigned courses |
| Lab Admin | booking:manage, session:read for diagnostics, no evidence content | Labs and devices they administer |
| Examiner | evidence:read of frozen manifests | Assigned engagements (plan 07) |
| Parent / Mentor | none by default | Consent-gated read of progress only, never raw sessions (plan 06) |

Invariants:

- A session is owned by one learner. Only that learner can capture into it. Staff read, never write.
- **A submitted manifest is frozen.** Revisions create a new manifest version. The submitted one stays unchanged and is what graders and examiners see.
- A session can start only if the learner is enrolled in the course version that contains the project, a booking exists where the lab requires one, and the device is assigned to that learner or cohort (plan 05).
- Lab Admin cannot read evidence content or grades. Their access is to bookings and device health.

## 4. Data model

```
Graph (under Institution)
├─ Projects                 (definition lives in a course version: title, outcomeIDs, environment
│                            allowed [simulator|veera|saurEdge], evidenceRequirements)
├─ LabResources             (lab or classroom, capacity, device pool ref)  → plan 05 owns devices
├─ Bookings                 (resource, cohort, slot start/end, state, createdBy)
├─ LabSessions              (learner, project version, device ref or simulator, state,
│                            startedAt, endedAt, window ref)
└─ EvidenceManifests → ManifestVersions
                          (session ref, telemetry window refs, file refs with hashes,
                           learner statement, provenance: synthetic|hardware, state draft|submitted,
                           manifestHash, supersedes)

TimescaleDB:  measurement samples, keyed by session and window (owned by plan 05's ingestion)
Object store: uploaded files and photos, content hash recorded
PostgreSQL:   audit and outbox, session event log (connect, drop, capture, end)
```

Rules:

- **Samples never live in the graph.** A manifest holds references to telemetry windows (device, time range, count, hash), not values. This matches architecture.md and the etcd constraint from carbon-poc.
- **Provenance is a required, immutable field** on every manifest line: `synthetic` or `hardware`. A credential policy that requires hardware evidence (plan 07) rejects any manifest containing synthetic lines. The default for the simulator path is synthetic, and it cannot be changed by the learner.
- **Booking** is a time-boxed claim with a unique slot constraint. Double booking is prevented at write time with a conditional write, not checked in the UI.
- **Session lifecycle:** `created → active → ended → (manifest submitted)`. Idle timeout ends it. A dropped device marks a gap, never fills it.
- **Manifest hash** covers the session, window references, file hashes and statement, so later review can show nothing changed.

## 5. Backend API

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `GET /projects`, `GET /projects/{id}` | `project:read` | From the enrolled course version only |
| `POST /projects/{id}/sessions` | `session:start` | Checks enrolment, booking, device assignment. Idempotent per open session |
| `POST /sessions/{id}/samples` | `session:capture` | Records a capture marker and window reference. Rejected unless the session is active. Values come from the ingestion path, never from the client |
| `GET /sessions/{id}/stream` | `session:read` (owner or staff) | Live view of the learner's own data via WebSocket or SSE |
| `POST /sessions/{id}/end` | `session:end` | Owner or timeout |
| `POST /sessions/{id}/evidence` | `evidence:create` | Draft manifest |
| `POST /evidence/{id}/submit` | `evidence:submit` | Requires at least one capture, freezes, computes hash. Idempotent |
| `GET /evidence/{id}` | `evidence:read` or owner | Staff scoped by cohort |
| `POST /bookings`, `DELETE /bookings/{id}` | `booking:create`, `booking:cancel` | Conflict returns a clear error |
| `GET /labs/{id}/bookings` | `booking:read` | Calendar view |

The capture gate ("connect first") and the submit gate ("at least one sample") are server rules. Commands to devices go through plan 05's allow-listed classroom actions only. Industrial devices (SaurEdge) are read-only, with commands disabled at the service.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Projects & labs | Projects from the learner's enrolled course versions, environment, status, open practical | Three hard-coded cards, the "Approved demo simulator" tag (replaced by the real environment) |
| Live lab session | Real device or simulator choice from the learner's assignment, true connection state, live readings from the ingestion path, sample count, chart, guide from the project | Fixed 1.84 kW and 231 V values, synthetic chart presented as live, toggle that flips a local flag. A visible **Synthetic** badge stays for simulator sessions |
| Evidence submission | Manifest with real provenance per line, observation text, uploads with scanning status, submit and frozen state, review path status | Local-only file input, "Demo evidence submitted" toast, review path steps whose modules are missing |
| Lab bookings | Real calendar of resources and slots, create and cancel, conflict handling, own cohort | Fixed slot list, "Reserve demo slot" |

Where the device cloud (plan 05) does not exist yet, only the simulator path is offered, and the UI says plainly that this is simulated.

## 7. Dependencies and out of scope

- Needs plan 05 for devices, assignment, pairing and ingestion, and plan 03 for the teacher evaluation that follows a submitted manifest.
- The simulator is a real backend component that generates labelled synthetic telemetry through the same ingestion path. It is not client-side JavaScript.
- Out of scope: remote actuation, video streams of labs, automated experiment marking, group (multi-learner) sessions, and QR or paper lab logs.

## 8. Testing and gates

- Gate tests: capture before connect fails, submit with zero samples fails, both through the API and not only the UI.
- **Provenance test:** a manifest with simulator data can never be read as hardware, including after export.
- Freeze and hash tests: submitted manifests are immutable and a revision creates a successor.
- Booking race test: two concurrent requests for one slot, exactly one succeeds.
- Authz matrix: learner, teacher in and out of cohort, Lab Admin (no evidence), other tenant.
- Allow-list test: attempts to send any command to a SaurEdge device are rejected.
- Playwright journey on the real simulator: book, start, connect, capture, submit, teacher sees the frozen manifest marked synthetic.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| L1 | Project definitions inside course versions, booking model and API | Concurrent booking test passes |
| L2 | Session lifecycle, simulator service, sample markers and telemetry references | Session produces labelled synthetic windows through the ingestion path |
| L3 | Manifests, freeze, hash, provenance, uploads with scanning | Immutability and provenance tests pass |
| L4 | Frontend for the four screens | Playwright journey passes |
| L5 | First real device path through plan 05 | A manifest with hardware provenance is created and read by a teacher |

## 10. Decisions needed

1. **First release environments.** Simulator only, or simulator plus one real device path? Recommendation: simulator first, with the model already supporting hardware, as the phasing table in architecture.md suggests.
2. **Live stream transport.** WebSocket or SSE for learner readings? Recommendation: SSE, since the flow is one-way.
3. **Who may book.** Students directly, or only Teachers and Lab Admins for a cohort? Recommendation: Teacher or Lab Admin, learners see their bookings.
4. **Session policy.** Is a booking mandatory for every project, or only for scarce hardware labs?
5. **Evidence scanning and storage** for photos and code. Which scanner and bucket policy, and what retention for minors' media?
6. **Sample granularity** retained for evidence: the full window, or downsampled with a hash of the raw window?

## 11. Risks

- **Synthetic data passed off as hardware** is the integrity risk behind the credential. Provenance is therefore a required immutable field, tested end to end.
- **Classroom hardware safety.** Anything that can command a device must be an explicit allow-list with no industrial path.
- **Photos and code uploads from minors** can contain personal data. Scanning, access scope and retention need design review before real learners use the system.
- **Booking disputes** if conflict handling lives in the UI. The slot constraint is in the data layer.
