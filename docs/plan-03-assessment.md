# Carbon LMS — Plan 03: Assessment and Examination

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The five screens of `03_assessment.html`: Assessment builder, Question bank, Quiz / exam, Assignments, Grading & rubric.\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (M0 to M2), [plan-02-course-authoring.md](plan-02-course-authoring.md) (versioned courses, stable outcome IDs, checklist hook).

## 1. Ground rules

Same as phase-1: production code, no mock data, Nexus graph as system of record for definitions and decisions, one authoriser, tenant from identity, tenant-scoped repository. One addition specific to this module: **correct answers and rubric internals never leave the server** until policy allows.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Assessment builder | Title, pass mark, attempt limit, duration, question source (bank or manual), review policy (*Teacher approval* or *Deterministic quiz*), selected questions at one point each | An assessment is configured, then published as a version |
| Question bank | Question, type, learning outcome, status Active, Add question (text, correct answer, outcome) | Items are versioned and mapped to outcomes |
| Quiz / exam | One question at a time, navigator, all five must be answered, score, attempt number, Pass or Retry | Pass mark 60. **The prototype scores in the browser and ships answers to the client. Not acceptable.** |
| Assignments | Brief, free-text explanation, file attachment, status Pending or Submitted, "Submit revision" after first submission | Submissions can be revised until graded |
| Grading & rubric | Four criteria scored out of 25 (sensor setup, data accuracy, interpretation, evidence quality), feedback, evidence references (project, lab session, evaluation ID) | **Gate: grading is blocked until learner evidence is submitted.** Finalising produces an evaluation |

Roles from the map: Student has `quiz` and `assignments`. Teacher has `questionbank`, `assessment`, `grading`. Content Author has `questionbank`. Institution Admin has none. Gaps: nobody reviews questions before use, no one but the Teacher may grade (no moderation, no second marker), learners cannot see their own results or feedback screen, and no appeal or correction path is drawn, although architecture.md requires corrections to create a new evaluation version.

## 3. RBAC

| Permission | Meaning |
| --- | --- |
| `question:create`, `question:edit`, `question:approve` | Question bank authoring and review |
| `assessment:create`, `assessment:edit`, `assessment:publish` | Assessment definitions |
| `attempt:start`, `attempt:answer`, `attempt:submit` | Taking an assessment |
| `submission:create`, `submission:read` | Assignment submissions |
| `evaluation:create`, `evaluation:finalise`, `evaluation:correct` | Grading |
| `evaluation:read` | Read results |
| `result:read:self` | A learner reading their own results and feedback |

| Role | Permissions | Scope |
| --- | --- | --- |
| Student | attempt:*, submission:create, result:read:self | Own records, enrolled courses only |
| Teacher | evaluation:*, submission:read, assessment:edit and publish, question:edit | Cohorts and courses they teach |
| Content Author | question:create, edit, assessment:edit | Assigned courses |
| Institution Admin | question:approve, assessment:publish, evaluation:read | Tenant, read-only on evaluations |
| Examiner | evaluation:read of finalised evaluations only | Assigned engagements (plan 07) |

Invariants:

- A learner can start an attempt only if enrolled in the course version that contains the assessment, within the attempt limit, and the attempt window is open.
- **Question approval is separate from authoring.** The author of an item cannot be the only approver.
- A grader cannot grade their own submission, and an examiner cannot also be the grader of the same evaluation (separation of duties, enforced in the authoriser as a hook).
- Rubric scores, feedback and marks are hidden from the learner until the evaluation is finalised.
- Finalised evaluations are immutable. A correction creates a successor version with a reason, and the earlier version stays readable.

## 4. Data model

Definitions and decisions go in the graph. Attempts, answers and submission metadata are high-volume transactional rows, so they go in PostgreSQL, as architecture.md already decided.

```
Graph (under Institution)
├─ QuestionBank
│  └─ Questions → QuestionVersions   (type, stem, options, outcomeIDs, state draft|approved|retired)
├─ Assessments → AssessmentVersions  (course version ref, passMark, attemptLimit, duration,
│                                      reviewPolicy, itemRefs[] pinned to question versions, state)
├─ Rubrics → RubricVersions          (criteria[]: key, label, maxPoints, descriptor levels)
└─ Evaluations → EvaluationVersions  (submission ref, rubric version, scores, feedback,
                                      state draft|finalised, supersedes, reason, evidenceHash)

PostgreSQL
├─ attempts, attempt_answers         (learner, assessment version, started/submitted, server-side score)
├─ submissions                       (learner, assignment, revision, text, file refs, submitted_at)
└─ audit, outbox                     (shared with phase-1)

Object storage: submitted files, with hash and content type recorded
```

Rules:

