# Carbon LMS — Plan 10: Analytics, Cyber Shield and Governance

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The four screens of `10_governance.html`: Analytics & reports, Cyber Shield, Audit trail, Settings & privacy.\
**Builds on:** [plan-01-learning.md](plan-01-learning.md) (M0 to M2; its audit decision D1 puts the ledger in PostgreSQL), architecture.md sections 3 and 4.3, and the shared CyberShield capability of Carbon Passport.

**Source note:** `cybershield_design.md` in `carbon-poc` exists only on the branch `docs/utility-intelligence-cybershield`, which I could not read from the local checkout. This plan relies on architecture.md and the prototype for Cyber Shield and states where the carbon-poc design should be reconciled (D5).

## 1. Ground rules

Same as plan 01, with three module-specific rules:

1. **The audit ledger is append-only and tamper-evident,** written by the platform, never by feature code editing a table.
2. **Analytics are derived from real records and protected against disclosing individuals,** particularly children.
3. **Cyber Shield shows measured state and tested controls,** not a checklist of intentions. A control labelled *Target control* is not shown as active.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Analytics & reports | Learners, completion, assessment average, lab utilisation KPIs, learning trend, outcome attainment (theory, practical, evidence, assessment), course report, CSV export | Aggregates over learning records |
| Cyber Shield | Six control cards (tenant isolation, identity and MFA, device trust, learner privacy, credential integrity, AI tool boundaries), each tagged *Target control*, plus a **security acceptance table**: reject cross-tenant reads, writes, lists and watches; reject spoofed IDs and duplicate events; no silent grade mutation; minimal public projection | The acceptance table is a set of test gates |
| Audit trail | Event, actor, object, result. Events: `course.published`, `device.assigned`, `lab.session.submitted`, `evaluation.finalised`, `credential.issued`. Export CSV | A uniform event vocabulary `object.action` |
| Settings & privacy | Feature flags (optional AI recommendations, mentor sharing), data governance (retention policy, public credential fields, child learner access mode, authentication target OIDC with MFA). Hint: *consent, access and retention must be enforced server-side* | Settings gate sensitive features per institution |

Role map: Institution Admin has `analytics`, `audit`, `settings`. Teacher has `analytics`. Platform Admin has `security`, `audit`, `settings`. Lab Admin and Examiner have `audit`. Gaps: **audit scope** (a Lab Admin and an Examiner both see "audit" but should see different things), who owns which settings (institution or platform), how long audit is kept, whether audit can be altered or deleted, minimum group sizes for analytics, and what "Child learner access" mode actually changes.

## 3. RBAC

| Permission | Meaning |
| --- | --- |
| `analytics:read` | Aggregate analytics for a scope |
| `analytics:export` | Export aggregates |
| `audit:read:self` | See the audit of one's own actions |
| `audit:read:scope` | Audit events for objects in one's scope (for example devices for a Lab Admin) |
| `audit:read` | Full tenant audit. Tenant chain only, never the platform chain |
| `platform:audit:read` | Platform chain (plan 09). Held by platform principals only. Platform principals have no tenant audit |
| `audit:export` | Export audit |
| `settings:read`, `settings:edit` | Institution settings |
| `security:read` | Security state for a tenant (institution view) |
| `platform:security:read` | Cross-tenant security metadata (plan 09) |

| Role | Permissions | Scope |
| --- | --- | --- |
| Institution Admin | analytics:read, analytics:export, audit:read, audit:export, settings:read, settings:edit, security:read | Tenant |
| Teacher | analytics:read | Cohorts they teach, aggregates only |
| Lab Admin | audit:read:scope | Device and booking events in their labs |
| Examiner | audit:read:scope | Events for assigned engagements |
| Student, Parent, Content Author | audit:read:self | Own actions |
| Platform roles | platform:security:read, platform audit (plan 09). **No tenant audit** | Platform |

Invariants:

