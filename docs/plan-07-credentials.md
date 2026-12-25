# Carbon LMS — Plan 07: Skill Wallet and Certification

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The seven screens of `07_credentials.html`: Skill Wallet, Skill Passport, Examiner workspace, Evidence review, Credential policies, Credential registry, Public verification.\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (M0 to M2), [plan-03-assessment.md](plan-03-assessment.md) (finalised evaluations), [plan-04-practical-labs.md](plan-04-practical-labs.md) (frozen evidence manifests, provenance), architecture.md sections 3 and 4.4.

This module is the product's differentiator and its highest integrity risk. It is the vertical slice that architecture.md's P2 exit gate describes: *one credential issued from real evidence, verified publicly, then revoked and shown revoked.*

## 1. Ground rules

Same as phase-1. Module-specific:

1. **The credential service is the only writer of credential state.** No other module can create, change or revoke a credential.
2. **Issued versions never mutate.** Corrections create successors. Revocation keeps prior records.
3. **The public verification page is its own security boundary,** unauthenticated, rate limited, and projection-only.
4. **Lifecycle code is shared with Carbon Passport,** not copied (architecture decision 2). This plan specifies the library contract.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Skill Wallet | Skill cards (Demonstrated or Developing) with evidence note and progress, credential records with status | A learner sees their skills and credentials |
| Skill Passport | Printable passport, evidence lineage (course version, project version, lab evidence, evaluation, credential), lifecycle (draft, review, issue or revoke) | Every skill traces back to its source |
| Examiner workspace | Assigned engagements, reviewed count, ready-for-issue count, review queue | Reviews are assigned, not browsed |
| Evidence review | Dossier: lab manifest, finalised evaluation, source provenance (*synthetic simulator*), examiner notes, approve. Boundaries: assigned engagement, **read-only** source records, corrections create a new evaluation version | **Gate: approval needs a finalised evaluation** |
| Credential policies | Versioned eligibility: minimum theory score, minimum practical score, evidence requirement, issuance authority (*assigned credential officer*), CEL-style rule `evaluation.finalised && examiner.approved && evidence.complete`. Governance: independent examiner, **issue-once key = learner + course version + policy**, revocation preserves records, minimal public projection | The rule engine decides eligibility |
| Credential registry | Records with status (Pending, Ready, Issued, Revoked), Issue and Revoke controls. Note: *production issuance requires a separately authorised server-side principal* | **Gates:** issuance needs finalised evaluation and examiner approval. A second issue is a no-op. Revoke needs an issued credential |
| Public verification | Token field, result (invalid, revoked, issued, not issued), privacy note | Result carries status only |

Role map: Student has `wallet`, `passport`. Examiner has `examiner`, `review`, `credentials`, `passport`, `verify`. Institution Admin has `credentialrules` and `credentials`. Gaps: **the "assigned credential officer" is not one of the eight roles**, the Examiner is given the registry (and so the issue button) in the map, which collides with "separately authorised principal", expiry and renewal are not drawn, there is no model of what a rejected review does, and the verification token in the prototype is a fixed readable string. A guessable sequential token would be an enumeration hole.

## 3. RBAC

| Permission | Meaning |
| --- | --- |
| `policy:read`, `policy:draft`, `policy:publish` | Credential policies |
| `review:read`, `review:decide` | Examiner work |
| `engagement:assign` | Assign evidence to an examiner |
| `credential:read:self` | A learner sees their own wallet and credentials |
| `credential:read` | Registry view |
| `credential:issue` | Issue an eligible, approved credential |
| `credential:revoke` | Revoke an issued credential |
| `credential:supersede` | Issue a corrected successor |

| Role | Permissions | Scope |
| --- | --- | --- |
| Student | credential:read:self | Self |
| Examiner | review:read, review:decide | **Assigned engagements only** |
| **Credential Officer** (new role, D1) | credential:read, issue, revoke, supersede | Tenant, by named course scope |
| Institution Admin | policy:draft, policy:publish, engagement:assign, credential:read | Tenant. **No issue** |
| Teacher | none. They grade, they do not review or issue | n/a |
| Platform Admin | none on a tenant's credentials | n/a |
| Anyone, unauthenticated | verify by token | Projection only |

