# Carbon LMS — Plan 02: Curriculum and Course Authoring

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The three screens of `02_course_authoring.html`: Course studio, Course builder, Publish & versions.\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (milestones M0 to M2: foundation, authz, audit) and its minimal authoring path (4.4), which this plan replaces with the full workflow.

## 1. Ground rules

Same as the phase-1 plan: production code only, no mock data or demo wording, Nexus graph as system of record, server-side deny-by-default authorisation through the single authoriser, tenant from the verified identity, tenant-scoped repository for all graph access. Nothing is re-decided here.

## 2. What the prototype shows

| Screen | Shows | Gate or rule it implies |
| --- | --- | --- |
| Course studio | Library table: course, version, owner, status (Published or Draft), Edit link, New course | Status is per course version |
| Course builder | Metadata (title, category, duration, version, learning outcomes, prerequisites) and a curriculum outline of modules with an Edit module dialog and Add module | A banner states: *published versions are immutable, changes create a successor draft* |
| Publish & versions | Checklist (metadata, outcomes mapped, assessment rubric versioned, lab requirements) and version history | Publishing freezes a version. The checklist lists dependencies on assessment and lab modules |

The role map gives `author`, `builder`, `publish` to **Teacher** and **Content Author**, and `author` (library only) to **Institution Admin**. Gaps the prototype cannot answer: who may publish versus who may draft, whether a second person reviews, how a course is retired, whether authors can see each other's drafts, and what happens to enrolled learners when a successor is published. The "Faculty team" owner column implies team ownership, which the prototype does not model.

## 3. RBAC

New permissions (extending the code-defined set from phase-1):

| Permission | Meaning |
| --- | --- |
| `course:create` | Create a course and its first draft |
| `course:edit` | Edit a draft version the actor owns or is assigned to |
| `course:review` | Review a draft submitted for publication |
| `course:publish` | Freeze a reviewed draft as a published version |
| `course:retire` | Withdraw a published version from new enrolment |
| `course:read:draft` | See drafts, not only published versions |
| `course:assign` | Assign authors and reviewers to a course |

| Role | Permissions | Scope |
| --- | --- | --- |
| Content Author | create, edit, read:draft | Courses they own or are assigned to |
| Teacher | edit, read:draft on assigned courses. create only if D2 allows | Course scope |
| Institution Admin | read:draft, assign, review, publish, retire | Tenant |
| Reviewer (a binding, not a new role) | review | Course scope |

Invariants:

- **Separation of duties:** the author of a draft cannot be its sole approver. Publishing requires `course:review` by a different user than the last editor. A tenant may waive this only by explicit setting, recorded in audit.
- A published version is immutable at the storage layer: every write path rejects it. The authoriser is not the only guard.
- Draft visibility is scoped. A Student or Parent never sees a draft, including through search or counts.
- Published content from the Saurient-provided library, if any, is read-only to tenants (D5).

The prototype's Teacher access to `publish` is not copied: it would let one person write and release content unreviewed.

## 4. Graph data model

Extends the phase-1 tree. Phase-1 defines `Courses → CourseVersions → Modules → Lessons`. This plan adds:

```
Institution
└─ Courses
   ├─ CourseAssignments        (user, role: author|reviewer, assignedBy)
   └─ CourseVersions           (number, state, createdFrom, outcomes[], prerequisites[], duration, category)
      ├─ Modules / Lessons     (as phase-1, with order and a stable ID across versions)
      ├─ PublicationChecks     (check key, status, evidence reference)
      └─ ReviewRecords         (reviewer, decision approve|return, comment, at)
```

Rules:

- **States:** `draft → in_review → approved → published → retired`. `in_review` can return to `draft`. A published version never returns to draft. Edits to a published course create a successor draft copied from it (`createdFrom`).
- **Stable identity:** modules, lessons and outcomes keep an ID across versions, so progress and analytics can be mapped between versions. The copy operation carries IDs forward.
- **Content hash** of the full version tree is computed at publish and stored. Credentials and evidence later reference the hash.
- **Learning outcomes** are structured items with IDs, not free text, because assessment, rubrics and credentials map to them. The prototype's single text area becomes an outcomes list.
- **Out of the graph:** lesson media and attachments go to object storage with a hash reference. Version-to-version diffs are computed on demand, not stored. Autosave drafts overwrite one draft node, with no per-keystroke history.

## 5. Backend

