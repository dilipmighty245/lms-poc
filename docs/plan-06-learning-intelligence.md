# Carbon LMS — Plan 06: Learning Intelligence and Careers

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The five screens of `06_learning_intelligence.html`: Learning Agent, Learning progress, Intervention Desk, Career pathways, Shared learner progress (Parent / Mentor).\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (M0 to M2), [plan-03-assessment.md](plan-03-assessment.md) (evaluations, outcomes), [plan-04-practical-labs.md](plan-04-practical-labs.md) (practical results). This module is phase P3 in architecture.md and depends on real learning records existing first.

## 1. Ground rules

Same as phase-1. Module-specific, from architecture.md section 4.3:

1. **Deterministic rules first. The agent must work with AI turned off.** AI, if ever added, is optional per tenant, off by default for children where required, and advisory.
2. **The agent suggests only.** It never writes grades, evaluations, eligibility, credentials or enrolments. This is enforced by its permissions, not by promise.
3. **A human approves any consequential action,** such as a support plan.
4. **Mentor and parent visibility requires explicit, revocable consent** and shows an allow-listed summary only.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Learning Agent | Recommended next actions, each with its rule (for example "skill score below 60%"), a skill graph context, a "Request support" button, and a hint: *rules, not a live AI model, never changes grades or eligibility* | Every recommendation cites its rule and data |
| Learning progress | KPIs (progress, quiz average, lab completion, skills), competency bars per skill, trend, completion history by module (theory, practical, status) | Competency is derived from outcomes and evidence |
| Intervention Desk | Queue: learner, signal, recommended support, status, Review opens a support plan form | A teacher reviews and records a plan. Mirrors the Maintenance Desk ticket flow |
| Career pathways | Three pathway cards with "skill alignment" percentages, explore relevant courses. Text states no live job listings | Alignment needs a defined skill framework |
| Shared learner progress | Empty state when sharing is off. When on: course progress and lab completion only, with an explicit "no private assessments, evidence files or AI context" note | Sharing is consent-gated and field-limited |

Roles from the map: Student has `progress`, `agent`, `careers`. Teacher has `interventions`. Parent / Mentor has `mentor` and `progress`. Institution Admin has none. Gaps: how a mentor is linked to a learner, who grants consent (the learner, a guardian, or the institution, depending on age), how consent is revoked, how long it lasts, whether a teacher sees the agent's recommendations before the learner does, and where the "demo" Taylor learner's data would come from. The "skill alignment" percentages (78, 62, 71) are fixtures and must not be reproduced.

## 3. RBAC

| Permission | Meaning |
| --- | --- |
| `progress:read:self` | A learner reads their own progress and competencies |
| `progress:read` | Staff read progress of learners in scope |
| `recommendation:read:self`, `recommendation:read` | See agent recommendations |
| `intervention:create`, `intervention:read`, `intervention:update`, `intervention:close` | Intervention Desk |
| `pathway:read`, `pathway:manage` | Career pathway definitions |
| `consent:grant:self`, `consent:revoke`, `consent:read` | Sharing consent |
| `share:read` | Read a consented learner summary |
| `agent:configure` | Enable or disable the agent and rules for a tenant |

| Role | Permissions | Scope |
| --- | --- | --- |
| Student | progress:read:self, recommendation:read:self, intervention:create (request support), consent:grant:self and revoke where age permits, pathway:read | Self |
| Teacher | progress:read, recommendation:read, intervention:* | Cohorts they teach |
| Institution Admin | agent:configure, pathway:manage, consent:read (audit only) | Tenant |
| Parent / Mentor | share:read | **Only linked learners with a live consent**, allow-listed fields |
| Learning Agent (service principal) | read progress and evaluations, **write recommendations only** | Tenant, no write to any other resource |

Invariants:

- **The agent principal has no write permission outside recommendations.** The authoriser test proves it cannot touch evaluations, credentials, enrolments or consent.
- Mentor access is the intersection of a link, a live consent and the field allow-list. If any is missing it is a deny, and the screen shows the empty state.
- A learner's refusal or revocation takes effect on the next request. There is no cached grant.
- A teacher cannot widen a consent. Only the consenting party can.
- Intervention plans are visible to the learner only if the institution policy says so (D4). They are never visible to mentors.

## 4. Data model

```
Graph (under Institution)
├─ SkillFramework → Skills          (skill ID, label, outcomeIDs mapped, version)
├─ Competencies                      (learner, skill, level, derivedFrom refs, computedAt)
├─ Recommendations                  (learner, rule ID, rule version, evidence refs, text,
│                                     state new|seen|acted|dismissed, createdBy agent)
├─ Interventions                    (learner, signal, recommendation ref, state, owner teacher,
│                                     plan, reviewedBy, closedAt)
├─ Pathways                         (title, skillWeights[], version)
├─ MentorLinks                      (mentor user, learner, relationship, state, createdBy)
└─ Consents                         (learner, mentor link, allowed fields[], grantedBy, grantedAt,
                                      expiresAt, revokedAt)

PostgreSQL: agent run log (input hash, rules fired, output), audit, outbox
```

Rules:

