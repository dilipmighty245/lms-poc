# Carbon LMS — Plan 09: Platform and Graph Administration

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The five screens of `09_platform.html`: Platform dashboard, Tenant directory, Provision institution, Graph explorer, Operations & jobs.\
**Builds on:** [plan-01-learning.md](plan-01-learning.md) (M0 to M2; M1 introduces bootstrap and a minimal tenant provisioning flow, which this plan extends to the full lifecycle), architecture.md section 4.3, and `tenant_isolation_silo_model.md` in the `carbon-poc` repository.

## 1. Ground rules

Same as plan 01. This module operates **above** the tenants, which makes it the most dangerous surface in the product: a mistake here is cross-tenant. Two rules drive the design:

1. **Platform principals are separate from tenant principals.** A platform role never grants access to a tenant's learner data.
2. **Everything platform-level is metadata and control, not content.** No screen in this module shows learners, grades, evidence or telemetry.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Platform dashboard | Tenant count, graph runtime count, system state, policy checks, tenant list, an architecture flow (identity, routing, tenant graph, stores) | The dashboard says outright that system state is *Demo, not live health* |
| Tenant directory | Institution, region, graph runtime (*private target runtime* or *not provisioned*), status | One graph runtime per tenant is the stated target |
| Provision institution | Name, region (India, Ghana, Australia, UK), tenant slug, deployment (*dedicated graph runtime* or *pilot isolation test*). Stages: requested, identity, graph and stores, policy check, active. *Creates a desired-state record* | Provisioning is a staged, asynchronous workflow |
| Graph explorer | Inventory, configuration and runtime node types, an evidence traversal across graph, PostgreSQL and graph again, a sample query for one learner, and storage boundaries per store. Marked *proposed shape only, not a generated Nexus API* | Shows ownership and topology, but the sample query reads a learner |
| Operations & jobs | Outbox jobs, reconciliation, backups, job monitor (graph reconcile, evidence render, credential issue, backup restore test) | Background work and restore testing are visible operational duties |

Role map: Platform Admin has `platform`, `tenants`, `tenantcreate`, `graph`, `security`, `operations`, `audit`, `settings`, `profile`. Gaps: no separation between platform operators (provisioning, support, security), no break-glass or support-access model, no suspension, offboarding or deletion, no region-to-placement rules beyond a dropdown, and the Graph explorer's sample query (`learner(id: "ST-001")`) would let a platform operator read a learner if built literally. The prototype's tenant names and counts are fixtures.

## 3. RBAC

Platform permissions live in a separate namespace from tenant permissions and are checked against platform principals only.

| Permission | Meaning |
| --- | --- |
| `tenant:read` | List and view tenant metadata |
| `tenant:provision` | Create a tenant |
| `tenant:suspend`, `tenant:reactivate` | Reversible control |
| `tenant:offboard` | Start export and deletion workflow |
| `tenant:support:request`, `tenant:support:grant` | Time-boxed support access (see below) |
| `topology:read` | Graph explorer, metadata only |
| `ops:read`, `ops:retry` | Jobs, queues, backups |
| `platform:settings` | Platform configuration |
| `platform:audit:read` | Platform audit trail |

| Platform role | Permissions |
| --- | --- |
| Platform Operator | tenant:read, provision, suspend, reactivate, ops:read, ops:retry, topology:read |
| Platform Security | platform:audit:read, tenant:suspend, tenant:support:grant |
| Platform Owner | platform:settings, tenant:offboard, role management for platform principals |

The prototype has a single "Platform Admin". The plan splits it (D1), so that provisioning, security approval and destructive actions are different people.

Invariants:

- **No tenant data by default.** There is no platform permission that reads a learner, evaluation, evidence or telemetry record.
- **Support access** is an explicit grant: a named platform user, a named tenant, a stated reason, a short expiry (hours), scoped to named permissions, approved by a different platform principal **and** notified to that tenant's Institution Admin. Every action under a grant is audited in the tenant's own audit trail.
- **Destructive actions need two people** (request and approval) and, for offboarding, a retention hold period.
- Platform sign-in uses MFA and a separate identity pool from tenant users.
- A platform principal cannot be a tenant user in the same tenant while holding platform roles, avoiding hidden privilege mixing.

