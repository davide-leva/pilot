# B17 · First production installation

**Local setup is available. Production readiness checks are in progress.** The goal of the first beta is to observe one or two real hosts and to remove Pilot without interrupting the managed services. The procedures available today are in the [technical reference](REFERENCE.md#build-and-run-locally). The [Roadmap](ROADMAP.md#b17--production-readiness) lists the deliveries to check.

## Starting point

At commit `b1e255f`, the standard builds, Go tests with isolated PostgreSQL, 75 frontend tests and `go vet` passed. On a temporary instance, the team signed in, registered an agent and restored a PostgreSQL dump with the original content of `/state`. After the restoration the server opened the vault, the reference to the test secret was present and the agent reconnected with the same identity. Pending checks include recovery on a different machine, resolution of a restored secret and prolonged operation on real infrastructure.

The procedure for a new local installation is in the [technical reference](REFERENCE.md#build-and-run-locally). HTTP and gRPC remain on loopback. The wizard saves status and settings in PostgreSQL, protects the second factor with the vault key and reuses inventory APIs. Advanced administrative configuration, HTTPS profile, systemd installation and full restoration are successive tasks. The following sections describe the production rollout plan.

## Initial bootstrap

**Installation target.** With PostgreSQL included you must be able to get to the first dashboard without writing any variable in the `.env` file. The administrator can complete the integrations later, from **Settings**.

### Before opening AvelStudio

The installer prepares persistent volumes, generates a random credential for PostgreSQL and provides it to the services that use it through a protected file. If you use an external database, it indicates how to provide the connection and reference to the credential. Maintains the CA and the vault key in `/state`, separated from the database.

In a new database, Pilot exposes the initial configuration on a local or private protected channel. The operator gets a short-term single-use code from the local command. The code does not appear in the URLs or logs. An expired code regenerates locally by invalidating the previous one. The only accessibility of the page does not entitle you to create the administrator.

### First-run wizard

AvelStudio opens the first step directly. The progress bar shows the current step, the completed and the postponed ones. Each screen explains what it takes, offers **Back** and **Continue** and keeps the choices already confirmed. **Set up later** is available for optional integrations. Errors are corrected in the affected step without starting again. Modules and dialogues use `@avel/ui`.

| Step | What the user does | What is Pilot |
| --- | --- | --- |
| 1 · Administrator | Enter the code, create the first administrator, choose the password and decide if to activate the second factor. If you activate it, save the recovery codes. | Account creation and code consumption are atomic. A second competitor request does not create another administrator. The next steps require an authenticated session. |
| 2 · Providers | Choose between Nginx Proxy Manager, Cloudflare, Technitium and Gitea. For each one only enters the relevant data, select **Verify connection** and can add another provider. | Distingue successful connection, rejected credentials, insufficient permissions and unreachable destination. Show which resources you can read. No writing on the provider during testing. |
| 3 · Agent | Enter the gRPC address, choose the options and run the command with pilot-agent. You can repeat **Add host** for each other host without exiting the screen. | Update the status of each live host. Enable **Continue** to the first verified connection. You can get out and get back from here. |
| 4 · Monitoring and notifications | Confirm instance name, public URL and time zone. Choose services to observe and, if desired, Telegram, Gotify or Webhook. | Shows the outcome of every control. **Send test** requires explicit action and indicates the recipient. The panel remains available without external channels. |
| 5 · Assistant and optional integrations | You can choose OpenAI or Ollama, model and cost limits, or continue without AI. It can send MCP and external telemetry. | Check the configuration and anticipate any costs before a test. The chat starts in Reading and the bootstrap does not grant Full Access. |
| 6 · Summary | Revede providers, connected hosts, services, channels and delayed steps. With **Edit** back to the chosen step. **Open dashboard** concludes the procedure. | It rereads the current state and distinguishes the successful, failed and jumped controls. Rescheduled tasks remain accessible from Settings without reopening the bootstrap. |

### Agent connection indicator

Each host follows the same stream, even if it hosts Pilot. The Bash command includes the single-use token and selected options. The panel closes to the recording of the corresponding invitation. Hostname remains, IP seen from Pilot, Docker availability and status.

- **Pending** indicates that the invitation is valid and has not been used.
- **Registered** indicates that the agent received the identity and Pilot awaits the first authenticated heartbeat.
- **Connected** appears only after the first heartbeat on the mTLS channel. Generate or copy the command does not complete the step.
- **Disconnected** indicates that the agent exceeded the threshold of 30 seconds without heartbeat. The same line is updated at reconnection. Docker's absence should be indicated separately and does not make the host offline.
- **Expired invitation** or **Registration error** explain what to correct. You can regenerate the only interested invitation, invalidating the previous one and keeping the other links.

**Acceptance test.** Register a host, check the missing command and wait for the green badge. Select **Add host** and record the second. Disconnect and reconnect an agent and check that the two rows remain distinct.

### Resume and finish setup

The server saves progress after each step and every confirmed link. A reboot resumes from the first incomplete passage. After the creation of the administrator is always accessed with login. An already configured or restored instance does not reopen bootstrap. If there are no expected keys, the server reports a recovery error and does not generate substitutes.

Modules are the same used in Settings. No tokens of external services is necessary to end. AI, MCP, provider writes, automatic deployments and autonomous restores leave disabled.

## Where to configure each value

| Scope | Configuration planned | Application |
| --- | --- | --- |
| Installation | Volumes, listening ports, external databases, protected file paths, any limits imposed by the operator | Default values for Compose. Optional variables only for necessary derogations before startup. |
| Pilot Settings | Application identity, URL, time zone, NPM, Cloudflare, Technitium, Gitea, projects, services, HTTP, VictoriaLogs and VictoriaMetrics checks | Persistence in PostgreSQL. Check destinations and accesses before activation. |
| Notifications and assistant | Telegram, Gotify, Webhook, OpenAI or Ollama, model, cost limits, storage, MCP clients and related permissions | Administrative changes to runtime. Tests that send data or involve costs require explicit action. |
| Credentials | Token, provider passwords, API keys and webhook secrets | Values encrypted in the vault. The settings only keep references. No clear value in readings, logs or audits. |
| Authorizations | Permitted destinations, scripts, deploys and autonomous rules | An administrator enables each function separately within the limits of the installation. However, a B16 rule requires specific authorization in Operations. |
| Single host | Identity mTLS, socket Docker, Linux account and shell activation | Local control of the host operator. Full Access is valid for all enabled hosts only during the authorized chat. |

### Runtime changes and upgrades

- Show actual value, origin, connection status and reboot need. Save and apply the ordinary settings without recreating the container. If a change requires reboot, indicate the affected component before confirmation.
- Validate server side, compare the revision and maintain the last configuration valid on failure. Record author, date, edited fields and outcome. Reapply a previous revision respecting the revocations already made.
- Migrate the existing application settings once with preview and display of the deleteable variables. Upon rebooting an old value in `.env` must not overwrite a saved change. The explicit constraints of the operator have precedence and are visible as blocked fields. The current prohibitions of writing should not become authorizations during migration.
- Try clean installation, mid-procedure interruption, expired and reused code, double-input, upgrade from B16 and restore. Change a parameter from the panel, verify its immediate effect and check that it remains after reboot.

## First production trial

| Phase | Try | Condition to proceed |
| --- | --- | --- |
| Preparation | Dedicated VM, private access, HTTPS on reverse proxy, gRPC mTLS only accessible from agents, new credentials, independent emergency access from Pilot | Login with MFA, verified permissions, encrypted backups out of host and successful restoration in isolated environment. |
| Observation | Connect a non-critical host with a systemd agent and minimal privileges. Check inventory, stale data, disconnection and reconnection. Add the second host only after the first check. | Stable identity, reliable metrics, no unexpected changes. No AI shells. Only read credentials for initial integrations. |
| Controlled operation | On a sacrificial service, examine and cancel a plan, then confirm a new reversible test. Check service, audit and notice on the authorized test channel. | A single execution, verifiable outcome from the outside and return to the initial state. B16 remains disabled. |
| Prolonged observation | Record test duration, load, errors, reboots, storage growth and queues, backup freshness and recovery times. Also check the loss of the Pilot server with external control. | Document results, anomalies and explicit decision before extending the installation or enabling Full Access and automation. |

**When to stop.** In case of unexpected scripts, loss of access, duplicate identities or unverifiable restoration, suspend new operations, revoke the proxy and check the jobs already started. Use independent access to disconnect the agents concerned. To return to the previous version of Pilot check the schema compatibility or restore corresponding version, database and status together. Before reopening the writes, reconcile external effects. Restore Pilot does not cancel the changes already made on the hosts.