- **Competency is derived, never edited.** It is computed from finalised evaluations (plan 03) and evidence (plan 04) mapped through outcome IDs (plan 02). A recomputation after a correction creates a new record with the references that explain it.
- **Rules are data and versioned.** They use the shared CEL rules engine named in architecture.md. A recommendation records rule ID, rule version and the exact evidence it read, so any line on screen can be explained and reproduced.
- **Recommendation volume** is bounded: one open recommendation per rule per learner, and old ones are archived. Run logs live in PostgreSQL.
- **Consent is a first-class record,** never a boolean on the user. It names the fields allowed, who granted it, any expiry, and revocation time. Revocation keeps the record.
- **Allow-listed projection** for mentors is a server-built view. It never contains evaluations, evidence, files, agent context, or intervention notes.
- **Small-cohort and minors' data** follow the privacy rules in plan 10.

## 5. Backend

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `GET /me/progress`, `GET /me/competencies` | `progress:read:self` | Derived, with source references |
| `GET /learners/{id}/progress` | `progress:read` | Scoped by cohort |
| `GET /me/recommendations` | `recommendation:read:self` | Each item carries rule and evidence |
| `POST /interventions` | `intervention:create` | By learner request or by a teacher from a recommendation |
| `PATCH /interventions/{id}` | `intervention:update` | Record plan, assign. Teacher only |
| `POST /interventions/{id}/close` | `intervention:close` | Needs an outcome note |
| `GET /pathways` | `pathway:read` | Alignment computed from competencies. Empty if no framework |
| `POST /mentor-links` | Institution workflow | Verified link, not self-service |
| `POST /consents`, `DELETE /consents/{id}` | `consent:grant:self`, `consent:revoke` | Immediate effect, audited |
| `GET /shared/learners/{id}/summary` | `share:read` | Projection only |
| `PUT /agent/config` | `agent:configure` | Rules on or off, AI mode off by default |

The agent runs as a scheduled job and on relevant events from the outbox. It reads through the same authoriser as everyone, as its own principal.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Learning Agent | Real recommendations with rule and evidence, request support, empty state when none | Fixed "62%" and "4 lab activities" rows, "simulated rules" hint (replaced by a real "why am I seeing this" panel), "demo" wording |
| Learning progress | Real KPIs from enrolments, evaluations and sessions, competency bars from the skill framework, history by module | Fixed 78%, 86% and 92% figures. KPIs without a source module are hidden |
| Intervention Desk | Real queue with signal, rule, status, review form, plan record | Fixed Alex and Taylor rows, "Demo support plan" |
| Career pathways | Pathways and alignment from competencies and the pathway framework | Hard-coded pathways and percentages. Not shown until a framework exists (D2). No live job listings, as the prototype itself states |
| Shared learner progress | Consent state, allow-listed summary, support suggestions written by faculty | "Demo mentor access" wording and fixed suggestions. A mentor with no consent sees only the empty state |

## 7. Dependencies and out of scope

- Needs real progress, evaluations and sessions from plans 01, 03 and 04. Without them the agent has nothing to read and the screens show empty states.
- Uses the shared rules engine and the supervised-agent contract from the Facility Agent, and the Maintenance Desk ticket lifecycle, with a different domain.
- Out of scope: generative AI features, job listings or employer matching, parent messaging, behavioural or wellbeing scoring, automatic enrolment or grade changes.

## 8. Testing and gates

- **Agent authority test:** the agent principal is denied every write outside recommendations, including through crafted IDs.
- **Explainability test:** every recommendation has a rule ID, version and evidence references, and replaying the rule on the same inputs yields the same text.
- **Consent matrix:** mentor with no link, link without consent, consent without the field, expired, revoked, other tenant. Each yields a deny or the empty state.
- **Projection test:** the mentor summary contains no evaluation, evidence, file, intervention note or agent context.
- Revocation takes effect on the next request without a restart or cache expiry.
- Playwright journey: learner struggles on a skill, a recommendation appears with its rule, teacher opens and closes an intervention, learner shares a summary with a mentor and revokes it.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| I1 | Skill framework, competency derivation from real evaluations | Derived values trace to source records |
| I2 | Rule engine integration, recommendations, agent principal | Agent authority and explainability tests pass |
| I3 | Intervention Desk lifecycle | Teacher approval required, learner request works |
| I4 | Mentor links, consent, projection | Consent matrix and projection tests pass |
| I5 | Frontend for the five screens, pathways when a framework exists | Playwright journey passes |

Architecture.md's P3 exit gate applies: recommendations are explainable and never alter grades.

## 10. Decisions needed

1. **Skill framework source.** Institution-defined, platform-provided, or an external standard? Competency and pathways both depend on it. Recommendation: institution-defined mapped to course outcomes, with pathways deferred.
2. **Career pathways in the first release.** Recommendation: defer until the framework is stable. The percentages cannot be honest without it.
3. **Consent model by age.** Who grants consent for under-age learners: a guardian, the institution, the learner? This is a legal and product question and the plan makes no compliance claim.
4. **Intervention visibility** to learners and whether a learner can decline support.
5. **Mentor identity.** How parents and mentors are verified and linked, and whether they sign in through the institution identity provider.
6. **AI mode.** Keep it out of scope entirely for this release (recommended), or design the opt-in now?

## 11. Risks

- **Children's data and profiling.** Competency scoring and mentor sharing are the highest-risk surfaces. Minimum collection, consent first, and legal review before real learners are loaded.
- **Authority creep:** a recommendation that quietly becomes an action. The agent has no other write permission and the test enforces it.
- **Opaque scores:** a percentage without sources would mislead. Every figure links to its inputs or is not shown.
- **Alert fatigue** from too many recommendations. One open item per rule per learner, with a dismiss state.