## 4. Data model

```
Graph (under Platform, not under any tenant)
├─ Platform                  (settings, key references, policy versions)
├─ PlatformUsers / Roles / Bindings
├─ Tenants                   (tenantID, slug, name, region, tier shared|silo, state, createdBy,
│                              runtimeRef, storesRef[], retention policy ref, billing ref optional)
│  └─ ProvisioningRuns       (stage, status, step results, startedAt, error, idempotency key)
├─ SupportGrants             (platform user, tenant, reason, permissions, approvedBy, expiresAt, revokedAt)
└─ PolicyChecks              (check key, version, result per tenant, at)

PostgreSQL:  platform audit ledger, outbox, job records and results, restore-test records
```

Tenant states: `requested → provisioning → active ⇄ suspended → offboarding → deleted`, with `provisioning → failed` recoverable by retry.

Rules:

- **The tenant record is the single source of routing.** The gateway resolves a verified identity to a tenant through it. There is no header or query override (plan 01).
- **Provisioning is an idempotent, resumable workflow.** Each stage records its result, so a retry after a failure resumes and never duplicates. The run is keyed by an idempotency key supplied by the caller.
- **Region is a placement constraint,** not a label. It binds the tenant's stores and backups to a region, and changing it is a migration, not an edit. Slug is immutable (plan 08).
- **Tiers (D2):** `shared` (one graph with application-level scoping, per plan 01 D6) or `silo` (dedicated graph runtime and stores, per the silo model). The tenant-scoped repository from plan 01 makes both possible, and the tier is recorded per tenant.
- **Offboarding** produces a tenant export, holds data for the retention period, then deletes across graph, PostgreSQL (operational data), TimescaleDB, object storage, secrets and backups. **The tenant's audit chain is the exception:** it is retained, not cascaded, for the audit retention period or a legal hold, and the deletion itself is recorded on the platform chain using the opaque tenant ID. Only the directory mapping is removed. (Decided with the plan 01 audit slice, 27 December 2026.) Each store reports completion. Credentials already issued keep a verifiable minimal public record only if policy says so (plan 07, D5).

## 5. Backend

A `platformadmin` module, served on a **separate listener and route group** from tenant APIs, so network policy can restrict it to operators.

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `GET /platform/tenants`, `/{id}` | `tenant:read` | Metadata only |
| `POST /platform/tenants` | `tenant:provision` | Idempotency key. Starts the run, returns the run ID |
| `GET /platform/tenants/{id}/runs` | `tenant:read` | Stage-by-stage status |
| `POST .../runs/{id}/retry` | `ops:retry` | Resumes at the failed stage |
| `POST /platform/tenants/{id}/suspend`, `/reactivate` | `tenant:suspend`, `tenant:reactivate` | Suspension revokes sessions and stops ingestion. Data intact |
| `POST .../offboard` | `tenant:offboard` | Two-person approval, hold period |
| `POST /platform/support-grants`, `/{id}/approve`, `/{id}/revoke` | `tenant:support:*` | Different approver, tenant notified |
| `GET /platform/topology` | `topology:read` | Node *types*, counts and store ownership. Never records |
| `GET /platform/jobs`, `/backups` | `ops:read` | Queue depth, failures, last restore test |
| `GET /platform/audit` | `platform:audit:read` | Platform ledger. In the first slice this is served by `GET /audit/events` (plan 10), which selects the platform chain for platform principals and the tenant chain for tenant principals |

**Graph explorer is redesigned as a topology and schema viewer.** It shows the datamodel (node types, relationships, which store owns what) and per-tenant *counts*, from the generated Nexus datamodel and metrics. It has no query box and no record browser. The prototype's sample learner query is dropped. Any future record-level inspection goes through a support grant.

