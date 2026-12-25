# Carbon LMS — Product Understanding and Proposed Architecture

> Lives in `lms-poc/docs`. Update this plan here as decisions are made.

**Date:** 21 December 2026\
**Status:** Proposed architecture for engineering review. Derived from a UI prototype, not from a requirements document or code.\
**Source:** `Carbon_LMS_Module_Wise_HTML.zip` (13 Dec 2026) in the `samudrala1905/Carbon` repository. I reviewed all 11 module pages (they share one embedded script) and the README. No PRD, API contract or backend exists for the LMS.\
**Related (in the `carbon-poc` repository, `docs/`):** `carbon_passport_high_level_design.md`, `tenant_isolation_silo_model.md`, `cybershield_design.md` (on branch `docs/utility-intelligence-cybershield`), `utility_intelligence_design.md` (same branch), `carbon_passport_implementation_roadmap.md`

## 1. What the prototype tells us

The prototype is static HTML with synthetic data and `localStorage` state. Its README says there is no API, authentication, hardware, AI, grading service or credential issuance. Roles are switchable for UI review only and are **not** an authorization model. Treat it as a UX and scope statement, not a specification.

**Product:** a multi-tenant education platform for institutions (universities, schools, training academies, corporate academies) that teaches industrial IoT and climate skills. Its distinguishing idea is that **learning is backed by real or simulated hardware evidence and ends in a verifiable credential**, mirroring how Carbon Passport ends in a verified passport.

| Prototype module | Main screens | Primary role |
| --- | --- | --- |
| Learning and course delivery | Dashboard, catalogue, my learning, course, lesson player | Student |
| Course authoring | Course studio, builder, publish and versions | Content Author |
| Assessment | Assessment builder, question bank, quiz, assignments, grading and rubric | Teacher |
| Practical labs | Projects, live lab session, evidence submission, lab bookings | Student |
| Device Cloud | Lab dashboard, inventory, device profile, provisioning, assignment, VEERA Bridge, SaurEdge gateway, telemetry explorer, diagnostics and sync | Lab Admin |
| Learning intelligence | Learning Agent, progress, Intervention Desk, career pathways, shared mentor view | Student, Teacher, Parent/Mentor |
| Skill wallet and certification | Wallet, Skill Passport, examiner workspace, evidence review, credential policies, registry, public verification | Examiner |
| Institution management | Dashboard, branding, campuses and departments, users and roles, teaching dashboard, cohorts, roster | Institution Admin |
| Platform and graph admin | Platform dashboard, tenant directory, provision institution, graph explorer, operations and jobs | Platform Admin |
| Analytics, Cyber Shield, governance | Analytics, security controls, audit trail, settings and privacy | Platform Admin |
| Access and support | Sign-in, profile, notifications, support, screen directory | All |

Eight roles: Student, Teacher, Institution Admin, Lab Admin, Examiner, Platform Admin, Content Author, Parent/Mentor. The prototype counts 59 views across the 11 modules.

## 2. Core workflows implied

1. **Learn:** enrol → lessons → knowledge check → assignment.
2. **Practise:** project → lab session on a device or simulator → capture samples → submit evidence manifest.
3. **Assess:** teacher grades against a versioned rubric, producing a finalised evaluation. Corrections create a new evaluation version.
4. **Review and credential:** an independent examiner reviews the frozen evidence. A credential policy decides eligibility. An authorised officer issues it, and it can be revoked. Issue-once key is learner + course version + policy.
5. **Verify:** a public page shows only approved summary fields plus status (issued, revoked, expired).
6. **Intervene:** the Learning Agent flags a skill gap by deterministic rules; a teacher approves any support plan. It never changes grades or eligibility.
7. **Operate:** platform admins provision institution tenants. Lab admins provision, pair and assign devices.

The credential gates in the prototype are explicit and worth preserving: grading needs submitted evidence, review needs a finalised evaluation, and issuance needs both a finalised evaluation and examiner approval.

## 3. How it relates to Carbon Passport

The LMS is a **sibling product on the same platform**, not a feature of Carbon Passport. The prototype reuses platform capabilities by name:

| LMS concept | Carbon Passport equivalent | Reuse |
| --- | --- | --- |
| Skill Passport, issue-once, revocation, public verification with minimal projection | Carbon Passport versioned issuance and public QR | Same lifecycle and gates. Candidate for a shared credential-lifecycle library. |
| Frozen evaluation and evidence manifest | Evidence and MRV frozen versions | Same pattern. Shared evidence-manifest format. |
| Examiner and independent review | Verifier workspace | Same separation of duties. |
| Tenant per institution with dedicated graph runtime | Silo tenant model | Reuse. See `tenant_isolation_silo_model.md` in carbon-poc. |
| SaurEdge gateway to MQTT to TimescaleDB, read-only | SaurEdge ingestion and telemetry | Reuse the ingestion path and the read-only rule. |
| Device trust, signed pairing, spoofed-ID rejection | CyberShield Device Trust Registry | Reuse. |
| Learning Agent (rules, human approval, no grade changes) | Facility Agent | Same supervised-agent contract and tool allowlist. |
| Intervention Desk | Maintenance Desk | Same ticket lifecycle with a different domain. |
| Audit trail, CEL-style eligibility rules | Audit and CEL rules | Reuse the rules engine. |