- **Pinning:** an assessment version references exact question versions. Editing a question after publication never changes a live assessment.
- **Delivery contract:** `GET attempt` returns stems and options only. Correct answers, scoring keys and per-option feedback stay in the server. Option order may be shuffled per attempt, with the seed stored.
- **Timers and limits** are server-authoritative. The client countdown is cosmetic.
- **Deterministic quizzes** (the prototype's second review policy) are auto-scored on submit by the server. **Teacher approval** policy holds the result in `pending_review` until a teacher finalises it.
- **Evaluation corrections** create a new version. The Learning Agent, when it exists (plan 06), may read evaluations but never write them.
- **Uploads:** size and type allow-list, malware scanning before the file is made available to a grader, filenames never used as paths, and private storage with short-lived signed URLs.

## 5. Backend API

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `POST /questions`, `PATCH /questions/{id}` | `question:create`, `question:edit` | Edits create a new version |
| `POST /questions/{id}/versions/{n}/approve` | `question:approve` | Not by the last editor |
| `POST /assessments`, `PATCH`, `POST .../publish` | `assessment:*` | Publish requires approved items and a valid rubric. Registers the "rubric versioned" check with plan 02 |
| `POST /assessments/{id}/attempts` | `attempt:start` | Enforces enrolment, limit, window. Idempotent per open attempt |
| `PUT /attempts/{id}/answers/{item}` | `attempt:answer` | Owner only, while open |
| `POST /attempts/{id}/submit` | `attempt:submit` | Server scores. Returns result only if policy allows |
| `GET /me/results` | `result:read:self` | Finalised results only |
| `PUT /assignments/{id}/submission` | `submission:create` | Creates a revision while ungraded |
| `GET /assignments/{id}/submissions` | `submission:read` | Staff, scoped by cohort or course |
| `POST /evaluations`, `POST .../finalise`, `POST .../correct` | `evaluation:*` | Finalise needs submitted evidence. Correct needs a reason |

Errors are generic where they could leak ("not available" instead of "limit reached for another learner"). Every state change writes an audit event.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Assessment builder | Real configuration form with validation, picker over approved questions, publish | "Demo assessment saved" toast, fixed Module 4 title |
| Question bank | Questions with versions, outcome from plan 02 structured outcomes, status, approve and retire | Hard-coded "Energy fundamentals" outcome |
| Quiz / exam | Server-delivered question, answer saving, navigator, server countdown, result per policy | Client-side answer key and scoring, "Demo" and "untimed preview" wording, instant score when policy says pending review |
| Assignments | Real brief from the course version, submission with revisions and files, status and feedback after finalisation | Hard-coded worksheet, "Illustrative input", local-only file input |
| Grading & rubric | Submission queue, rubric from the version, scores with computed total, feedback, evidence references, finalise and correct | Fixed learner "Alex", pre-filled scores, the "Demo" button. Evidence links appear only when plan 04 exists, and until then evidence-gated grading shows only assignments |

## 7. Dependencies and out of scope

- Needs plan 02 (course version, outcome IDs, checklist hook) and phase-1 enrolments.
- The grading gate "evidence must be submitted" is generalised: the evaluation references a submission, and for practical work that is plan 04's evidence manifest.
- Out of scope: proctoring, plagiarism detection, adaptive testing, peer review, AI-assisted grading, and any claim about exam validity or accreditation.

## 8. Testing and gates

- Authz matrix: role × action × (own attempt, other learner's attempt, other cohort, other tenant, before and after finalisation).
- **Answer-key leakage test:** no response, log or error from any learner endpoint contains a correct answer.
- Attempt limit, window and timer enforced when the client is bypassed or replayed. Concurrent submit is idempotent.
- Evaluation immutability and correction chain tests. Grading without evidence is rejected.
- Upload tests: oversized, wrong type, path tricks, scan failure.
- Playwright journey: author builds and publishes, learner attempts and is scored on the server, teacher grades and finalises, learner sees the result only afterwards.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| S1 | Question bank and versions, approval flow | Pinned versions survive later edits |
| S2 | Assessment definitions, publish, checklist registration with plan 02 | A course cannot publish with an unversioned rubric |
| S3 | Attempt engine in PostgreSQL, server scoring, limits, timers | Key-leakage and bypass tests pass |
| S4 | Assignments, uploads, rubric grading, finalise and correct | Immutability and SoD tests pass |
| S5 | Frontend for all five screens | Playwright journey passes |

## 10. Decisions needed

1. **Question types for the first release.** Multiple choice only (as the prototype), or also short answer and numeric? Recommendation: multiple choice and numeric, since short answer needs grading workflow.
2. **Moderation.** Allow a second marker or moderator? Recommendation: model the hook now, ship it later.
3. **Result visibility.** Immediate on auto-scored quizzes, and after finalisation otherwise (recommended), or always after finalisation?
4. **Learner-facing feedback and appeals.** Is there a formal appeal path, or only teacher-initiated correction?
5. **File storage and scanning service** for submissions. Which store and scanner?
6. **Retention** of attempts and submissions, which are learner records, possibly of minors. Per-institution, with a platform default.

## 11. Risks

- **Answer leakage** by copying the prototype's client-side scoring. The delivery contract and the leakage test exist for this reason.
- **Grade integrity:** any path that edits a finalised evaluation undermines credentials. Corrections must be append-only.
- **Volume:** attempt answers grow quickly. They stay out of the graph.
- **Minors' data:** submissions can contain personal data. Access is scoped, and retention and consent need review before real learners are loaded. This plan makes no compliance claim.
