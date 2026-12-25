# Carbon LMS — Plan 05: Device Cloud and Hardware

**Date:** 25 December 2026\
**Status:** Proposed. Needs approval before any code is written.\
**Scope:** The nine screens of `05_device_cloud.html`: Laboratory dashboard, Inventory, Device profile, Provisioning, Assignment, VEERA Bridge, SaurEdge gateway, Telemetry explorer, Diagnostics and sync.\
**Builds on:** [phase-1-plan-first-screens.md](phase-1-plan-first-screens.md) (M0 to M2), architecture.md section 4.5 (device and lab path), and the shared SaurEdge ingestion and device-trust capabilities in the `carbon-poc` repository.

## 1. Ground rules

Same as phase-1, plus the hardware rules from architecture.md: industrial devices are **read-only**, classroom commands are an **allow-list**, every device has a verified identity, and simulator data is labelled synthetic. Everything the prototype marks "Synthetic", "Demo" or "Illustrative" must be replaced by measured state or removed.

## 2. What the prototype shows

| Screen | Shows | Implied rule |
| --- | --- | --- |
| Laboratory dashboard | KPIs (devices, online, lab sessions, sync queue), device health list, telemetry trend | Health comes from heartbeats |
| Inventory | Device ID, profile, assignment, status, with action links | Newly registered devices are *Pending* and *Unassigned* |
| Device profile | Versioned capabilities: protocol, firmware, measurements, transport, commands allow-listed. Measurement streams with unit and type | Validate units, sequence IDs, timestamps and identity before evidence capture |
| Provisioning | Device ID, profile (VEERA kit, SaurEdge gateway, Simulator), location, firmware. Flow: register, identity, pair, assign | Device ID must be unique. "No real credentials are generated" is the gap to close |
| Assignment | Bind a device to lab, cohort and project. Constraints: same institution only, no conflicting active sessions, profile compatible with the project | These are the three server checks |
| VEERA Bridge | Station with USB or serial to a SQLite queue to WebSocket, pairing, offline queue, offline rules: persist before acknowledgement, idempotent replay, command ACK required | A desktop agent that works offline |
| SaurEdge gateway | Meter over RS485 to SaurEdge to MQTT to TimescaleDB. Read-only, credentials as managed reference only, commands disabled | Maps to the shared ingestion path |
| Telemetry explorer | Power, voltage, energy, quality KPIs, trend, sample records with Valid or Gap flags, CSV export | A gap is shown as a gap, never filled |
| Diagnostics and sync | Heartbeat, local storage, duplicate detection (event ID required), replay | Replay must be idempotent |

The role map gives all nine screens to **Lab Admin** only, plus `audit`. Gaps: no role for the Bridge on the device side, no teacher view of device health, no model of who can export telemetry, and the dashboard figures (5 devices, 3 online) are fixtures.

## 3. RBAC

| Permission | Meaning |
| --- | --- |
| `device:read`, `device:register`, `device:retire` | Inventory |
| `device:pair` | Complete pairing of a registered device |
| `device:assign` | Bind devices to labs, cohorts, projects |
| `profile:read`, `profile:manage` | Device profiles and measurement schemas |
| `telemetry:read` | Read device streams |
| `telemetry:export` | Export samples |
| `bridge:pair`, `bridge:read` | Bridge stations |
| `diagnostics:read` | Health, queue, errors |

| Principal | Permissions | Scope |
| --- | --- | --- |
| Lab Admin | device:*, profile:read, bridge:*, diagnostics:read, telemetry:read | Labs they administer |
| Institution Admin | device:read, profile:manage, device:retire | Tenant |
| Teacher | device:read (health of assigned cohort devices), telemetry:read for their learners' sessions | Cohort |
| Student | Nothing directly. Own session data arrives through plan 04 | Own session |
| Platform Admin | profile:manage for platform-provided profiles, no tenant telemetry | Platform |
| **Device principal** | publish telemetry for its own ID only | One device |
| **Bridge principal** | relay events for devices paired to its station | One station |

Devices and Bridges are **machine principals** with their own credentials, never user tokens, and they never hold a tenant-wide permission. Invariants:

- A device belongs to exactly one tenant. Telemetry for a device ID owned by another tenant, or published under a spoofed ID, is rejected.
- Telemetry is read-only to humans. No endpoint lets a user write a sample.
- Commands exist only for the classroom allow-list, and **none** for industrial profiles.
- `telemetry:export` is separate from read, because export leaves the platform's control.

## 4. Data model

```
Graph (under Institution)
├─ DeviceProfiles → ProfileVersions     (protocol, capabilities, streams[name, unit, type, range],
│                                         commandAllowList[], state)
├─ Devices                              (deviceID, profile version, state registered|paired|active|
│                                         retired, location, firmwareReported, trust ref)
├─ BridgeStations                       (stationID, version, pairing state, paired device refs)
└─ DeviceAssignments                    (device, lab, cohort|project, from, to)

TimescaleDB:  telemetry samples (device, observed_at, stream, value, unit, quality, seq, event_id)
PostgreSQL:   device events (pairing, heartbeat summary, replay logs), audit, outbox
Secrets:      device and bridge credentials in managed secret storage, graph holds a reference only
```

Rules:

- **Device identity and pairing** reuse the CyberShield device-trust registry (carbon-poc). The graph record holds the trust reference. Pairing issues a per-device credential, shown once, and spoofed-ID rejection is a registry decision.
- **Profile versions are immutable.** A device runs one profile version. Changing it creates a new version, and evidence records the version it used.
- **Telemetry never goes in the graph.** TimescaleDB holds samples. The graph keeps only device, profile and assignment relations. Evidence (plan 04) holds window references.
- **Quality flags** (valid, gap, out of range, unit mismatch) are set at ingestion from the profile schema. Missing readings are recorded as gaps.
- **Dedup:** event ID is required and unique per device. Replay of an already stored event is accepted and ignored, so Bridge reconnects are safe.
- **Assignment overlap** is prevented by a write-time constraint on device and time range.