Module `authoring` inside the single deployable.

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `POST /courses` | `course:create` | Creates the course and draft v1 |
| `GET /courses?state=` | `course:read` or `course:read:draft` | Drafts only for permitted actors |
| `PATCH /courses/{id}/versions/{n}` | `course:edit` | Draft only. Optimistic concurrency by revision, so two editors cannot silently overwrite |
| `PUT /courses/{id}/versions/{n}/modules/{m}` and lesson equivalent | `course:edit` | Reorder, add, remove |
| `POST /courses/{id}/versions/{n}/submit` | `course:edit` | Runs the checklist, moves to `in_review` |
| `POST .../review` | `course:review` | Approve or return with comment |
| `POST .../publish` | `course:publish` | Requires `approved` and a passing checklist. Idempotent |
| `POST /courses/{id}/versions` | `course:edit` | New successor draft from the published version |
| `POST .../retire` | `course:retire` | Stops new enrolment. Existing enrolments continue on their pinned version |
| `GET /courses/{id}/versions/{n}/diff/{m}` | `course:read:draft` | Computed |

**Publication checklist** is computed server-side, never a client flag. Checks that depend on other modules are **registered by those modules**: the assessment module registers "rubric versioned" (plan 03), the labs module registers "lab requirements resolved" (plan 04). Until a module exists its check is absent, so a course without assessments can still publish. A checklist row never shows "Ready" unless the check ran.

Every state change and publish writes an audit event with actor, version and content hash.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Course studio | Courses and versions from the API, state, owner as a real user or team, search and filter server-side | "Faculty team" placeholder: shows the real assigned author |
| Course builder | Editable metadata, structured outcomes, prerequisites, module and lesson tree with reorder, autosave status, concurrent-edit conflict message | Fixed "v2 draft" label. "Duration" becomes a validated field. Demo toasts |
| Publish & versions | Server-computed checklist, review state and comments, version history with hashes, publish and retire actions | "Publish demo v2" and static history. Rows for modules that do not exist yet |

Actions the actor lacks permission for are hidden using `/me`. The server still enforces them.

## 7. Dependencies and out of scope

- Needs phase-1 M2 (authoriser, audit) and the phase-1 Course, Version, Module and Lesson nodes.
- Checklist entries from plan 03 (rubrics) and plan 04 (lab requirements) appear when those land.
- Out of scope: video upload and transcoding, SCORM or LTI import, localisation, per-learner content variants, marketplace sharing of courses between tenants.

## 8. Testing and gates

- State machine tests for every legal and illegal transition, including attempts to edit `published` through every endpoint.
- Authz matrix additions: role × action × (own draft, other's draft, other tenant, published).
- Separation-of-duties test: author cannot approve own submission unless the tenant waiver is set and audited.
- Concurrency test: two editors, second write rejected with a conflict.
- Hash test: identical content gives the same hash, any edit changes it.
- Playwright journey on the real API: author creates, submits, reviewer approves, admin publishes, learner sees it in the catalogue and enrols, author creates a successor and the enrolled learner stays on the old version.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| A1 | Draft data model, CRUD for versions, modules, lessons, outcomes | A draft round-trips through the graph with stable IDs |
| A2 | State machine, review, publish, content hash, successor drafts | Published versions cannot be modified through any path |
| A3 | Permissions, bindings, separation of duties, audit | Matrix and SoD tests pass |
| A4 | Course studio, builder and publish screens | Playwright journey above passes |
| A5 | Checklist registration hook for plans 03 and 04 | A registered check blocks publish until it passes |

## 10. Decisions needed

1. **Review step.** Mandatory separate reviewer (recommended), or optional per tenant?
2. **Teacher authoring.** Can Teachers create courses, or only edit assigned ones? Recommendation: edit assigned only, creation by Content Author or Admin.
3. **Ownership.** Individual owner, or a team? Recommendation: individual owner plus assignments, teams later.
4. **Outcomes.** Structured outcome items with IDs (recommended) versus free text.
5. **Shared library.** Does Saurient ship a read-only base catalogue that tenants copy from? It changes tenancy and licensing questions.
6. **Retirement behaviour.** Existing enrolments continue on the pinned version (recommended) versus forced migration.

## 11. Risks

- **Checklist theatre:** a checklist of static "Ready" rows would be worse than none. Checks must be computed or absent.
- **Version identity drift** breaks progress mapping and credential references. Stable IDs and the content hash prevent it, and need tests from the first milestone.
- **Authoring scope creep** into a full content-management product. Keep text and link lessons until the credential slice ships, as architecture.md recommends.
- **Child-facing content:** published lessons reach minors. Content review is a human control, which is another reason to keep the reviewer step mandatory.