Separation of duties, enforced in the authoriser and tested:

- The **grader** of an evaluation cannot be its **examiner**.
- The **examiner** who approved a credential cannot **issue** it.
- The **policy author** cannot approve their own policy for use on a credential they would also issue (tenant-configurable waiver, audited).
- Issuance, revocation and supersession require MFA, as privileged actions.

## 4. Data model

```
Graph (under Institution)
├─ CredentialPolicies → PolicyVersions   (thresholds, evidence requirement, provenance
│                                          requirement hardware|any, rule expression, state)
├─ Engagements                           (evaluation ref, evidence manifest ref, examiner,
│                                          state assigned|decided, decision approve|return, notes)
└─ Credentials → CredentialVersions      (learner, course version, policy version, issueKey,
                                           state draft|in_review|approved|issued|revoked|superseded,
                                           evaluationHash, manifestHash, issuedBy, issuedAt,
                                           expiresAt, revokedAt, revocationReason, supersedes)

Object storage:  rendered credential (signed document), frozen copy of the dossier by hash
PostgreSQL:      audit, outbox, public verification access log
Public store:    a separate, read-only projection table or cache, keyed by an unguessable token
```

Rules:

- **State machine** is the one in architecture.md 4.4: `draft → in_review → approved → issued → revoked | superseded`, with `in_review → draft` on return.
- **Issue-once key** is learner + course version + policy version, stored with a uniqueness constraint. A retried issue returns the existing credential, never a second.
- **Frozen inputs:** a credential records the hashes of the finalised evaluation and the evidence manifest. The examiner reviews exactly those. If the evaluation is later corrected, the credential is not changed. A correction can trigger a supersession decision by a human.
- **Provenance enforcement:** policies that require hardware evidence reject manifests containing synthetic lines (plan 04). Credentials from simulator-only evidence carry a visible *simulator* marking, or are blocked, per policy (D3).
- **Public projection** is allow-listed: credential ID, holder display name if the learner consented, course title and version, status (issued, revoked, expired, superseded), issue and revocation dates, issuing institution. Never evidence, grades, evaluation detail, telemetry or learner contact data.
- **Verification token is unguessable** (random, 128 bits or more) and separate from the human-readable credential number. The projection is written when state changes, so verification never queries the graph or the tenant's data.
- **Signing:** credential documents are signed with a platform-managed key. Verification checks signature and status. Key rotation and revocation of keys are in the runbook.

## 5. Backend

A `credentials` module, with the lifecycle in a package designed to be lifted into the shared library with Carbon Passport.

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `GET /me/skills`, `GET /me/credentials` | `credential:read:self` | Skills derive from finalised evaluations. Nothing editable |
| `POST /policies`, `POST .../publish` | `policy:draft`, `policy:publish` | New version on change. In-flight credentials keep their version |
| `POST /engagements` | `engagement:assign` | Checks the examiner is not the grader |
| `GET /engagements` | `review:read` | Own assignments only |
| `GET /engagements/{id}/dossier` | `review:read` | Read-only frozen view |
| `POST /engagements/{id}/decision` | `review:decide` | Approve or return, with notes |
| `POST /credentials/{id}/issue` | `credential:issue` | Checks the rule engine, approval, SoD. Idempotent by issue key. Signs and writes the projection |
| `POST /credentials/{id}/revoke` | `credential:revoke` | Reason required. Updates the projection immediately |
| `POST /credentials/{id}/supersede` | `credential:supersede` | Successor version, earlier one marked superseded |
| `GET /public/verify/{token}` | none | Rate limited, cached, constant-shape responses, no tenant data access |

Eligibility is evaluated server-side by the shared rules engine over the frozen inputs. The client never submits an eligibility flag. Every transition writes an audit event with actor, state, hashes and policy version.

