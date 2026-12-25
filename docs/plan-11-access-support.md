# Carbon LMS — Plan 11: Access, Profile and Support

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The five screens of `11_access_support.html`: Sign in, My profile, Notifications, Help & support, All screens directory.\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (M0 to M2). **Sign-in and authentication are already specified there** (argon2id, short-lived asymmetric tokens, refresh cookie, MFA for admins, `GET /me`) and are not redone here. This plan covers what surrounds them: account self-service, recovery, notifications, support, and navigation.

## 1. Ground rules

Same as phase-1. Specific to this module: these are the surfaces every user touches, including children, and the account-recovery and notification paths are the usual routes for account takeover and data leaks. Security of the recovery flow matters as much as the sign-in itself.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Sign in | Institution (read-only), workspace (role) selector, enter. *Not a secure sign-in service* | Replaced by phase-1 sign-in. The role selector disappears |
| My profile | Display name, email, language (English, French, Telugu), time zone, a privacy note, link to settings | Self-editable preferences. The prototype's role-switching note is a reminder it is not an authorisation boundary |
| Notifications | Activity updates: upcoming practical, course update, assessment reminder, each linking to its screen | Event-driven, per role |
| Help & support | Request form (category: academic help, device connection, account access, other; description) and quick guides (connect a VEERA board, start a course, verify a credential). Toast: *no message sent* | A real request needs a destination and an owner |
| All screens | Directory of 59 views by module, role switcher, *Reset local demo* | A prototype navigation aid |

Role map: every role has `profile`. `notifications` is given to Student, Teacher, Institution Admin and Parent / Mentor, but **not** to Lab Admin, Examiner, Platform Admin or Content Author, who plainly have events to be told about (a device offline, an assigned review, a failed job, a returned draft). `support` is given to Student, Teacher, Institution Admin and Lab Admin only. `screens` appears in no role map and is reached through the sidebar. Gaps: password reset, MFA enrolment and recovery, session management, account export and deletion, who answers support requests, email versus in-app delivery, and language and time-zone effects on content.

## 3. RBAC

| Permission | Meaning |
| --- | --- |
| `account:read:self`, `account:edit:self` | Own profile and preferences |
| `session:read:self`, `session:revoke:self` | Own active sessions |
| `mfa:manage:self` | Enrol, replace and remove own authenticators |
| `privacy:request:self` | Request export or deletion of own data |
| `notification:read:self`, `notification:preference:self` | Own inbox and preferences |
| `support:create`, `support:read:self` | Raise and follow own requests |
| `support:manage` | Handle tenant support requests |
| `privacy:fulfil` | Process export and deletion requests |

| Role | Permissions | Scope |
| --- | --- | --- |
| Every authenticated user | all `:self` permissions, support:create | Self |
| Institution Admin | support:manage, privacy:fulfil | Tenant |
| Parent / Mentor | `:self` set, no deletion of the learner's records | Self |

**Everything `:self` is derived from the verified subject** and takes no user ID in the URL. A request for another user's session list is not expressible. Invariants:

- Changing email, password or MFA requires **recent authentication** (step-up) and notifies the old and new contact.
- A user cannot remove their last second factor if their role requires MFA.
- Support managers see request content for their tenant only, never credentials or tokens, and a support request cannot be used to perform an account change on behalf of someone without the same verification as the owner.
- Users under the institution's child mode (plan 10) have restricted fields: no free-text public profile, and no changes to guardian-controlled settings.

## 4. Data model and storage

```
Graph (under Institution)
├─ Users (phase-1)            + preferences: language, timezone, notification channels, display name
├─ MfaFactors                 (user, type totp|webauthn, label, state, enrolledAt, lastUsedAt)
│                              secrets held in the secret store, never in the graph
└─ PrivacyRequests            (user, type export|deletion, state, requestedAt, fulfilledBy, completedAt)

PostgreSQL
├─ sessions                   (sid, user, created, last seen, user agent class, revoked_at, refresh family)
├─ notifications              (user, type, ref object, created, read_at, channel results)
├─ notification_outbox        (delivery jobs for in-app and email, retries)
├─ support_requests / replies (author, category, status, tenant, messages)
└─ recovery_tokens            (hashed, single use, expiry, purpose)
```

Rules:

- **Sessions** are the unit of revocation. Refresh-token families are tracked so reuse of a rotated token kills the family. "Sign out everywhere" and admin suspension revoke all sessions.
- **Recovery tokens** are random, stored hashed, single-use, short-lived, and bound to the purpose. Responses to "forgot password" are identical whether or not the account exists. Rate limits apply per account and per IP.
- **Notification content is a pointer plus a short neutral title.** In-app notifications carry the object reference and are rendered with current permissions at read time, so a revoked user sees nothing of the object. **Email carries no grades, evidence, names of other people or credential details,** only a link that requires sign-in.
- **Notifications are created from outbox events** emitted by the owning module (assignment due, evaluation finalised, booking confirmed, device offline, review assigned, draft returned, job failed). Every module registers its notification types with a default recipient role and a preference category. Mandatory types (security and account events) cannot be turned off.
- **Preferences** are per user and per category and channel. Language and time zone affect presentation only. Stored times are UTC.
- **Support requests** are tenant-scoped records with a status lifecycle (open, answered, closed) and are assigned to the tenant's support managers. Platform-level issues escalate through a separate platform channel and never by granting tenant access (plan 09).
- **Privacy requests** (export, deletion) are tracked records, fulfilled by an administrator through a verified process. Deletion honours retention rules and the ledger and credential constraints from plans 07 and 10. The plan describes the workflow and makes no legal claim.

## 5. Backend