- **Nobody can write, edit or delete audit events,** including administrators. There is no such endpoint, and the database role used by the application has insert and select only on the ledger.
- Reading the audit is itself audited.
- Settings that weaken privacy (turning on AI, enabling mentor sharing, loosening child mode) require `settings:edit` and are recorded with before and after values. Some settings are **platform-floored**: a tenant cannot go below the platform minimum, such as AI being off by default for child learners (D3).
- Analytics scoping follows the same cohort and tenant rules as plan 08. A teacher never sees a cohort they do not teach.

## 4. Data model and storage

```
PostgreSQL (authoritative)
├─ audit_events   (id, tenant, seq, occurred_at, actor_type user|service|device|system, actor_id,
│                   action "object.verb", object_type, object_id, object_version,
│                   result success|denied|error, reason code, request_id, source ip class,
│                   prev_hash, hash)
├─ audit_checkpoints (tenant, seq range, merkle or chain root, signed, anchored_at)
├─ outbox             (shared with plan 01)
└─ analytics rollups  (tenant, scope, metric, period, value, n, computed_at)

Graph (under Institution)
├─ Settings → SettingVersions  (key, value, setBy, setAt, floor ref)
└─ SecurityState               (control key, last test result ref, last passed at)
```

Rules:

- **Event schema is fixed and versioned.** Names follow the prototype's `object.action` pattern. Events carry **identifiers, not personal data**: no names, no email addresses, no free text from learners, no evidence content. A name is resolved at read time from the current directory, so erasure of a user (plan 08) does not require editing the ledger.
- **Tamper evidence (checkpoints deferred in the plan 01 slice):** each event stores the hash of its predecessor per tenant, and periodic signed checkpoints are written outside the application's reach (separate store or account). A verification job recomputes chains and raises a security event on mismatch.
- **Every module emits events through one audit service** using **intent before change**: the intent event commits before the first write to the graph and an outcome event, linked by operation ID, follows. A graph write and a PostgreSQL write cannot share a transaction, so a change cannot happen without its intent, and a crash leaves an unresolved intent that is flagged, never a silent gap. This replaces the earlier "same transaction" wording. If the intent cannot be committed the request fails with 503. A CI check lists required events per state-changing endpoint.
- **Retention:** audit is kept for a platform-set minimum and a tenant-set maximum, and expiry is by partition drop, not row delete. Legal holds suspend expiry.
- **Analytics** are computed from records into rollups with a sample size `n`, on a schedule and on demand for small scopes. Every figure carries `computed_at` and its definition.
- **Privacy thresholds:** a metric over fewer than *k* learners (default 10, set by platform) is suppressed or merged up a level, and differences between overlapping scopes are checked so small cells cannot be recovered by subtraction. Exports obey the same rule.
- **Security state** records the last run and result of each real control test (tenant isolation suite, device spoofing test, grade-immutability test, projection test), fed from CI or scheduled jobs. A card shows *Passing*, *Failing*, or *Not yet tested* with a date, never an aspiration.

## 5. Backend

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `GET /audit/events?object=&actor=&action=&from=&to=` | `audit:read`, `audit:read:scope`, `audit:read:self` | Server applies the scope, cursor pagination |
| `GET /audit/events/{id}/verify` | `audit:read` | Chain verification result |
| `POST /audit/exports` | `audit:export` | Asynchronous, audited, rate limited, signed file with manifest hash |
| `GET /analytics/overview`, `/courses`, `/outcomes`, `/labs` | `analytics:read` | Scoped, threshold-protected |
| `POST /analytics/exports` | `analytics:export` | Same protections |
| `GET /settings`, `PUT /settings/{key}` | `settings:read`, `settings:edit` | Validates against floors. Records a version |
| `GET /security/state` | `security:read` | Control results and dates |