**Public endpoint hardening:** a distinct deployment surface or route group with its own rate limits, no authentication cookies, identical response time and shape for unknown and invalid tokens, and no enumeration through errors.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Skill Wallet | Skills derived from finalised evaluations, level, linked evidence, credentials with status | Fixed skill list and percentages, "Sample preview" status, "approved demo" evidence text |
| Skill Passport | Real lineage (course version, project version, manifest, evaluation, credential) with hashes, print or PDF of the signed document | Hard-coded lineage and "Demo" labels |
| Examiner workspace | Assigned engagements and counts from real records | Fixed "Demo engagement", Alex row |
| Evidence review | Real dossier read-only, provenance shown per line, decision with notes | The "Source: Synthetic simulator" constant. Provenance is read from the manifest |
| Credential policies | Versioned policy form, real rule preview and validation, publish, version history | "Policy draft preview saved; gates unchanged" toast |
| Credential registry | Real records, status, issue and revoke gated by role and state, MFA step-up | "Issue demo credential" button wording and hard-coded row |
| Public verification | Token entry and QR, projection result with status, accessible and print friendly | Readable fixed token, "demo" and "local demonstration" copy |

## 7. Dependencies and out of scope

- Needs plans 03 and 04 for finalised evaluations and frozen manifests. Needs phase-1 M2 and MFA from phase-1 M6.
- The shared credential library is extracted with the Carbon Passport team (D2).
- Out of scope: accreditation or recognition claims (the prototype marks credentials as demo and not accredited, and any accreditation is a separate business and legal process), blockchain anchoring, wallet apps, open badge export (a later option), employer verification portals.

## 8. Testing and gates

- **State machine tests** for every legal and illegal transition, including editing an issued version through any endpoint.
- **Issue-once test:** concurrent and repeated issue requests yield exactly one credential.
- **SoD tests:** grader as examiner, examiner as issuer, and policy self-approval, each denied.
- **Frozen input test:** correcting an evaluation after approval does not alter the credential and flags it for a human decision.
- **Projection test:** the public response never contains evidence, grades, telemetry or contact data. A schema allow-list test fails if a field is added without review.
- **Enumeration test:** unknown, malformed and revoked tokens are indistinguishable by timing and shape where they should be. Rate limit trips.
- **Revocation test:** a revoked credential shows revoked on the public page immediately.
- **Playwright journey:** the P2 exit gate. Real evidence, teacher finalises, examiner approves, officer issues, public page verifies, officer revokes, public page shows revoked.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| C1 | Policy versions, rule engine integration, eligibility evaluation | Policy changes never affect in-flight credentials |
| C2 | Engagements, dossier, examiner decisions, SoD | SoD tests pass |
| C3 | Credential lifecycle, issue-once, signing, supersede, revoke | State machine and issue-once tests pass |
| C4 | Public projection and verification endpoint | Projection and enumeration tests pass |
| C5 | Frontend for the seven screens | Playwright P2 journey passes |
| C6 | Extraction of the lifecycle into the shared library | Both products pass the same lifecycle test suite |

## 10. Decisions needed

1. **Credential Officer role.** Add it as a ninth role (recommended), or give issuance to Institution Admin with a separate binding?
2. **Shared library.** Extract now (recommended, architecture decision 2) or build here first and extract later?
3. **Simulator-only evidence.** Block issuance, or issue with a visible *simulator* marking? Recommendation: policy-driven, default block for any credential presented as hardware-backed.
4. **Credential format.** A signed platform document (assumed), or a W3C Verifiable Credential or Open Badges profile? Recommendation: sign a documented schema now, with a mapping to a standard later.
5. **Expiry and renewal.** Do credentials expire, and what is the renewal path?
6. **Holder name on the public page.** Opt-in by the learner, and by a guardian for minors. Needs a consent design.
7. **Signing key custody.** Platform-wide key or per-tenant keys, and where they live.

## 11. Risks

- **Credential integrity** is the product. Any path that edits an issued version, issues without review, or reads a stale evaluation defeats it. The state machine and frozen hashes are tested first.
- **Public endpoint abuse:** enumeration, scraping, and denial of service. Separate surface, unguessable tokens, rate limits.
- **Minors' data on a public page.** Display name is opt-in only, and nothing else about the learner is shown.
- **Divergent lifecycle implementations** between Carbon Passport and this product would double the security surface. The shared library and shared test suite are the control.
- **Overclaiming:** a "verified" badge on simulator-only evidence would mislead employers. Provenance travels with the credential.