| Endpoint | Permission | Notes |
| --- | --- | --- |
| `GET/PATCH /me/profile` | `account:read:self`, `account:edit:self` | Validated language and zone lists. Email change needs verification of the new address |
| `POST /auth/password/change` | `account:edit:self` | Needs the current password. Revokes other sessions |
| `POST /auth/password/forgot`, `/reset` | none, token | Uniform responses, rate limits |
| `GET /me/sessions`, `DELETE /me/sessions/{sid}` | `session:*:self` | Marks the current session |
| `POST /me/mfa/totp/enrol`, `/verify`, `DELETE /me/mfa/{id}` | `mfa:manage:self` | Recovery codes shown once |
| `POST /me/privacy-requests` | `privacy:request:self` | Creates a tracked request |
| `GET /me/notifications`, `POST .../{id}/read` | `notification:read:self` | Cursor pagination, unread count |
| `GET/PUT /me/notification-preferences` | `notification:preference:self` | Mandatory types fixed |
| `POST /support/requests`, `GET /support/requests` | `support:create`, `support:read:self` | Attachments optional, scanned |
| `GET /support/requests/all`, `POST .../reply` | `support:manage` | Tenant scoped |

Real-time delivery of new notifications uses server-sent events from the same outbox, with polling as the fallback. Email delivery runs through a provider behind an interface (D3), with retries, bounce handling and suppression.

**The All-screens directory is dropped.** Navigation is generated from `GET /me` permissions: a user sees only destinations they may open, grouped by module. Deep links to a destination without permission return the same not-found response as a missing route.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Sign in | Phase-1 sign-in, tenant resolved from the account, forgot-password link, MFA step | Institution field, workspace role selector, "not a secure sign-in" note |
| My profile | Real display name, verified email, language, time zone, MFA factors, sessions with revoke, password change, export and deletion request, link to privacy settings | Fixed "Alex Learner" and `example.invalid` email, role-dependent name, "no real account" warning |
| Notifications | Real inbox with unread state, links honouring permissions, preferences | Fixed three rows and "synthetic" notice. Available to every role |
| Help & support | Real request form with category, a request list with status and replies, quick guides filtered by role | "Create demo request" toast, guide links to screens the user cannot open |
| All screens | **Removed**, replaced by permission-driven navigation | Role switcher, "Reset local demo", the 59-view count |

Languages offered are those with reviewed translations. The prototype's Telugu and French options are listed only if the strings exist (D5).

## 7. Dependencies and out of scope

- Needs phase-1 M1 and M2 and the phase-1 M6 MFA work. Notification types are contributed by plans 01 to 10. Privacy request fulfilment depends on plan 08 (user lifecycle) and plan 10 (retention and audit).
- Out of scope: single sign-on (the OIDC migration path is an interface in phase-1 and a decision below), chat or live support, knowledge-base authoring, push notifications to mobile, SMS, and any claim of regulatory compliance.

## 8. Testing and gates

- **Self-scope tests:** no endpoint accepts another user's ID, and enumerating session or notification IDs of another user fails.
- **Recovery tests:** uniform responses, token reuse, expiry, wrong purpose, brute force, and rate limits.
- **Step-up tests:** email, password and MFA changes fail without recent authentication, and notify old and new contacts.
- **Session tests:** revoke, sign out everywhere, refresh reuse kills the family, suspension ends sessions.
- **MFA tests:** last factor cannot be removed for roles that require it. Recovery codes are single use.
- **Notification content test:** email and in-app payloads contain no grade, evidence, third-party name or credential detail.
- **Permission-rendering test:** an in-app notification for an object the user can no longer access renders nothing sensitive.
- **Navigation test:** each role's menu equals the destinations its permissions allow, and a forced URL to another returns not found.
- Playwright journey: sign in with MFA, change password, revoke another session, receive a notification, raise a support request and see the reply.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| X1 | Sessions, password change, recovery, step-up | Recovery and session tests pass |
| X2 | MFA enrolment and recovery codes | MFA tests pass |
| X3 | Notification service, outbox integration, preferences, in-app inbox | Content and permission-rendering tests pass |
| X4 | Email delivery behind the provider interface | Delivery, bounce and suppression tests pass |
| X5 | Support requests and privacy requests | Tenant scoping tests pass |
| X6 | Frontend for the screens and permission-driven navigation | Playwright journey passes |

## 10. Decisions needed

1. **Second factor types:** TOTP only for the first release (recommended), or WebAuthn as well? Privileged roles must have one.
2. **Support model:** built-in requests handled by tenant administrators (recommended for the first release), or a link to an external helpdesk?
3. **Email provider** and the sender domain, including per-tenant branding limits (plan 08).
4. **Child learners and recovery:** who can reset a young learner's credentials (a teacher, a guardian, the institution)? This is a safeguarding design question.
5. **Languages** supported at launch and who owns translations.
6. **OIDC migration:** whether sessions and MFA move to the identity provider and what remains local. Follows phase-1 D2.
7. **Notification coverage for roles** that the prototype leaves out (Lab Admin, Examiner, Platform roles, Content Author). Recommendation: all roles get notifications.

## 11. Risks

- **Account recovery abuse:** the most common takeover path. Uniform responses, rate limits, step-up and notifications are the controls.
- **Sensitive content in email,** which leaves the platform's control. Email carries pointers only.
- **Support requests as a back door:** staff acting for a user without verification. Support never changes accounts on someone's behalf without owner verification.
- **Children's accounts:** recovery, notifications and support all need an agreed safeguarding approach before real learners are enrolled.
- **Notification overload** from many modules. Categories, defaults and digesting are designed in X3, not added later.
