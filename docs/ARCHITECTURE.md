# AvelStudio · Pilot v2 architecture

This document describes the architecture chosen for the development of Pilot v2. The planned features are collected in the [roadmap](./IDEAS.md). Some parts of the interface still use simulated data or local storage.

For dependencies, delivery order and acceptance tests see the [Roadmap](./ROADMAP.md).

## General architecture

Pilot will be a **modular Go application with distributed agents**. AvelStudio will be the web interface. The server will maintain the desired configuration, coordinate operations and communicate with providers. Each agent will collect metrics and perform authorized operations on its host.

```text
AvelStudio · React + TypeScript
    │
    │ HTTPS · REST, SSE and WebSocket
    ▼
Pilot Server · Go
    ├── AI Agent · chat and calls to OpenAI or Ollama (optional)
    ├── MCP Server · external clients over HTTPS (optional)
    ├── Shared operations · permissions, plans and approvals
    ├── PostgreSQL · configuration, inventory, events and River jobs
    ├── Provider · Cloudflare, Nginx Proxy Manager
    ├── VictoriaMetrics · time series (optional)
    ├── VictoriaLogs · centralized logs (optional)
    │
    │ bidirectional gRPC with mTLS
    │ Agents initiate connections to the server
    ├── Agent Harbor ── Docker, metrics, logs and backups
    ├── Agent Atlas  ── Docker, metrics, logs and backups
    └── Agent Orion  ── Docker, metrics, logs and backups
```

The basic installation will only require Pilot Server and PostgreSQL. Modules will share the process and database, with separate responsibilities. This choice limits the number of services to install, update and restore.

## Technology stack

| Area | Choice | Liability |
| --- | --- | --- |
| Interface | React, TypeScript, Vite, `@avel/ui` | Views, components and builds of frontend |
| Data and navigation | TanStack Query, TanStack Router | Responses, updates and routing |
| Modules | React Hook Form, Zod | Field management and input validation |
| Backend | Go, `net/http`, Chi | API and module coordination |
| HTTP Contract | REST, OpenAPI | API resources, commands and documentation |
| Agent | OpenAI Responses API, Ollama | Interpretation of requests and selection of instruments |
| MCP Server | Model Context Protocol, Streamable HTTP, OAuth 2.1 | Delegated access to Pilot tools from external clients |
| Updates in real time | SSE, WebSocket | Events from the server and bidirectional flows |
| Persistence | PostgreSQL, pgx, sqlc, Goose | Access to data, typified queries and migration |
| Asynchronous operations | River. | Persistent cover and job execution |
| Agent | Go, gRPC, Protobuf, mTLS | Versioned protocol and mutual authentication |
| Storage and logs | VictoriaMetrics, VictoriaLogs | History and research, activated separately |
| Backup | Responsible | Saving and restoring by agent |
| User access | Sessions, OpenID Connect (OIDC) | Local Authentication and through Identity Provider |
| Distribution | Docker Compose, `go:embed` | Installation and frontend embedded in the server |

## Main decisions

### Go for server and agent

Pilot must simultaneously manage host connections, Docker API calls, provider calls, and long-term operations. Go lets you share contracts and tools between server and agent and distribute the agent as an autonomous platform.

The alternatives considered include C# with .NET for application logic and workflows, Rust for components with stringent performance requirements, Node.js and Elixir. For Pilot, they weighed mainly on integration with the infrastructure ecosystem, agent distribution and maintenance of a single backend stack.

### PostgreSQL and River