Provisioning stages map to the prototype's flow: requested, identity (create the first Institution Admin invitation), graph and stores (create tenant node, system roles, store schemas, secrets), policy check (isolation tests run against the new tenant), active. A tenant is not `active` until its isolation check passes.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Platform dashboard | Real counts, real health from monitoring, run failures, restore-test age | "Demo tenants", "Target topology", "Demo" system state, fixed tenant names |
| Tenant directory | Real tenants, region, tier, state, last provisioning run | The fixed four rows and "Private target runtime" labels |
| Provision institution | Validated form, run progress with stage results, retry, error detail | "Create demo request", "No cloud resources" warning, fixed region list (comes from supported placements) |
| Graph explorer | Datamodel schema, relationship map, store ownership, per-tenant counts | Sample ID inventory, the example query with a learner ID, "illustrative" copy |
| Operations & jobs | Real queues, failures with retry, backup and restore-test status | Fixed job rows, "Synthetic queue" |

Destructive actions show the second approver required, the retention hold and the exact stores to be deleted.

## 7. Dependencies and out of scope

- Needs plan 01 M1 and M2, plan 08 (slug rules, first admin invitation), plan 10 (audit service, security state) and the platform audit ledger.
- Cloud and Kubernetes provisioning for silo tenants depends on the carbon-poc silo work and is a separate engineering effort. This plan defines the contract: a tenant record in, a runtime reference out.
- Out of scope: billing and metering, marketplace, cross-tenant analytics, support ticketing, status page, and any platform operator access to tenant content.

## 8. Testing and gates

- **Cross-tenant suite (plan 01 gate), rerun here:** read, write, list and watch denied across tenants, including through platform endpoints.
- **No-content test:** no platform endpoint or response contains a learner, evaluation, evidence or telemetry record, checked by schema allow-list.
- **Support grant tests:** no grant, expired, revoked, wrong tenant, self-approval, each denied. Actions under a valid grant appear in the tenant's audit.
- **Provisioning chaos tests:** kill the run at every stage, resume, and end with exactly one tenant and no orphaned resources. Duplicate idempotency keys return the same run.
- **Suspension test:** sessions, tokens, ingestion and public verification (per policy) behave as specified after suspend and reactivate.
- **Offboarding test:** after deletion, every store reports empty for the tenant, including backups per policy.
- **Restore test:** a scheduled, recorded restore drill. The dashboard shows its age.
- Playwright journey: operator provisions a tenant, the first admin signs in, operator suspends it, the admin is locked out, operator reactivates it.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| P1 | Platform principals, roles, separate listener, platform audit | Platform principals cannot reach tenant APIs and vice versa |
| P2 | Tenant lifecycle and the provisioning workflow with isolation check | Chaos and idempotency tests pass |
| P3 | Suspend, reactivate, offboarding with two-person approval | Suspension and offboarding tests pass |
| P4 | Support grants | Support grant tests pass |
| P5 | Topology viewer, operations and jobs views, frontend for the five screens | Playwright journey passes |

## 10. Decisions needed

1. **Split platform roles** into operator, security and owner (recommended), or keep one Platform Admin for the first release with two-person approval on destructive actions?
2. **Tenancy tier for the first release:** shared graph with application scoping (cheaper, assumed in plan 01) or silo runtime (the prototype's stated target). Both are modelled, which one is built first?
3. **Regions and residency.** Which regions are supported at launch and what does each bind (stores, backups, support access location)?
4. **Support access policy:** maximum duration, who may approve, whether tenant admin consent is required (recommended) or only notification.
5. **Offboarding retention period** and deletion confirmation across backups. Needs legal review.
6. **Where the platform listener runs:** separate network, VPN only, or identity-aware proxy.

## 11. Risks

- **Cross-tenant leakage through a platform tool.** The no-content rule, separate listener and schema allow-list tests are the controls.
- **Standing privileged access** (a platform admin who can read anything) is exactly what the prototype's single role invites. Time-boxed grants replace it.
- **Half-provisioned tenants** from a failed run could be reachable or leak resources. Tenants are not `active` until the isolation check passes.
- **Deletion mistakes** are irreversible. Two-person approval, a hold period and per-store confirmation reduce the risk.
- **Cost** of silo runtimes for small institutions (plan 01 D6), which affects the whole tier decision.