What is genuinely new: course and curriculum versioning, assessment and question banks, rubrics and grading, cohorts and rosters, **learner privacy** (age-appropriate access, consent for mentor sharing), lab session booking, VEERA Bridge (classroom USB/serial bridge with an offline queue), and a Learning Agent domain.

## 4. Proposed architecture

```mermaid
flowchart TD
  subgraph Clients
    W[Web app: learner, teacher, admin, examiner]
    V[Public verification page]
    B[VEERA Bridge desktop]
  end
  subgraph Edge
    G[Gateway: identity, tenant routing, quotas]
  end
  subgraph Platform services
    CAT[Catalogue and curriculum]
    LRN[Enrolment and progress]
    ASM[Assessment and grading]
    LAB[Lab sessions and evidence]
    CRD[Credential service]
    AGT[Learning Agent]
    INS[Institution and users]
    DEV[Device cloud]
    AUD[Audit and notifications]
  end
  subgraph Shared with Carbon Passport
    ING[SaurEdge MQTT ingestion]
    CS[CyberShield: device trust and agent policy]
    RULE[CEL rules engine]
  end
  subgraph Stores
    NX[(Nexus graph: etcd)]
    PG[(PostgreSQL: attempts, evaluations, outbox)]
    TS[(TimescaleDB: lab telemetry)]
    OBJ[(Object storage: files, frozen evidence)]
  end
  W --> G
  V --> G
  B -->|WebSocket, paired| DEV
  G --> CAT & LRN & ASM & LAB & CRD & AGT & INS & DEV
  DEV --> ING --> TS
  DEV --> CS
  CRD --> RULE
  CAT & LRN & INS & CRD --> NX
  ASM & LAB & AUD --> PG
  LAB --> OBJ
  CRD --> OBJ
  AGT --> NX
```

### 4.1 Services and responsibilities

| Service | Owns | Notes |
| --- | --- | --- |
| Identity and gateway | Authentication, tenant resolution, role checks, quotas | Reuse the Carbon Passport gateway. The tenant comes from the verified identity, never a client header or the role switcher. |
| Catalogue and curriculum | Courses, versions, modules, lessons, outcomes, prerequisites | Published versions are immutable. Edits create a successor draft. |
| Enrolment and progress | Enrolments, cohorts, rosters, progress and competency state | Derived from events, not edited by hand. |
| Assessment and grading | Question bank, quizzes, assignments, rubrics, attempts, evaluations | Attempts and evaluations are high-volume, transactional records, so they go in PostgreSQL. Finalised evaluations are immutable. |
| Lab sessions and evidence | Projects, bookings, lab sessions, evidence manifests | Evidence points to telemetry windows and files. Simulator data is labelled synthetic and can never be presented as live hardware data. |
| Credential service | Credential policies, eligibility evaluation, review, issue-once, revoke, public projection | The only writer of credential state. Issuance is a server-side action by a separately authorised principal. |
| Learning Agent | Deterministic rules over progress and skills, explainable recommendations | Optional per tenant. Must work with AI off. Suggests only. |
| Institution and users | Institutions, campuses, departments, users, roles, branding | White-label branding with the Saurient platform mark retained. |
| Device cloud | Device inventory, profiles, provisioning, assignment, pairing, diagnostics | Wraps the shared ingestion and CyberShield trust registry. |
| Audit and notifications | Immutable audit events, notifications, background jobs | Outbox pattern for reliable events. |

Start as **one deployable with these as internal modules** and split services only when load or privilege demands it, the same stance the Carbon Passport design takes.

### 4.2 Data and storage

The prototype's own graph screen already proposes this split, and it matches the platform:

| Store | Authoritative contents |
| --- | --- |
| Nexus graph (etcd) | Institution, campus, course, course version, outcome, rubric version, credential policy, learner, enrolment, lab session reference, skill achievement, credential version, device. Relationships and workflow references. |
| PostgreSQL | Quiz attempts, evaluations, submissions metadata, audit ledger, outbox. |
| TimescaleDB | Lab measurement streams from devices and SaurEdge. |
| Object storage | Uploaded files, frozen evidence manifests, rendered credentials. |

Rules: keep high-volume rows out of the graph; store references to frozen evidence by hash; never use a namespace alone as tenant isolation. Carbon Passport already treats etcd as unsuitable for telemetry, and the same applies here.

### 4.3 Tenancy and privacy