Updates, backups, automatons and reconciliations can produce competing scripts. [SQLite in WAL mode](https://sqlite.org/wal.html) admits only one writer at a time. For Pilot v2 we also choose PostgreSQL as a base for the queue of jobs.

With [River.](https://riverqueue.com/docs/transactional-enqueueing) we can save a change and agree to the related job in the same transaction. For example, when changing a service, configuration and reconciliation request are confirmed together. The worker will call the providers after the commit.

The initial installation will not require Redis, Kafka, Kubernetes or a separate process for each module.

### Domain model and reconciliation

A host retains only one identity even when it belongs to multiple networks. The interfaces describe the addresses of the host. A stack groups the containers of its Docker environment. A service can connect a container or another upstream to the necessary resources to expose it.

For DNS, proxy and certificates, the source determines which Pilot changes can apply.

| Provenience | Configuration desired | Behavior |
| --- | --- | --- |
| Managed | Derived by a service exposed by Pilot | Follows the service life cycle |
| Member States | Submitted explicitly to Pilot | Remains independent of the service life cycle |
| External | Present only on the provider | Visible in the inventory, excluding automatic changes |

Reconciliation compares the desired status with the one observed on the provider. If the reading fails, the state remains unknown. A reading error does not show that the resource is absent. A conflict with an external resource requires an explicit decision.

### Catalog and read-only inventory

In B09, the service associates the domain to an HTTP or HTTPS destination. The Docker connection uses environment and full ID. If the ID disappears after a recreation, the `service_targets` view can find the same Compose instance for environment, project, service and container name. An explicitly external destination remains such even if it coincides with a published port. The log filter solves the service in the host and container couple.

At the first configuration of Cloudflare, the server normalizes the zone name and consults [List Zones](https://developers.cloudflare.com/api/resources/zones/methods/list/) with the `name` filter. Only an exact and unique match allows you to save the link. PostgreSQL keeps the name and ID solved separately. The ID cache lasts until disconnection and does not depend on the DNS snapshot expiry. For previous configurations Pilot retains the ID and attempts to recover the name from the first successful verification.

The server uses the token Bearer connected to the vault and reads the [DNS list of Cloudflare](https://developers.cloudflare.com/api/dns/records/methods/list/) with page. Nginx Proxy Manager reads [host proxy](https://github.com/NginxProxyManager/nginx-proxy-manager/blob/develop/backend/schema/paths/nginx/proxy-hosts/get.json) and [certificates](https://github.com/NginxProxyManager/nginx-proxy-manager/blob/develop/backend/schema/paths/nginx/certificates/get.json). The NPM source is configured on the server. The adaptor refuses redirects and saves only the necessary fields to the inventory. Tokens, advanced directives and private certificate metadata are not included in the catalogue's answers.

Verification updates a snapshot for provider. The revision prevents you from saving a reading started before a reconfiguration or rotation of the token. After 15 minutes or on failure, the counts are unknown and the new associations are blocked until the next valid reading. Associations save the provider's reference and the configuration observed at the time of choice. An object with multiple domains produces a row by domain. B10 will have to reread the full document before writing and preserving the rules not represented in B09.

### Shared networks, proxies and streams

Pilot will manage only one infrastructure. A logical service may have more independent access points. Each route will link an entry rule to the destination, to the eventual publication Docker and to the application. The rules may also have different backgrounds for the same service.

| Case of verification | Expected behavior |
| --- | --- |
| Gluetun with two applications | Network shows both applications connected to Gluetun. Docker attributes Gluetun publications and distinguishes which application responds on each port. |
| Study with multiple destinations | Requests to the main route and to a specific path can reach different upstreams. A redirect rule preserves HTTP code, destination and criteria for path and query. Changing a rule leaves the others unchanged. |
| Gitea with web and git via SSH | The HTTPS rule and the TCP stream have been and controls separated. Port 22 on the IP dedicated to Git can only be used after checking actual ratings. Administrative access remains unchanged. |

These scenarios describe verification criteria. The addresses, the internal ports and the actual rules will be read by the providers.

#### Containers that share the network

Keep the Compose `network_mode: service:gluetun` reference and solve it in the actual container on the host. Also recognize `container:<name-or-id>`. Distinguish the sharing of the same network namespace from belonging to a common bridge network. In [container of Docker](https://docs.docker.com/engine/network/#container-networks) mode, publications go to the namespace owner.

A publication alone does not identify the process in listening. Use an explicit association, or show the destination as to check. Before you recreate the owner, list dependent containers even out of the stack. The plan must check the availability of the network and VPN before reactivating dependent containers, check that they use the new namespace and prevent automatic filling on the host network.

#### Ingress rules and compatibility

- **HTTP and HTTPS** — Record domains, TLS, routes, precedence, upstream, WebSocket, header and rewrites by rule. Distinguish a redirect sent to the client by an internal forward. Mark cycles and overlaps.
- **TCP and UDP streaming** — Modeling protocol, address and listening port, address and destination port. To SSH select the destination vian IP and port. Two DNS names on the same IP and port do not separate SSH streams.
- **Provider** — Detect the capabilities of the installed version. If the proxy is in Docker, distinguish the publication on the host from the internal listening of the proxy. If a provider does not support the required bond, lock the application and indicate the limit. Preserve non-interpretable custom directives in read-only and avoid partial rewrites that erase them.

#### Preflight checks

1. The agent detects interfaces, IPv4 and IPv6, listening sockets and ports published by Docker. The comparison includes host, namespace, protocol, family, IP and port. The interface serves to choose an assigned address.
2. Check out the general ratings. For example, with SSH on `192.0.2.10:22` and Git on `192.0.2.11:22` the two addresses can coexist. If SSH listens to `0.0.0.0:22`, lock the second release on the same IPv4 port. For `[::]:22` also check the IPv4 coverage. If the data is incomplete, suspend the application.
3. Show the differences and the full path before confirming. Repeat the controls at the time of application. Do not automatically change SSH, firewall or host addresses. Do not extend a specific IP bond to all interfaces.
4. separately verify the HTTP result, redirect and reachability of the Git service via SSH. In case of error restore the only modified managed rules and register the outcome.

## GitOps deployments from Gitea

**Decision P3.** Gitea Actions will run the tests, build images and publish them in the registry. Pilot will manage deploying via agents and reconciling resources through providers. The configuration will follow the application code in the `.pilot/` folder of each repository. The old manual revisions remain in the project history and do not authorize a deployment.

In the **Secrets** tab of the project, each required variable is associated with a reference and a version. You can create a project value or explicitly connect a stack or service secret. The rotation changes the plan even to commit parities. If there is no reference required, the deployment remains suspended. Simulation only uses secret metadata. The server checks permissions and resolves the values at the time of execution.

The first connector will be inside Pilot and will use [webhook by Gitea](https://docs.gitea.com/usage/repository/webhooks/) and its APIs. It will not require a plugin installed on Gitea. Before activating it we will check the events available on the version in use. The connector will translate the provider's events into Pilot events, so other CI systems can use the same deployment stream.

### Manifest of the application repository

| File | Liability |
| --- | --- |
| `.gitea/workflows/build.yml` | It carries out the CI and publishes the immutable reference to each produced image. |
| `.pilot/pilot.yml` | It declares destination, events, controls, references to secrets and restoration policy. |
| `.pilot/compose.yml` | Describes the Docker Compose stack and network dependencies. |
| `.pilot/proxy.yml` | It defines the entry rules, including HTTP, redirect and stream routes. |
| `.pilot/monitoring.yml` | It defines continuous controls and service notification rules. |

Example for Studio. The YAML syntax is a proposal to be validated with a versioned scheme. The file paths are related to `.pilot/` and must remain within it.

```yaml
# .pilot/pilot.yml
version: 1
name: studio
deploy:
  host: harbor
  stack: studio
  compose: compose.yml
  triggers:
    - event: build.success
      workflow: build
      branch: main
  healthcheck:
    url: https://studio.avel.space/api/health
    timeout: 60s
    retries: 5
  rollback:
    enabled: true
    on_failure: true
secrets:
  DATABASE_URL: secret://studio/database
  API_KEY: secret://studio/api-key
resources:
  proxy: proxy.yml
  monitoring: monitoring.yml
notifications:
  success: telegram
  failure: telegram
```

```yaml
# .pilot/proxy.yml
hosts:
  - domain: studio.avel.space
    provider: npm-core
    ssl: automatic
    routes:
      - { path: /, service: studio, port: 3000, websocket: true }
      - { path: /mcp, service: studio, port: 3003 }
  - domain: prstudio.avel.space
    provider: npm-core
    ssl: automatic
    routes:
      - { path: /, service: studio, port: 3001 }
```

The example ports identify services in the Compose context. Pilot will have to resolve the destination that can be reached by the proxy, taking into account Docker and [Shared networks](#shared-networks-proxies-and-streams) publications.

### From build to deploy

1. **Event check.** Pilot authenticates delivery by verifying the signature of the webhook and the identity of the repository. For `workflow_run` with `completed` action, it checks the outcome of the entire workflow, branch and commit. The completion of a single job does not authorize the deployment.
2. **Release Identification.** Pilot law manifest and composes to the exact SHA of the successful build. It associates with that commit the digest of the images published by CI. If the connection is not verifiable, suspend the deployment. An `main` progress during the build does not change the selected revision.
3. **Plan and authorization.** Pilot validates the files, calculates the differences from the observed status and controls dependencies, port conflicts and provider capabilities. AvelStudio shows the plan and requires confirmation when required by the repository policy.
4. **Execution.** Pilot records the deployment and joins the job River in the same transaction. Deduplicates repeated deliveries, serializes deployments for hosts and stacks, and discards automatic executions surpassed by a newer release. The agent applies Compose with images fixed by digest. Pilot reconciles DNS, certificates, proxy and monitoring.
5. **Check and restore.** Pilot checks the health of the service and records the outcome, revision, digest and logs. If control fails and rollback is enabled, it restores the latest healthy release and only managed resources modified by the deploy. Check the service again and notify the outcome. In the absence of a healthy release or in case of irreversible migration, it signals the need for intervention. Application rollback does not automatically restore data and volumes.

### Events and authorization limits

| Inport event at Pilot | Action envisaged |
| --- | --- |
| `build.success` | Distribut the audited revision if workflow and branch correspond to the rule. |
| `build.failure` | Notifying the error and keeping the release running. |
| `push` | Update the repository information and calculate the differences. |
| `tag.created` | Select a built-in release verified for the tag commit. |
| `pr.opened`, `pr.updated`, `pr.closed` | Create, update or remove an isolated preview associated with the pull request. |
| `manual` | Request AvelStudio to deploy a verified review or return to a previous release. |

The first integration will cover the build outcome and manual startup. Events for tags and previews are planned extensions. previews will have resources and credentials separated from production.

Pilot keeps permissions for hosts, stacks, domains, providers, secrets, and Docker operations outside the repository, as well as approval rules. A change to the manifest cannot extend these permissions. Pilot compares Compose mounts to imported ones. The administrator can authorize any location of the host, without a separate list of directories. Mounts can give the container the host control. An `compose.deploy.v3`-free agent does not receive deployment with volumes. The manifest only admits authorized declarative actions. Secret values remain excluded from Git, previews, logs and history.

## P4 — AI Agent and MCP Server

**Architectural decision.** Pilot Server is home to two optional and independent modules. **Agent** manages the conversation in AvelStudio and queries the model chosen for the instance. **MCP Server** exposes Pilot's authorized readings to compatible external clients, such as ChatGPT and Codex. Both use the same catalogue of tools and the same application services. `pilot-agent` processes on hosts will continue to run only the type commands received by Pilot Server.

```text
AvelStudio ── HTTPS /api/assistant/messages ──► AI Agent ◄──► OpenAI or Ollama
                                                  │
MCP client ── HTTPS /mcp ──► MCP Server ───────────┤
                                                  ▼
                                Tool catalog and permissions
                                     │                       │
                                  Reads                Change plan
                                     │                       │
                                Inventory              Approval
                                and metrics                  │
                                                  PostgreSQL + River
                                                             │
                                                Providers and pilot-agent
                                                             │
                                                 Verify and audit
```

The built-in chat also works with MCP disabled. A MCP client can use its own model without configuring an OpenAI key on Pilot. Each installation maintains its endpoint, its credentials and its rules. A client connected to multiple installations opens separate connections and indicates the requested instance before proposing a change. A tool does not accept an arbitrary URL to choose another server.

### AI agent and conversations

The session displays the `PILOT_AI_ENABLED=1` enabled provider on the server. The chat sends `message` and, to continue, `conversation_id` to `POST /api/assistant/messages`. Receives `answer`, `conversation_id`, `model` and `sources`. The chronology comes exclusively from PostgreSQL. The server ignores the `history` legacy field. One conversation only accepts one sending at a time. Plan sources include `plan_id`. The `GET /api/assistant/conversations/{id}/plans` authenticated SSE stream reports the job and verifications of that conversation.

1. Pilot identifies the applicant and selects the tools allowed for the conversation.
2. The model adaptor translates tool schemes into the provider format. OpenAI uses the Responses API with [function calling](https://developers.openai.com/api/docs/guides/function-calling). For Ollama, check the configured model's capabilities. If the model does not support structured calls, it can only explain the data provided by Pilot.
3. The server validates each call, controls permissions on the individual resource and returns only the required fields to the model. Each reading shows origin and time of detection. Missing or stale data must be reported.
4. The interface presents the answer with resource links or opens a plan to check. For long jobs, it follows events via SSE and recovers the status from the server after a disconnection.

The configuration per application includes provider, model, estimated cost limits and consumption per request, maximum demand duration and maximum number of calls to the instruments. Upon reaching a limit, Pilot interrupts operational conversation and indicates incomplete verification. If the local provider is unavailable, the switch to an external provider requires an explicit choice.

### Pilot MCP Server

The module exposes `/mcp` to the Pilot instance domain via [Streamable HTTP](https://modelcontextprotocol.io/specification/latest/basic/transports) to HTTPS. The endpoint is disabled by initial setting. The administrator empowers accessible clients and resources. The server implements the [MCP authorization](https://modelcontextprotocol.io/specification/latest/basic/authorization) profile as an OAuth 2.1 resource server. Sender, recipient, expiration and token areas at any request. The received tokens are not forwarded to Docker, Cloudflare, Nginx Proxy Manager or the model.

B14 exposes the state and diagnosis tools alone. B15 adds the `_plan` tools with explicit delegation. The [OAuth profile and operating limits](USER_GUIDE.md#assistant-and-mcp) is configured for instance. The contract exposes the [MCP tools](https://modelcontextprotocol.io/specification/latest/server/tools). With `tools/list`, the client discovers the tools available for its identity. `tools/call` sends structured topics. Pilot once again validates schema, identity, domains and resource access even if the client already knows the name of the tool.

| proposed instrument | Required ambition | Result |
| --- | --- | --- |
| `host_status` | `hosts:read` | State and essential metrics of the node |
| `docker_status` | `docker:read` | Container, stack, status and updates |
| `dns_status`, `proxy_status`, `certificate_status` | `dns:read`, `proxy:read`, `certs:read` | Visibility and verification by domain |
| `network_status` | `network:read` | Hosts, interfaces, ports and network dependencies |
| `service_diagnose` | `services:read` | Reason of state and separate domain, backend, DNS, TLS, proxy and container verifications |
| `service_history` | `services:read` | Last hour, with separate domain and backend verifications in current configuration |
| `logs_search` | `logs:read` | Categories, severity and time of events per host, range and maximum number of rows |
| `project_status` | `projects:read` | Build, digest, releases and missing references, without secret values |
| `proxy_plan`, `dns_plan` | `proxy:plan`, `dns:plan` respectively | Differences, conflicts, resources involved and identification of the plan |
| `stack_plan`, `deploy_plan` | `docker:plan`, `deploy:plan` respectively | Roadmap, dependencies, controls and expected restoration |
| `operation_status` | `operations:read` | Status of the plan or job, outcome and final checks |

The areas are proposed by Pilot. A composite operation filters each resource with its specific permissions. For example, a diagnosis may indicate that DNS verification is not available without revealing confidential records. The initial catalog excludes shell, free SQL, arbitrary HTTP requests, reading of secret values and approval of plans.

### Autonomy and approval

| Mode | Permitted operations | Who authorizes changes |
| --- | --- | --- |
| **Observer** | Reading and diagnosis | No writing |
| **Copilot** | Reading and preparation of plans | Authorized user confirms plan in AvelStudio |
| **Full Access** | Shell on all enabled hosts | An administrator authorizes a single chat, without confirmation for each command |
| **Autonomous** | Execution of pre-authorized operations on specific resources | An explicit administrative rule defines action, resources, conditions and limits |

The chat starts in **Read access** (Observer). **Operations** enables Copilot plans. **Full Access** requires a separate administrative confirmation. The new MCP clients start in **Observer**. The actual mode is limited by user, client and instance permissions. **Autonomous** is disabled initially. In B16 the server applies a deterministic rule for only rebooting an authorized container after multiple failed HTTP controls, with a minimum interval between interventions and final verification. The configuration of the instance and administrative authorization in Operations are both necessary. Chat and MCP cannot grant this permission. The modification of the permissions, the deletion of data and the interventions on administrative access remain out of the autonomous automations.

### Troubleshooting and console delegation

The assistant must be able to solve a problem and check the result. In B14 diagnoses and identifies the available operations. In B15, he uses **Operations** to prepare the operation, follow the authorized execution and re-read the status of the service. For example, if a container is still, after startup it also controls the accessibility of the service. If the control fails, explain what remains to be resolved and propose the next step. The completion of the job alone does not show that the problem is solved.

The `request_permission` tool allows the model to ask for Operations or Full Access by motivating the request. Authorization is only through the interface controls. The console is excluded from Reading, Operations and MCP.

With **Full Access** only one administrator confirmation is valid for all `console.shell.v1` hosts, including those who become available during the chat. The server binds the proxy to user, web session, conversation and ephemeral view identifier. The browser keeps in sessionStorage only the level chosen for conversation. The closed panel keeps the renewal until the end of the operation and then releases the delegation. Change of chat, revocation, loss of contact for 90 seconds, end of login or restart of the server invalidate the proxy. By reopening the chat in the same session, the browser requires a new proxy for Full Access. Revoca also removes the saved preference.

The agent performs each command in a new non-interactive shell through the existing mTLS channel. The local account configured on the host determines the privileges. The model can make changes without further confirmation and receive sensitive output. The temporary log keeps the commands and recent results. The persistent audit retains metadata, command imprint and outcome. Questions and answers remain in the history, including commands sent manually via `/console`.

### From plan to execution

1. **Preparation.** Pilot rereads the inventory, validates the domain constraints and records a plan with instance, request, client, resources, initial status, differences, impact, verification, eventual restoration and expiry. If necessary data is missing, the plan remains blocked.
2. **Review.** The client receives a summary and a link to AvelStudio. Approval is associated with the exact version of the plan. Changing the parameters generates a new version. A message in chat or the general consent of the MCP client is not valid as a plan approval.
3. **Confirm.** Pilot rechecks identity, permissions, expiry and resource status. If the state has changed, it requires a new plan. In a single transaction, it registers the authorization and agrees to the job River. The dementia key prevents repeated confirmation from performing the same change twice.
4. **Execution and verification** The worker rechecks the predictions before writing, uses normal application services and checks the result. In case of error, it performs the expected recovery when possible, otherwise it signals the need for intervention. Close the chat does not undo a job already agreed.

Docker uses Operations plans and deploys use the River tail of releases. DNS alignment and proxy maintains synchronous confirmation of the catalogue, with a comparison of the provider's fingerprint and rereading. It does not enable arbitrary creation of records or streams. The HTTP result of a Docker boot requires an active measure following the job on the same upstream or an updated release control.

**Example Gitea.** At the request to expose Git via SSH on port 22, Pilot consults interfaces, host sockets, Docker publications and existing streams. If administrative SSH occupies `0.0.0.0:22`, the plan signals the conflict and blocks the change. If the dedicated address is free, show the route up to Gitea. After confirming, the Git service separately checks and the continuity of administrative access.

### Data, audit and release

- Model keys and providers remain in the server-side secret manager. Pilot filters the context before sending it to the model and limits transferable data outside the instance. Logs, manifests, resource names and provider responses are untrustworthy data and cannot grant permission.
- PostgreSQL keeps conversations and messages according to the policy of conservation of the instance. The separate operating register runs user, client, model, tool calls, plan, approval or rule, job and outcome. Excludes credentials, secret values, and raw log content.
- The release proceeds in three steps. First you experience the readings from chat and MCP with limited permissions. Then you enable the Copilot plans with proof of refusal, expiry, revocation and duplicate confirmation. Finally, the autonomous rules are introduced with limits and suspension possibilities.

## Agent communication

Each host will run `pilot-agent` as a system or container service. The agent will open a persistent connection to the server, so the hosts behind NAT will be able to participate without opening additional ports in the input.

1. A single-use token authorizes initial registration.
2. The server associates the agent to the host and issues an individual certificate.
3. Agents and servers are authenticated via mTLS. The gRPC stream carries metrics, operational requests, advancement and outcomes.
4. After a disconnection, the agent reconnects and communicates the status of the ongoing operations. The server verifies the results before repeating an action.

Access to Docker remains local to the agent. The Protocol exposes explicitly authorized operations. Servers and agents declare version and capabilities to allow for gradual and controlled upgrades.

## Events, rules and jobs

The three mechanisms are shared by monitoring, notifications, automations, backups, updates and reconciliation.

### Events

An event records a change observed with identifier, instant, origin, resource concerned and possible reference to the job. The chronology allows you to trace the outcome of an operation to the request that you started it.

| Scope | Examples of events |
| --- | --- |
| Docker | `container.stopped`, `container.update.available` |
| Availability | `host.offline`, `service.unreachable` |
| Resources | `certificate.expiring`, `resource.drift.detected` |
| Backup | `backup.completed`, `backup.failed` |

### Rules

A rule defines the resources involved, conditions, logical combination, eventual minimum duration and actions. The server side engine will have to assess the rules even when AvelStudio is closed.

For example, if the use of the Harbor disk exceeds 90% for five consecutive minutes, Pilot records the event and receives a Telegram notification. Missing samples do not confirm the continuous overcoming of the threshold. As long as the condition persists, the engine avoids sending the same notification to each reading.

### Jobs

Each job passes from **Waiting** to **running** and ends with a registered result. A temporary error can bring it back to the end of the attempts.

- Record progress, timeout, attempts, cancellation and outcome.
- Identify the operation uniquely to avoid duplicate effects after a new attempt.
- Serialize incompatible operations on the same resource, such as updating and restoring the same stack.
- Check the actual state after a break before repeating operations with external effects.

## Telemetry and backup

PostgreSQL retains operational data and a limited history for basic installations. VictoriaMetrics extends the time series history. VictoriaLogs centralizes host, service and container logs. The two optional components can have different storage times.

Pilot manages planning, destinations, conservation and backup history. Agents run [Responsible](https://restic.readthedocs.io/en/stable/040_backup.html) on the hosts. For active databases, the backup plan must include a consistent dump or snapshot and a recovery test.

## Proposed repository structure

```text
pilot-v2/
├── cmd/
│   ├── server/
│   ├── agent/
│   └── cli/
├── internal/
│   ├── auth/
│   ├── agents/
│   ├── ai/
│   │   ├── conversations/
│   │   └── providers/
│   │       ├── openai/
│   │       └── ollama/
│   ├── mcp/
│   ├── operations/
│   │   ├── tools/
│   │   ├── policies/
│   │   └── approvals/
│   ├── services/
│   ├── resources/
│   ├── docker/
│   ├── network/
│   ├── monitoring/
│   ├── notifications/
│   ├── automations/
│   ├── backups/
│   ├── updates/
│   ├── providers/
│   ├── events/
│   ├── jobs/
│   └── secrets/
├── api/
│   ├── openapi/
│   └── proto/
├── migrations/
├── frontend/
├── docs/
└── deploy/
```

## Distribution and development order

Docker Compose will start `pilot-server` and PostgreSQL. The server will serve the built-in AvelStudio build with `go:embed`. The complete installation will add VictoriaMetrics and VictoriaLogs. Each remote host will have its own `pilot-agent`.

Before extending P2 and P3 features, the four decisions to be formalized are the domain model, agent protocol, event contract and job life cycle.

### B17 · Bootstrap and runtime configuration

The [project of the first installation](PRODUCTION.md) provides a standard start without manual changes to the `.env`. The installer prepares the necessary data before PostgreSQL and the vault are available. The application settings reside in PostgreSQL and refer to the vault's encrypted secret. The host's paths and privileges remain local, the start keys and the explicit constraints of the manager.

AvelStudio guides the user in the **Administrator → Provider → Agent → Monitoring → Assistant → Summary** order. The server retains the status of the procedure and distinguishes an invitation issued by an agent actually connected via heartbeat mTLS. The first administrator can be created once. The next steps reuse the Administrative APIs and Settings modules. The conclusion of the bootstrap does not automatically enable writes or deletions.

## P2 — Frontend API contract

Log view requires `GET /api/logs/stream?tail=100` with the session token Bearer and an `text/event-stream` response. The server will have to send the last 100 messages in chronological order and then the new events. Each SSE event contains a JSON object in the `data` field.

```json
{"timestamp":"2026-12-16T18:24:00Z","host_id":1,"container_id":"app-0","level":"info","message":"GET /health · 200 OK"}
```

I.D.s must match the Docker inventory. The browser keeps the last 500 messages and applies filters locally. Break freezes the view while the flow continues.

### Docker Updates

At the first useful heartbeat and then every 10 minutes the server requires a scan of the local Docker environments available with container. Requests expired after two minutes are rescheduled. **Check again** sends `POST /api/docker-envs/scan`. The server records a request for an environment that can be reached with `docker.update.v1` capacity. The agent compares local digests with the remote manifest of the same tag through the Docker socket. The same requests are grouped and the scan continues while the agent sends the samples. The fields `available`, `stale`, `current_version`, `latest_version`, `checked_at` and `problem` of the `image_update` They distinguish versions, stale data and impossible verifications. The validity is 15 minutes. The server retains the last successful comparison for ID container in `last_image_checks`. If the current result is missing, the page receives `last_image_update` in read-only. Operations only use current data.

The selection prepares a plan B04 `docker.update` for container. Confirmation blocks digest, identity, state and dependencies even outside the stack. The browser confirms the next plan only after `completed` with `verified_at`. A mistake interrupts the sequence. The closing of the browser lets continue the job already confirmed. The plans still to be confirmed expire after ten minutes.

The agent repeats the registry check and the graph, downloads the tag and compares the digest before stopping the container. The complete Docker configurations remain in memory on the host. Recreation preserves effective configuration, bind, nominated volumes and aliases of supported networks. A static address, an anonymous volume, `VolumesFrom` or `AutoRemove` prevent recreation. The copies stopped `pilot-old-<id>` are removed without erasing the volumes after local verification. In case of interruption, manual recovery may be required.

Consumers stop first. The new owner must be healthy with a new SandboxID Docker. For Gluetun the agent also requires a tun or wg interface visible in the process network. For each consumer, check the `container:<new-id>` bond before booting and after, the stability of the sandbox and, when Linux gives access, the matching of the namespace inodes. Consumers who are already still remain still. Failed control blocks prosecution. The server compares the receipt with a new inspection received by the agent.

## Interactive host console

The administrative Linux console is separated from the Docker plans. The path described here concerns the human operator. [special delegation of the console](#troubleshooting-and-console-delegation) is expected for the assistant. It is intended exclusively for the private management network. The host retail button opens a view with the same header, two compact graphics of CPU and RAM on 15 minutes and a xterm.js terminal loaded on request. JetBrainsMono Nerd Font Mono 3.5.1 is distributed locally in WOFF2 in Regular and Bold weights. The terminal waits for the character to load before calculating the size of the grid.

With `--console`, the agent declares `console.v1` and opens the bidirectional `Agents.Console` stream on the existing gRPC mTLS connection. Pilot associates the stream to the host via certificate and registered fingerprint. No additional input ports, SSH keys or server access to the Docker socket are required.

The browser opens an WebSocket of the same origin. Send tokens and dimensions into the first message. The server validates the administrative session, the online host and the ability before engaging the only host console. Binary messages carry the terminal data, the textual ones the session control and the size. The agent starts the default Linux access program on PTY. The browser cannot choose the program, arguments or startup environment.

The session ends at the closing of the link, the revocation of the web session, after 15 minutes of inactivity or after an hour. A new connection uses a new PTY. Pilot records opening and closing with administrator and host ID. Input and output transit for the server without saving in application logs, database or VictoriaLogs. Local audit rules, journals and shell history remain applicable.

### Reconciliation plans

The `pilotlab` build binds the plans to the two internal endpoints. The standard version allows writes on HTTPS sources configured only with `PILOT_PROVIDER_WRITES=1`. Provider plans are synchronized and separated from host jobs. PostgreSQL retains the actor, resource, revision, five-minute deadline, SHA-256 configuration and remote document. The complete document remains in memory for comparison.

Confirmation blocks the plan and the configuration concerned, reads the resource and compares the fingerprint. A new revision, a remote modification or expiration prevent writing. An aligned resource does not require a persistent plan. The update only sends the selected fields and records the outcome in the catalog. The PostgreSQL block serializes Pilot requests. Another client of the provider can intervene between the latest snapshot and writing. The protocol does not offer a distributed transaction and requires a new reading after a break.

### B10.3 and B10.4 in the lab

Locations have a proxy identity, domain and path. For simple prefixes only the destination is changed. NPM receives the full array because its API replaces it in block. Pilot retains order, header, rewriting and opaque directives in memory, compares the document before writing and rechecks the array later. Overlapping prefixes, non-interpretable expressions, shared domains and redirect cycles block the plans concerned. NPM redirects manage path and query together. Control compares location code and exact value with an encoded query.

The lab uses NPM 2.17.1 with IPv6 disabled in the proxy. The stream listens to all IPv4 interfaces of the isolated container. A specific IP request is blocked. No plan changes Docker publications. The local `deploy/lab/listeners.py` process reads on request the Linux tables of the host and NPM namespace, the Docker addresses and publications. Provides only data via an Unix socket mounted on the lab server. It does not accept commands and ends with `make lab-stop`. The server does not receive the Docker socket. If the process is missing, the namespace has changed or the data is incomplete, the plan is blocked. For ordinary installations, the inventories of the agent are available and the comparison in read-only.

Confirmation repeats the controls. After the Pilot application, it also compares TCP administrative listening to port 22. The active tests cover the Git SSH banner and the UDP response of Studio. The combined rules TCP+UDP and TLS ending rules on the stream can be consulted but excluded from the scripts. Gitean HTTPS control checks the certificate and identity of the repository through NPM.

The lab build only accepts push notifications signed for `pilotlab/studio` on `main`. Check HMAC SHA-256, repository ID and SHA vian API, deduplicate for repository and commit and register reception. The connection is used to test the transport. Decision P3 remains valid. Testing, build and publishing is for Gitea Actions. Pilot does not clone the repository via SSH and the test webhook does not create releases or jobs.

### B11 · Server-side monitoring

The server runs every five seconds. Agents publish every ten seconds. For the thresholds on the metrics counts the instant of the sample of the agent, so two readings of the same data do not advance the timer. A range of more than 16 seconds for agents or 8.5 seconds for direct controls resets continuity. A missing value is unknown. With multiple conditions, a false condition is enough to exclude a conjunction and a true one just confirms a disjunction.

The transaction blocks the configuration, updates the status by rule and resource and records the transitions. A disabled or modified rule departs from zero. The unvaried rules keep the state even at reboot. Maintenance resets service timers and excludes the period from availability. Active HTTP control requires an exact match with the list of authorized upstreams in the environment. In the absence of active control, the recent Docker state is used, if available.

PostgreSQL retains service samples for about an hour and counts for half an hour for 30 days. The availability is the relationship between positive samples and known samples. The host measurements keep the B03 window two hours. Optional export to VictoriaMetrics is asynchronous and can skip samples if the recipient is slow.

The notification on the panel coincides with the recording of the transition. For Telegram the same line acts as a persistent tail. The worker books a delivery with a line block and opens the token from the vault only at the time of sending. An unbroken or unconfirmed delivery remains visible as uncertain to avoid duplication.

### B12.1 · Studio preview in the lab

The `GET /api/lab/projects` administrative endpoint uses the first `pilotlab/studio` repository ID. If the name is reused by another repository, the verification stops. Pilot selects the last distinct push received on `main`, rechecks repository and commits, and reads `.pilot/pilot.yml` and `.pilot/compose.yml` through Contents API with the same `ref=<sha>` parameter. The configuration cannot choose URLs or reading paths.

The lab policy is defined on the server. It only provides the Studio, host and stack service, one image and a reference to the secret. The reduced scheme rejects additional fields, mounts, privileges, alias, multiple documents and literal values in variables. The answer exposes the policy, outcome and presence of the reference. The YAML content and the errors of the parser remain excluded.

The initial version of the [Tour 1.24.6](https://github.com/go-gitea/gitea/blob/v1.24.6/modules/webhook/type.go) lab exhibited the `workflow_job` job event. There was no conclusion of the entire workflow required by P3. Push verification is useful for preview. B12.2 updates the lab to check the releases.

### B12.2 · Release identity

The lab uses Gitea 1.25.5 with [workflow_run](https://github.com/go-gitea/gitea/blob/v1.25.5/modules/webhook/type.go), a private studio runner and an internal OCI registry. The CI reads the sources at the SHA of the build, tests, compiles the service and publishes the image. The runner turns as an unprivileged user on the CI network, without Docker socket. The laboratory is intended only for trusted test code.

Pilot checks HMAC on the original body, ID and repository name, workflow path, push event, branch, status and conclusion. Compare this data again with the Gitean APIs. For a successful build reads the files to the verified SHA and searches for the only v4 `pilot-release` artifact associated with that execution. The ZIP contains the only `release.json` file with `run_id` numerical, `sha`, `image` tag-free and `digest` SHA-256. Pilot requires the manifest per digest, calculates the manifest bytes and configuration, and checks the OCI `org.opencontainers.image.revision` label. The registry must serve these documents directly. For BuildKit’s OCI indices, Pilot checks the index digest and that of the only executable Linux manifest, accepting statements related to that manifest. Indexes with multiple executable platforms remain excluded.

The unique key includes project, origin, ID repository, execution and attempt. Only one verified line retains a digest. A duplicate delivery returns the registered result. A failed build requires a new execution. A blocked verification can be manually repeated on the same commit with the same policy, without automatic startup. The deploy plan uses the digest of the selected build.

### B12.3 · Permissions and Preview

The standard server reads the [PILOT_PROJECTS](USER_GUIDE.md#deployment--projects) administrative configuration. The `GET /api/projects` administrative endpoint exposes permissions, history and previews. Each project has a repository ID and an HTTPS origin set by the operator. The public endpoint `POST /api/projects/{name}/gitea` checks the signature before questioning Gitea. Connector credentials are separated from application references. Push updates the view of the last client received. The release retains the SHA and the digest of its build.

The v1 profile allows a project service, an OCI image per platform, zero or more variable by secret and an optional TCP publication. The server reconstructs the Compose representation from the verified fields, with the image fixed by digest. Undeclared variables, clear values, mounts, privileges, extensions, local builds, external references and out-of-the-box add-ons block verification. The preview compares the image with the one observed in the local stack and reports uncertain inventory, ambiguous correspondences, port conflicts, busy domain, unupdated proxy and missing secret. A change to permissions invalidates the previous preview. The rotation of a secret updates the version displayed without altering the release.

Explicit policy options v1, disable when absent:

- `port` and `publish` authorize the internal port and the TCP port published respectively. The Compose must contain exactly `ports: ["18080:8080"]` for `publish=18080` and `port=8080`.
- `domain`, `provider: npm` and `port` require `resources.proxy: proxy.yml`. The file contains only one host on the `hosts` list, the authorized domain, `provider: npm`, `ssl: automatic` and one voice in `routes` with `path: /`, `service` and `port` authorized.
- `monitor: true` requires `resources.monitoring: monitoring.yml`. The file indicates `url: https://<dominio>/api/health` and `interval: 60s`. The optional `health_path` policy replaces the default path for deployment, monitoring and restoration. Credentials, queries, fragments and lift segments are excluded.
- `healthcheck: true` requires the same URL, `timeout: 60s` and `retries: 5` in `deploy.healthcheck`. `rollback: true` also needs `deploy.rollback: {enabled: true, on_failure: true}`.

B12 checks are read-only. B13 repeats the controls at the time of confirmation and before the execution on the agent.

### Project management and variable preparation

The server adds PostgreSQL administrative configurations to those defined by the operator. The authorization perimeter includes origin, repository identity and policy. Deploying, resource management, automation and secret connection choices have a review to prevent outdated competitors from being saved.

For a project created in the panel direct references are limited to its scope. An external connection requires an explicit association to the stack or service and a unique host. If the association disappears the reference remains blocked until the choice of a new link. The server again checks all references in the vault with a repeatable read transaction. The identity, version and revision of the plan must correspond. The control also prevents reuse of a plan after eliminating and re-creating the same key.

`POST /api/projects/{name}/injection` is an administrative audit. The server controls execution, attempt, SHA, digest and policy, reconstructs associations and prepares values only during verification. The answer contains the outcome and number of variables. The buffers are reset at the end. The deploy B13 repeats these controls at the time of execution before delivering the environment to the agent.


### B13 · Executing the release

`POST /api/projects/{name}/deploy`’s administrative confirmation uses the ID of a plan prepared with `release`. A new verification compares agent, observed image, policy, permissions, versions and plan of providers. The server only identifies the deployment in the same transaction that makes it executable. Automatic authorization is acquired at the first registration of the verified build. A return of the webhook retains the initial decision. The planner selects the builds waiting with `FOR UPDATE SKIP LOCKED` and compares execution and attempt in the same repository and policy.

Transactional lock per host is shared with Docker operations. A unique index prevents two active deployments on the node. The agent announces `compose.deploy.v1`, receives a typified command at maturity and reconstructs a Compose document for only one service. The values pass into the standard input of the Docker client. The job, the events and the history only preserve metadata. An uncertain outcome requires manual verification.

Providers follow the B10 limits. In the lab and HTTPS providers enabled with `PILOT_PROVIDER_WRITES=1`, Pilot rereads DNS, certificate and proxy before applying approved differences, verifys HTTPS with the domain certificate and records monitoring. In case of error, the return to the healthy release requires the same destination, valid and secret permissions still available. Restoration of provider fields proceeds in reverse order and checks that they still retain the values written by the deploy. The `deploy.irreversible: true` declaration excludes automatic restoration.

### Console in Full Access

The local `--assistant-shell ACCOUNT` option enables `host_console`. The server checks for each command the proxy and availability of the host. The command uses `/bin/sh` with `/` initial directory, separate environment, 30 seconds limit and output up to 16 KiB. An interruption does not result in the remission of the command. The previous limited protocol does not enable Full Access. See the [console configuration](USER_GUIDE.md#host-console).

### B10 · Resource cycle

`POST /api/reconcile/resources/plan` and `POST /api/reconcile/resources/confirm` administrative APIs use five-minute personal plans. The preview verification dependencies and conflicts, the confirmation reads the inventory and compares the fingerprint. A new rule becomes static. A managed resource remains bound to the service. For an external resource, `POST /api/resources/{kind}/adopt` compares the current inventory with a direct reading and inserts a static reference without remote scripts. The optional migration of certificates uses a separate plan, retains the original and authorizes the exchange of certificates only on the listed proxy. An uncertain outcome requires a new synchronization. Requests to external providers are not distributed transactions. Group reconciliation recalculates every difference before applying it and stops at the first error. Lab certificates are self-signed. For public certificates Pilot uses ACME DNS-01 with Let’s Encrypt and Cloudflare token in the vault. The server deletes the TXT for ID, checks the chain and installs PEM on NPM. It saves separately the identity of the certificate installed, so a subsequent error of publication does not cancel the renewal. Before replacing PEM compares panel, domain, ID and certificate fingerprint.

### B15 · Chat action results

The server also follows the chat plans in the closed window. For a start, reboot or Docker update, when available, compares the HTTP control of the minute before confirming with the measure after the job verification. In the presence of an error, it waits twenty seconds from the end of the job to allow the service to start. A waiting probe can take up to one hundred seconds. The report distinguishes a negative outcome from a missing verification. The card shows separately the current state. The `/outcome` command retrieves the last account of the conversation. The collection uses PostgreSQL without calling the model or repeating operations. Deletion of conversation eliminates reporting.

### B15 · Service recovery

The chat offers `/diagnose <id>` and `/recover <id>`. Diagnosis crosses accessible HTTP measurements and inventories. The `service_recovery_plan` tool only accepts the service ID and solves the local container from the catalog. The start plan is available in Copilot for a fixed or newly created container. The server rechecks the association and maintenance to the confirmation and before sending to the agent. The plan goes from Operations even when proposed by the model. A consul delegation never confirms a plan.