## 5. Backend

A `devicecloud` module wraps the ingestion path and trust registry shared with carbon-poc. Integration is through a versioned contract, not code copying.

| Endpoint or channel | Permission | Notes |
| --- | --- | --- |
| `POST /devices` | `device:register` | Unique ID per tenant. Creates the record in `registered` |
| `POST /devices/{id}/pair` | `device:pair` | Returns a one-time credential reference through the trust registry |
| `POST /devices/{id}/assignments` | `device:assign` | Checks tenant, session exclusivity and profile compatibility |
| `GET /devices`, `GET /devices/{id}` | `device:read` | Health from real heartbeats |
| `GET /devices/{id}/telemetry?from=&to=` | `telemetry:read` | Bounded windows and pagination |
| `GET .../telemetry/export` | `telemetry:export` | Audited, rate limited |
| `GET /profiles`, `POST /profiles` | `profile:read`, `profile:manage` | New version on change |
| `WS /bridge` | bridge principal | Authenticated, per-station, persists before ack |
| MQTT ingestion (SaurEdge) | device principal | TLS, per-device credentials, topic scoped to the device ID |
| `GET /diagnostics` | `diagnostics:read` | Queue depth, last heartbeat, duplicate counts |

Bridge protocol: the Bridge stores each event locally before acknowledging it, replays with the original event ID after reconnect, and the server acknowledges per event. Commands carry an ID, the allow-list is checked server-side, and success requires the device ACK.

## 6. Frontend

| Screen | Real data | Dropped or changed |
| --- | --- | --- |
| Laboratory dashboard | Counts derived from inventory and heartbeats, device health list, trend from stored samples | "Demo assets", "Synthetic status", fixed counts |
| Inventory | Real devices, statuses, assignment, search | Hard-coded rows. Links lead to real profile or diagnostics |
| Device profile | Real versions, streams, units, allow-list | "Demo v1" firmware |
| Provisioning | Register, show pairing result once, step-by-step state | "Register local demo device", the claim that no credentials exist |
| Assignment | Validated form with the three constraint checks reported | Hard-coded lab, cohort, project lists |
| VEERA Bridge | Real stations, pairing state, queue depth, last sync | "Pair simulator" toast. The Bridge desktop app itself is a separate deliverable (D1) |
| SaurEdge gateway | Real gateway state, config reference, read-only badge | "Synthetic status", "illustrative" interval |
| Telemetry explorer | Real samples, quality flags, gaps, bounded export | Fixed KPIs, "demonstration" chart. Simulator streams carry a visible Synthetic badge |
| Diagnostics and sync | Real queue and heartbeat data | "Simulate replay" button |

## 7. Dependencies and out of scope

- Needs phase-1 M2, the carbon-poc ingestion and trust registry (as a contract), TimescaleDB and an MQTT broker.
- Plan 04 consumes this module's sessions and windows. Plan 10 shows device-trust state in Cyber Shield.
- Out of scope: firmware updates over the air, remote actuation of industrial equipment, new protocols beyond serial JSON and Modbus RTU, fleet management across tenants.

## 8. Testing and gates

- **Spoofing test:** a device publishing under another device's ID, or another tenant's, is rejected and recorded.
- Dedup and replay: send an event twice, and after a simulated disconnect, expecting exactly one stored sample.
- Allow-list test: every non-listed command and every command to a SaurEdge device is rejected.
- Assignment constraint tests: cross-tenant, overlapping sessions, incompatible profile.
- Authz matrix, including machine principals and a teacher's cohort boundary.
- Load check for ingestion and for dashboard queries before frontend sign-off.
- Playwright journey with the real ingestion path and the simulator profile: register, pair, assign, stream, see gaps and quality flags.

## 9. Milestones

| # | Deliverable | Exit gate |
| --- | --- | --- |
| D1 | Profiles, devices, assignments in the graph, inventory and assignment API | Overlap and tenant constraints enforced |
| D2 | Pairing through the trust registry, device and bridge principals | Spoofing test passes |
| D3 | Ingestion into TimescaleDB with schema validation, quality flags, dedup | Replay test passes |
| D4 | Bridge relay protocol and diagnostics endpoints | Offline queue replays idempotently |
| D5 | Frontend for the nine screens | Playwright journey passes |

## 10. Decisions needed

1. **Bridge desktop app.** Build it in this effort, or specify the protocol and build later? Recommendation: specify and test the protocol with a reference client first, ship the desktop app after.
2. **Shared services.** Call the carbon-poc ingestion and trust registry as services, or extract them to shared packages? Matches architecture decision 1.
3. **Per-tenant or shared TimescaleDB.** Follows the tenancy tier decision in phase-1 D6.
4. **First real device path** for P2: the VEERA kit, SaurEdge, or simulator only. Recommendation: simulator first.
5. **Credential issuing:** certificates per device or tokens. Recommendation: whatever the carbon-poc trust registry already uses.
6. **Telemetry retention** per tenant, and whether evidence-linked windows are exempt from deletion.

## 11. Risks

- **Device spoofing** into another tenant's lab breaks evidence integrity. Identity checks happen at ingestion, not in the UI.
- **Classroom commands** are a safety issue. The allow-list is server-side and industrial devices have none.
- **Clock and sequence problems** produce misleading gaps. Observation time, receive time and sequence are stored separately.
- **Cost:** a time-series store and a broker per tenant may be too heavy for small schools (decision 3).
- **Cross-repo coupling** with carbon-poc. A versioned contract and compatibility tests are needed from D2.