- **Tenancy:** one institution per tenant, following the silo model. The prototype assumes a dedicated graph runtime per institution. A pilot-isolation option for early tenants is reasonable. Validate against the cost of one runtime per small school.
- **Learner data:** learners may be children. Default to minimum collection, role-scoped access, explicit consent before any mentor or parent view, and retention policies set per institution. Regulation (for example data protection for minors) varies by region and needs legal review before launch. This document does not establish compliance.
- **Public verification:** expose only an allow-listed projection (credential ID, holder display name if consented, course, status, issue and revocation state). Never evidence, grades, or telemetry.
- **AI:** off by default for children where required. Tools are allow-listed, outputs are advisory, and a human approves any consequential action.

### 4.4 Credential lifecycle

```mermaid
stateDiagram-v2
  [*] --> Draft: eligibility met
  Draft --> InReview: evaluation finalised
  InReview --> Approved: examiner approves
  InReview --> Draft: returned
  Approved --> Issued: officer issues (issue-once key)
  Issued --> Revoked: authorised revocation
  Issued --> Superseded: corrected version issued
```

Invariants: issued versions never mutate. Corrections create successors. Revocation keeps prior records. The issue-once key makes retries idempotent. This is the same discipline as the passport flow, so build it once and parameterise it.

### 4.5 Device and lab path

1. **Classroom kit (VEERA):** board → USB/serial → **VEERA Bridge** with a local SQLite queue → WebSocket → Device cloud. Persist locally before acknowledgement. Replay is idempotent by event ID. Commands are limited to an allow-list of classroom actions.
2. **Industrial lab (SaurEdge):** meter RS485 → SaurEdge → MQTT over TLS → TimescaleDB. Read-only. Commands to industrial devices are disabled.
3. **Simulator:** for classes without hardware. Evidence is flagged synthetic and cannot satisfy a policy that requires hardware evidence.
4. Device identity, pairing and spoofed-ID rejection use the CyberShield device trust model.

## 5. Phasing

I recommend proving one vertical slice before the breadth the prototype shows.

| Phase | Scope | Exit gate |
| --- | --- | --- |
| P0 — Foundation | Tenant provisioning, identity and roles, institution and users, audit. Reuse of platform gateway and silo model. | Cross-tenant read, write, list and watch all denied. |
| P1 — Learn and assess | Catalogue and versioned courses, enrolment, lessons, quizzes, assignments, rubric grading, progress. | A learner completes a course and a teacher finalises an evaluation. |
| P2 — Practical evidence and credential | Lab sessions on simulator and one real device path, evidence manifests, examiner review, credential policy, issue-once, revoke, public verify. | One credential issued from real evidence, verified publicly, then revoked and shown revoked. |
| P3 — Intelligence and scale | Learning Agent, Intervention Desk, mentor sharing, analytics, authoring workflow, bookings, additional protocols. | Recommendations are explainable and never alter grades. |

Authoring and the full analytics suite are prototype-visible but should follow the credential slice: they are not on the critical path to the product's differentiator.

## 6. Decisions needed

1. **Repository and ownership.** Separate repo and deployable, sharing platform packages (gateway, tenancy, ingestion, credential lifecycle) as versioned modules, or a module inside this repository? I lean separate: different users, release cadence and privacy regime. Shared code should be extracted deliberately, not copied.
2. **Credential library.** Extract the issue-once, review, revoke and projection lifecycle from the passport flow into a shared package? This avoids two diverging implementations.
3. **Tenancy cost model.** Is a dedicated graph runtime per small school acceptable, or do we need a pooled tier with stronger application-level isolation?
4. **First market and regulation.** Prototype tenants include Ghana, India, Australia and UK institutions. Data protection for minors differs by region and drives hosting and consent design.
5. **Hardware scope for P2.** Which real device paths are in the first release: VEERA classroom kit, SaurEdge lab, or simulator only? The prototype's Bridge details are illustrative.
6. **Credential recognition.** The prototype marks credentials as demo and not accredited. Any accreditation or recognition claim is a separate business and legal process.
7. **Authentication.** Target is OIDC with MFA for privileged roles. Confirm the identity provider and how learners under an institution authenticate.

## 7. Risks

- **Scope.** 59 views is broad. Without a thin slice the team risks a shallow imitation of each module.
- **Prototype fidelity.** Every number, status and flow in the prototype is synthetic. Do not infer requirements from fixtures such as "100 learners" or "98% quality".
- **Duplicate platforms.** Building credential, evidence and tenancy twice would double the security surface. Share them.
- **Child safety.** Mentor sharing, AI use and public verification are the highest-risk surfaces and need review before any real learner data enters the system.
- **Hardware in classrooms.** Devices commanded from a browser need strict allow-lists. The prototype itself warns never to actuate industrial equipment from a classroom UI.

## 8. Not covered

No cost, staffing or timeline estimates. No detailed API or schema design. No legal, accessibility or accreditation analysis. These need a product owner brief for the LMS, which does not exist in the repository.
