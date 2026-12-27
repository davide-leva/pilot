# Pilot v2 · Roadmap

Development proposal for a single infrastructure with multiple hosts. Each ID identifies a work package. Dependencies indicate what must be in place to test it. Blocks run through servers, agents, and AvelStudio. Each block can be delivered and checked separately.

## Current status

B01–B16 cover inventory, operations, providers, monitoring, projects, deploys, assistant and automatic recovery. The [verification of the frontend](AUDIT_FRONTEND.md) and [standard build testing](PRODUCTION.md#starting-point) describe the tests already performed and the limits found. B17 is in progress.

**First goal** — Install Pilot, access AvelStudio and see a real host with its interfaces and containers. Disconnect the agent, observe the switch to offline and reconnect it without duplicating the host. This test the complete path without giving Docker commands yet.

## Work packages

### 1. From first access to real inventory

| ID | Work to deliver | Depends on | Acceptance test |
| --- | --- | --- | --- |
| B01 | Server Go, PostgreSQL, migrations, Compose, built web build, first administrator, sessions and OpenAPI contract | — | Installation from scratch, login, refusal of a expired session and reboot without losing data. |
| B02 | Identity of hosts, agents, interfaces and Docker environments. Single-use enrollment, individual certificate, outgoing gRPC stream, version, capacity and heartbeat | B01 | A reused token is refused. After a disconnection, the agent resumes his identity. |
| B03 | Snapshot network data and Docker, essential metrics, container inventory, filtered inspection, Compose stack, Network views, Host and Docker | B02 | A host with two interfaces appears once. A Docker error leaves network visible and last inventory with date and validity status. |

### 2. Operate and observe

| ID | Work to deliver | Depends on | Acceptance test |
| --- | --- | --- | --- |
| B04 | Shared operations engine. Permissions, version plan, confirmation, job River, events, audit, progress, timeout, cancellation and recovery | B01 | With a test performer, two confirmations produce only one job. An obsolete plan is rejected. After a break, the outcome occurs before retrying. |
| B05 | Secrets server side, encryption with separate key from the database, references, associations, accesses and rotation. Connect Deployment → Secrets | B04 | Rotate a test value, check which services use it and check that the value is absent from read, log, plan and audit responses. |
| B06 | Shared networks, namespace, dependencies between stacks, sockets and publications. Starting, stopping and rebooting containers and stacks with results per item | B03, B04 | Restart an isolated container. With Gluetun and two applications, distinguish owner and user and block operations if dependencies are uncertain. |
| B07 | Log P2 of host, container and services via SSE, filters, pause and reconnection. Optional extended history with VictoriaLogs | B03 | Receive the last 100 messages and then the new ones. Check container filter, expired session and flow break. The service filter is completed with B09. |
| B08 | P2 updates, image verification and data freshness, selection, sequential execution and new inspection | B05, B06 | Distinguish taken into load and result for container. After Gluetun’s recreation check VPNs and new namespace before reactivating dependent containers. No filling on the host network. |

### 3. From service to domain

| ID | Work to deliver | Depends on | Acceptance test |
| --- | --- | --- | --- |
| B09 | Services, upstream Docker or external, inventory Cloudflare and Nginx Proxy Manager, DNS records, certificates and proxy. Dashboard with activity and partial status | B03, B05 | Connect a service to a container and distinguish managed, static and external resources. A provider in error returns unknown. |
| B10 | Reconciliation, Differences, Conflict, Change of Static Resources, Service Exposure, TLS, Routes, redirects and TCP/UDP streams | B06, B09 | Overcome the [Cases Studio and Gitea](./ARCHITECTURE.md#shared-networks-proxies-and-streams). Repeating the converging plan produces zero writes. |
| B11 | Monitoring, maintenance, historical, traffic by interface, persistent rules and notifications. Optional VictoriaMetrics | B03, B04, B05, B09 | With browser closed a persistent threshold generates only one notification. Missing samples interrupt continuity. Check maintenance and return. |

For B10 try a single HTTPS rule first. Then change a Studio path by keeping others and verify the redirect with query. For Gitea, check HTTPS and Git separately via SSH. A generic incompatible listening on port 22, incomplete data or a provider unable to bind the IP block the change. Check again at the time of application and preserve administrative access.

### 4. Deployment, AI and MCP

| ID | Work to deliver | Depends on | Acceptance test |
| --- | --- | --- | --- |
| B12 | Deployment → Projects Repository and permissions, webhook Gitea signed, workflow outcome, manifest and Compose to the verified SHA, digest, secret references and preview | B05, B09 | A duplicate event identifies only one release. A failed build, unverifiable digest or unauthorized mount prevent deployment. |
| B13 | Manual Deploy and Authorized Build, Serialization for Host and Stack, Reconciliation, Verification, Historical and Restoration of Healthy Release if Permitted | B08, B10, B11, B12 | A new commit on the branch leaves unchanged the selected release. Simulate a failed control and verify both recovery and irreversible migration with manual intervention. |
| B14 | Common catalog of read-only tools, server-side chat, conversations, OpenAI/Ollama, MCP Observer with delegated access and filtered context | B03, B05 | Chat and MCP clients return the same status as the host to equal permissions. Deny out-of-the-job access and indicate when the data is old. Add tools as the modules are ready. |
| B15 | Copilot for chat and MCP. Resolution through Operations B04, confirmation in AvelStudio, execution and verification of the service. Interactive console with special delegation | B06, B14 | Propose a reboot, refuse it and verify zero effects. Try expiration, revocation and double confirmation. Enable proposals on proxy and deploy only with B10 and B13 respectively. |

### 5. Restoration and first installation in production

| ID | Work to deliver | Depends on | Acceptance test |
| --- | --- | --- | --- |
| B16 | Pre-authorized automatic reset of a service with Docker and HTTP verification | B04, B06, B11 | One action by accident, effective suspension and outcome verification. |
| B17 | Guided bootstrap, runtime settings, installation and secure management of Pilot | B01–B16 | Install from scratch without filling out the standard `.env`, connect two agents and restore the instance in isolation. |

### Acceptance criteria for assistant interventions

- **B14** Diagnosis identifies the problem, available actions and missing permissions. Observer cannot run operations or open a console.
- **B15 · Operations** With a stopped service, prepare and follow the assistant an authorized intervention. Make sure that it distinguishes a successful job from an unreachable service.
- **B15 · Host Console** Check that Reading and Operations exclude the shell. A single Full Access confirmation applies to all hosts enabled in the current chat. Try isolation from other sessions, revocation and expiry.

## Proposed delivery sequence

1. **See a real host** with B01–B03. B04 can proceed in parallel after B01.
2. **Run and verify a reboot** with B04 and B06, observing it from B07 logs. B05 unlocks integrations with credentials.
3. **Upgrade a container and expose a service**. B08 and B09 can proceed separately. After B09 you can divide reconciliation, monitoring and acquisition of releases between B10, B11 and B12.
4. **Deploy from Gitea** with B13. The first demonstration starts from a successful build and ends with a reachable service and an identifiable release.
5. **Delegate to the assistant** with B14 and B15. A host's status reading can be anticipated as soon as possible B03 and B05.
6. **Verify recovery** with B16's limited rules.
7. **Prepare the controlled beta** with B17, starting from the guided bootstrap and ending with a test on real infrastructure.

## First development cycle

- [x] **B01.1** Create servers, migrations, Compose configuration and availability controls. Try a clean start and a second start on the same volume.
- [x] **B01.2** Describe in OpenAPI login, session, errors and readings of the first inventory. Compare answers with the expected formats from `frontend/src/api.js`, including Docker inspection.
- [x] **B01.3** Serve the real build and connect the login. Make explicit features still unavailable. The dashboard integrates provider and service data from B09.
- [x] **B02.1** Define in Protobuf registration, identity, capacity, heartbeat and snapshot. Try two agents with equal host names and distinct certificates.
- [x] **B02.2** Connect a test agent, stop the stream and verify reconnection and expiration of the online state.
- [x] **B03.1** Connect readings of `/api/network/nodes`, `/api/agents/metrics`, `/api/docker-envs` and its containers. Compare the result with the test host.
- [x] **B03.2** Run the browser path on the server. Try also empty inventory, unavailable Docker and disconnected host.

## Definition of done

For each block update the relevant contracts, check permissions and error management, perform integration tests and test the AvelStudio flow without simulated data. For scripts, check the actual status after the operation and correct it on request, author and job. Update the [roadmap](./IDEAS.md) boxes only after these checks.

## Deferred work

B17 includes backup of Pilot, settings, access management and agent lifecycle. The rollback of a B13 application release and the restoration of Pilot B17 are distinct procedures.

## First cycle results

B01–B03 was tested on a Linux host with multiple interfaces and a Compose stack. The host's identity remains unique and the container IDs match the Docker list. The integration suite uses temporary PostgreSQL to check empty inventory, last reading conservation, contact loss and inspection filters. Your browser testing uses the server for inventory and simulated responses for error states. See the [Starting instructions and limits](USER_GUIDE.md#inventory).

## B03.1 · Automatic network discovery

- [x] Classify Linux interfaces and separate local addresses and tunnel routes.
- [x] Automatically display your physical networks and IPv4 VPNs with active VLANs and bonds. Make IPv6 selectable and virtual adapters.
- [x] Store preferences in your browser and separate networks with equal prefixes on different hosts or interfaces.

## B04 · Operations engine

- [x] Competitors of the same version produce only one job River. The transaction includes confirmation, event and deposit.
- [x] A second floor on the same host remains waiting for confirmation during the verification. An incorrect version, an expired plan or an inventory change block the execution.
- [x] The test performer checks the next sample. The recovery test interrupts the flow between verification and completion and simulates a new delivery of the same job.
- [x] AvelStudio shows plan, cancellation, progress and events in **Operations → Plans and jobs**.

For each next block, perform acceptance tests, test suite and diff controls before creating its semantic commit.

## B05 · Secrets

- [x] Cipher values with a separate key from the database and check the reopening with the original key.
- [x] Combine stack references and Compose inventory services. Request the authorized destination and the exact version for internal resolution.
- [x] Check that the rotation maintains the associations and invalidates the previous version. Refuse competing changes and deletion of secret still associated.
- [x] Test from the browser creation, association, rotation, disconnection and deletion. Check answers, audits, logs and plans with test values.

The deploy resolves approved references only during execution, in compliance with the B12 and B13 project permissions.

## B06 · Docker and shared networks

- [x] Solve references for Compose service, name and ID. Distinguish bridge networks from shared namespaces and show dependencies between stacks.
- [x] Separate the host's TCP/UDP sockets from the ports published by the owner. The answering application remains to be checked.
- [x] Prepare and confirm start, stop and restart container and stack. Check identity, status and dependencies before sending and verify each outcome with a new inventory.
- [x] Try the isolated reboot and shutdown and start of two real users with shared namespace. Lock the owner's reboot with active users. The test uses a test owner with healthcheck, without VPN tunnel.

The owner’s coordinated recreation and specific verification of the VPN tunnel fall into B08.

## B07 · Live logs

- [x] Read from the Linux journal and from the stdout and stderr sources of Docker through the agent. Separate the mTLS channel of logs from heartbeat and commands.
- [x] Combine the last 100 rows of selected sources and continue with SSE events. Close the flow to revoke the session or disconnect the agent.
- [x] Check in the search browser, host filters, Compose service, container and level, pause, recovery and reconnection after rebooting the agent.
- [x] Check the optional storage with synthetic data on VictoriaLogs and read the last 24 hours.

From B09 filters include Pilot services connected to a container. Compose services are already identified by Docker labels.

## B07 extension · Host Console

- [x] Integrate the access from the host detail on the Net and Docker while maintaining header and two compact indicators at 15 minutes.
- [x] Enable the host console with `--console` and reuse the mTLS channel of the agent. Reserve the terminal to the administrator and delegate access to the operating system.
- [x] Check the disabled mode, interactive access to isolated Linux, resize the PTY, exclusivity for host and revocation of the session.

The console is an extension outside the initial numbering.

## B08 · Docker Updates

- [x] Compare digests on the tag in use and distinguish stale data, unverifiable log and agent without support.
- [x] Prepare plans from the View Updates, show dependent containers and wait for the verification of each job before the next confirmation.
- [x] Check image and configuration before replacement, coordinate namespace consumers and block reboot if network or VPN are not verifiable.
- [x] Check the new inventory and keep the history in Plans and jobs.

## B09 · Services and Providers

- [x] Register, edit, and remove a service with upstream Docker or external. Show associations in Docker, Network and Log.
- [x] Connect vault secret to providers. Read the Cloudflare zone records and Nginx Proxy Manager proxy and certificate hosts.
- [x] Distinguish external, static and managed resources with explicit local associations. An error of reading or expiration of the snapshot produces unknown state.
- [x] Integrate the partial state of sources into the overview, recent activity and agent management.

The test uses PostgreSQL and simulated responses from providers, without production credentials. Write on providers is expected in B10.

## B10 · Reconciliation and exposure

- [x] **B10.1** Compare inventories with local associations. Show differences, conflicts, missing objects and unknown data. Locally edit static values A, AAAA, CNAME and proxy destinations.
- [x] **B10.2** In the lab, plan and confirm the first HTTPS rule with TLS, check the state again before writing and test the convergence without repeated scripts. Integrate DNS changes and outcome checks.
- [x] **B10.3** Manage Studio paths and redirects by preserving the other rules, custom guidelines and query.
- [x] **B10.4** Check binding capabilities, actual ratings and Docker publications. Manage TCP/UDP streams and test Gitea without altering administrative SSH.

## B11 · Monitoring and notifications

- [x] Sample server side and show availability, maintenance and service history.
- [x] Select the interface in the traffic chart and manage reset of counters and agent changes.
- [x] Save rules and status by resource, stop continuity on missing data and record alarm and return.
- [x] Check a single warning on the closed browser panel. Test Telegram and VictoriaMetrics export with local test recipients.

## B12 · Projects and releases

- [x] **B12.1** In the lab show Studio in Deployment → Projects. Verify identity, signature, deduplication and reading of the two files to the received SHA. Compare statements with Pilot permissions and report missing references.
- [x] **B12.2** Check the full `workflow_run` availability on the connector, manage success and failure and verify the origin of the digest for the commit. Deduplicate the releases and test a branch advance during the build.
- [x] **B12.3** Extend repository configuration and permissions outside the lab, validate resources and the Compose solved and present the preview of the verified release.


## B13 · Deploy

- [x] **B13.1** Plan with expiry confirmation, dependency control and release bound to SHA and digest.
- [x] **B13.2** Compose performed by the agent on the dedicated Docker, with verified secret and delivered via mTLS.
- [x] **B13.3** Verification of managed resources in the lab, HTTPS control and periodic monitoring.
- [x] Historical **B13.4**, notification on the panel and verified restoration. Tested HTTP 503 and block for irreversible migration.
- [x] **B13.5** Starting from verified workflows, excluding competing operations on the node and scrap of the outdated automatic builds.

## B14 · Assistant and MCP Observer

- [x] **B14.1** Common catalog with permissions for scope and resource, origin, sample date, stale data indication and audit.
- [x] **B14.2** Persistent conversations per owner, context rebuilt by the server, expiration and protection of competitors.
- [x] **B14.3** OpenAI Responses and Ollama with tools, consumption limits and capacity verification. Tested adapters with test servers.
- [x] **B14.4** AvelStudio panel, sources, resumption of conversations and guided responses in the lab.
- [x] **B14.5** MCP Observer on Streamable HTTP with OAuth delegates tokens. Check parity of readings with chat, expiration, signature, audience, client identity and resource isolation.

## B15 · Copilot

- [x] Proposals for Operations, DNS, proxy and deploy with administrative confirmation and validity checks.
- [x] Delegate console with distinct privileges, revocation, controlled execution and rereading of the outcome.
- [x] Diagnosis for service, targeted restoration of the still container and persistent account.

The [test report](AUDIT_FRONTEND.md) distinguishes navigation checks from operational tests and validations still needed outside the lab.

## B16 · Scoped automatic recovery

- [x] **B16.1** HTTP fault detection, host and container bond, thresholds, maintenance, revoke permission, running through River and agent, Docker and HTTP verification. Resolved with metrics, host log categories and recent changes. Notification in the optional panel and channel.
- [x] **B16.2** Configuration in Operations, suspension and last 20 reports. [Operational Guide](USER_GUIDE.md#automatic-service-recovery).

The reboot does not change the distributed version and does not have a reverse operation. The rollback of a failed deployment follows B13. Autonomous replacement of an already accepted release remains out of the perimeter of this rule.

## B17 · Production readiness

**In progress.** [first installation path](PRODUCTION.md) defines the AvelStudio experience, acceptance requirements and evidence. The standard configuration must require **zero manual modifications to the `.env` file**.

- [x] **B17.1 · Local guided bootstrap.** Create the first administrator, connect providers and add one or more agent with connection indicator for host. Continue with monitoring, optional integrations and summary. Check single-use code, resume after interruption and first real heartbeat.
- [ ] **B17.2 · Runtime settings.** Reuse bootstrap modules, migrate existing values, protect credentials in the vault and record changes. Verify instant application and persistence on reboot.
- [ ] **B17.3 · Installation and access.** Prepare production profile, HTTPS, private network, roles, MFA and administrative recovery. Check the allowed and denied access vian API.
- [ ] **B17.4 · Distribution agent.** Installation systemd, automatic reboot, update, renewal and revocation of certificates. Verify reconnection without losing identity and rejection of the revoked certificate.
- [ ] **B17.5 · Pilot Backup.** Plan encrypted copies outside PostgreSQL host, status and configuration needed for recovery. Define conservation and alerts. Restore on a clean machine and verify login, resolution of a trial secret and reconnection of agents.
- [ ] **B17.6 · Pilot's update and rollback.** Version artifacts, check migrations and agent compatibility, try a failed update and return to the previous version with consistent data.
- [ ] **B17.7 · Health and beta controlled.** Monitor Pilot availability from the outside and verify code, errors, space, certificates and backups. Run the [Gradual test](PRODUCTION.md#first-production-trial) on one or two hosts, record the results and decide whether to extend the installation.