Settings are consumed by other modules through one server-side check (for example, "is mentor sharing enabled for this tenant"), and the UI flag is never the control. This is what the prototype's hint requires.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Analytics & reports | Real aggregates with definition, sample size and freshness, suppressed cells marked, export if permitted | Fixed 100 learners, 72%, 81%, 64%, "Synthetic" and "Illustrative" tags. Metrics with no source module are hidden. Scope selector limited to what the role may see |
| Cyber Shield | Per-control state from real tests and dates, linked to the acceptance gate, failing controls first | Six "Target control" cards presented as features. The static acceptance table becomes live results |
| Audit trail | Real events with resolved actor and object names, filters, verification badge, export | Fixed five rows and "demo" actors |
| Settings & privacy | Real settings with floors explained, change history, confirmation for privacy-weakening changes | "demo preference" toggles that only changed a local flag. Authentication target shown as configured state, not a choice |

## 7. Dependencies and out of scope

- Needs plan 01 M2 (audit foundation), every other module's events, real learning records for analytics, plan 08 for scopes, plan 09 for the platform audit and security metadata.
- Out of scope: SIEM integration, anomaly detection, predictive analytics, individual learner analytics (plan 06), customer-facing compliance reports, and any statement of regulatory compliance.

## 8. Testing and gates

- **Immutability:** the application database role cannot update or delete ledger rows. A test attempts both.
- **Chain tests:** tampering with an event or removing one is detected by verification and by a checkpoint comparison.
- **Crash boundaries:** a failure before the intent refuses the change with 503 and nothing changes. A failure after the intent or after the change leaves an unresolved intent that is flagged. A multi-write operation records a `partial` outcome. Concurrent first appends to a new chain keep a contiguous, verifiable sequence.
- **Coverage check in CI:** every state-changing route declares its audit event, and the route-permission test from plan 01 is extended to check it.
- **No-PII test:** event payloads are checked against a schema allow-list. Names, emails and free text are rejected.
- **Scope tests:** Lab Admin sees device events only, Examiner sees assigned engagements only, other tenants never.
- **Threshold tests:** small cohorts are suppressed, and a differencing attack across two scopes is blocked.
- **Settings tests:** floor enforcement, and that disabling a feature actually stops the server behaviour.
- Playwright journey: a privileged action appears in the audit with the right actor, an admin exports it, tampering with a test copy fails verification.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| G1 | Audit service, schema, hash chaining, read scopes. Foundation slice delivered under plan 01 (`features/plan1-audit-openapi`); checkpoints remain here | Immutability, chain and crash-boundary tests pass |
| G2 | Event coverage across existing modules, CI check | Every state-changing route emits its event |
| G3 | Settings service with versions, floors and server-side enforcement | Settings tests pass |
| G4 | Analytics rollups with thresholds and exports | Threshold and differencing tests pass |
| G5 | Security state from real control tests | Cards reflect test results with dates |
| G6 | Frontend for the four screens | Playwright journey passes |

## 10. Decisions needed

1. **Audit store.** **Decided:** PostgreSQL ledger with an append-only runtime role (plan 01 D1).
2. **Checkpoint custody.** Where signed checkpoints live so the application cannot rewrite them.
3. **Privacy floors.** Which settings the platform fixes for every tenant (AI off by default for children, public fields minimum, threshold *k*)? Needs legal and product review. The plan makes no compliance claim.
4. **Retention periods** for audit and analytics rollups, and legal-hold handling.
5. **Cyber Shield reconciliation** with the carbon-poc CyberShield design (the unread branch), and whether one implementation serves both products.
6. **Analytics freshness:** scheduled rollups (recommended) versus live queries, and acceptable lag.

## 11. Risks

- **Audit gaps** are silent: an endpoint without an event looks like an ordinary change. The CI coverage check addresses this.
- **Personal data in the ledger** would make it impossible to honour erasure. Identifiers only.
- **Small-cell disclosure** of learners in small cohorts, particularly children. Thresholds and differencing checks are required before any analytics ship.
- **A dashboard that reassures without evidence.** Cards without a recent test result must read *Not yet tested*.
- **Ledger growth** is unbounded. Partitioning by time and tenant is part of the design from G1.
