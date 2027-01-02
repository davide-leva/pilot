# Pilot user guide
[Italiano](USER_GUIDE.it.md) · [Install Pilot](../README.md#quick-start) · [Latest release](https://github.com/davide-leva/pilot/releases/latest) · [Technical reference](REFERENCE.md)

Start with one Linux host. Once it appears in **Overview**, you can explore its network, inspect containers and decide which services to monitor. Screenshots use sample data from the current development build. Available controls depend on your version, permissions and connected agents.

![Overview with one reachable Docker host and two services](assets/guide/dashboard-en.png)

| What do you want to do? | Go to |
| --- | --- |
| Set up Pilot | [First login](#initial-setup) · [Connect an agent](#connect-an-agent) · [Overview](#overview) |
| Explore infrastructure | [Hosts and files](#inventory) · [Network](#network) · [Proxmox VE](#proxmox-ve) · [Docker](#docker) |
| Make a service available | [Publication](#publish-a-service) · [DNS, proxies and certificates](#resources) |
| Investigate an incident | [Dependencies](#dependencies) · [Monitoring](#monitoring) · [Activity and logs](#activity) |
| Ship a release | [Secrets](#secrets) · [Git and deployments](#projects) |
| Administer Pilot | [Assistant and MCP](#assistant-and-mcp) · [Backup and restore](#backup) |

## Initial setup

1. After [installing the server](../README.md#quick-start), open [Pilot](http://127.0.0.1:8090) on the server. Enter the setup code within ten minutes and set the password for `admin`. If it expires, run `docker exec pilot /pilot-server setup-code` on the Docker host. This replaces the previous code.
2. Keep two-step verification enabled to protect your account. Scan the QR code with an authenticator app and store the eight one-use recovery codes separately. Manage this later under **Settings → Administrator**.
3. Connect the providers you need or skip them. Add an agent, confirm the URL and time zone, then choose your notification channels. Use **Send test** to check delivery.
4. Configure the optional assistant or skip it. Review the summary and open the dashboard. After creating the administrator you can leave the wizard and resume later.

**Already see a login form?** Use the existing administrator credentials. For two-step verification, enter the six-digit code or use a recovery code. Sign out from the top bar when finished.

**Moving from Pilot Old?** In 0.1.x builds with migration support, load `config.yml` at the provider step. Verify each destination before connecting. Later, import `services.yml` under **Settings → Monitoring → Services**. Review the Docker links. Importing adds catalog entries and skips existing domains without changing live DNS or proxies. [Migration limits](REFERENCE.md#migrating-from-pilot-old-01x-only)

## Connect an agent

An agent is the program that reports a host’s metrics to Pilot. [Install the package](../README.md#2-connect-an-agent) on each host, including the Pilot server if you want to monitor it.

![Agent setup with server address, startup options and deployment folder](assets/guide/agent-registration-en.png)

1. Open **Settings → Agent** or use the wizard. Enter the Pilot server address as seen by this host. The default port is `8091`. For another machine, set `PILOT_AGENT_BIND_IP` to the server’s private IP in its `.env` and rerun `docker compose up -d --wait`. Keep this port private.
2. Leave **Automatic start (systemd)** on for a persistent service. This uses sudo and runs the agent as root. Enable the Linux or AI console only if needed. The deployment folder defaults to `/docker`.
3. Select **Generate command** and run it in Bash on the host. The invitation works once for ten minutes. Keep it and your shell history private.
4. Wait for **Connected**. **Registered** means the server issued an identity and is waiting for the first report.

For **IaC**, copy the reusable registration token from **Settings → Agent** as admin. Store the entire value in your secret manager and inject it as `PILOT_AGENT_TOKEN`. Run this as root on each new host, with shell tracing disabled. Replace the server address with your own.

```sh
if [ ! -s /var/lib/pilot-agent/identity.json ]; then
  printf '%s\n' "${PILOT_AGENT_TOKEN:?}" | /usr/bin/pilot-agent --systemd --server pilot.example.org:8091 --register
fi
```

**Rotate token** invalidates the previous value for new registrations. Update your IaC secret after rotation. Existing agents keep their identities. Pilot registers `apps.avel.space` as `apps`. Use distinct short names across domains to avoid ambiguous deployment targets.

In **Settings → Agent**, choose **Update all**. Review the online, compatible agents without pending updates and their repositories, then confirm. Pilot reports the number of queued requests and any errors by host. Check the installed version on each row.

**No IP or version?** Run `systemctl status pilot-agent` and `sudo journalctl -u pilot-agent -n 30` on the host. Check the server address before registering again. [Troubleshooting](REFERENCE.md#registered-agent-with-no-ip-or-version)

**Retiring a host?** Verify the host ID before removing the agent. Removal revokes access and preserves history. Stop the local service separately with `sudo systemctl disable --now pilot-agent`. A new registration gets a new identity.

## Overview

- **Find anything quickly.** Press **Ctrl+K** or **⌘K**, type a host, domain, container or page name, then use the arrows and Enter.
- **Build your dashboard.** Choose **Customize**, add indicators or panels, drag them into place and resize from the edges. Use each gear to filter its data. Try a CPU chart for one host over the last hour. **Save** keeps the layout across devices. Esc discards edits.
- **Catch up.** The bell shows the last 100 monitoring events. Filter alerts and recoveries. Use the moon or sun for the theme and Settings for language and integrations.

## Inventory

Choose a host in **Infrastructure → Network** or **Docker**. Check when it last reported, then compare CPU, memory, disk, traffic and linked services. If Docker is unavailable, the agent can still report Linux metrics. Check the timestamp before relying on an old container list.

### Host console

Enable **Linux console** on the agent, open **Console** on the host and sign in with Linux credentials. Commands run on that machine. Only one session is available per host. Use `exit` to finish. [Console requirements](REFERENCE.md#linux-host-console)

### Files

![File explorer on the left and shared work area on the right](assets/guide/files-en.png)

1. As an administrator, open **Files**, select regular files and add them to the work area. The work area holds your selection across hosts.
2. Choose the destination host and folder. Create a folder if needed. Pick **Copy here** to keep the originals or **Move here** to remove them after verification.
3. For a local copy, select items in the work area and choose **Download ZIP**. Clearing the selection leaves the files on disk.

Both agents need file support. The administrator can restrict the visible directory with `PILOT_FILES_ROOT`. Existing files are protected from overwrites. [Transfer limits](REFERENCE.md#files-and-workspace)

## Network

Open **Infrastructure → Network**. Select a detected network or use filters to narrow the map to a subnet. **Interfaces** shows addresses. **Traffic** lets you compare data sent and received.

![Topology with a router and a Linux host awaiting a manual link](assets/guide/topology-en.png)

- **Topology** shows detected hosts and Proxmox guests. Use **Edit topology** to add a switch, drag devices into place, change host types and connect nodes. Save the layout. Manual links describe the cabling without configuring the devices.
- **Shared networks** helps you find hosts on the same subnet. Check the interface and prefix when two networks use similar addresses.
- **Ports** shows what is listening. Choose a host and TCP or UDP, then search for a number or container. Check the last reading before assigning a free port.

![Port list showing occupied ports and free ranges for one host](assets/guide/ports-en.png)

### Router

Connect one router in **Settings → Provider → Router** using its private IPv4 address. For FRITZ!Box enable TR-064 and use a local account with settings access. For TP-Link Archer NX200 use the local panel password. Verify and import, then open **Network → Router**.

Review connected devices, leases and forwarding rules. Refresh if the last reading is old. On supported NX200 firmware, reserve an IP for a device or edit an existing NAT rule. A reservation takes effect when the lease renews. Check forwarding separately. FRITZ!Box can restrict edits to the Pilot machine’s LAN address.

## Proxmox VE

1. Under **Settings → Provider → Proxmox VE**, name the source and enter the HTTPS address of a node, for example `https://pve.example.org:8006`.
2. Provide the API token ID and value. For a private certificate authority, add its public PEM certificate. Choose **Verify and save**.
3. Open **Infrastructure → Proxmox VE**. Filter by resource type or search for a name or VM ID. If you see only nodes, check permissions for both the user and the token.

![Proxmox inventory grouped by source with node, VM, LXC and storage filters](assets/guide/pve-en.png)

**Monitor capacity.** Add node, guest and storage panels to Overview. Filter by source and node. A dash means the measurement is unavailable. Use **Sync** for a fresh reading.

**Manage a guest.** An administrator can enable VM and LXC management on each source. Open the guest and review affected services before starting, shutting down or restarting it. Depending on permissions, you can inspect history, adjust CPU, RAM and startup order, create backups or manage snapshots. Restoring a snapshot can discard later changes.

For planned maintenance, confirm the guest’s agent association in the topology first. Pilot takes a snapshot before restarting and checks the linked services afterward. If the task times out, check Proxmox before trying again. [Required permissions](REFERENCE.md#manage-pve-virtual-machines)

## Docker

Open **Infrastructure → Docker** and choose a host. A Compose stack groups related containers. Open one container to see its image, status, restarts, storage, ports and logs.

![Running app container with controls and configuration](assets/guide/docker-en.png)

| Task | Steps |
| --- | --- |
| Start, stop or restart | Choose the container or stack, select the action and check every name in the confirmation. Follow the result in Activity. |
| Check shared networking | Open **Network dependencies**. If containers use another container’s network, stop the dependents first. Start the owner and wait for it to be healthy before starting the others. |
| Manage storage | In **Volumes**, select a host and check usage. Inspect mounts and references. You can create local volumes. Back up data before permanently removing an unused volume. |
| Update images | In **Operations → Updates**, review the comparison, select running containers and confirm the plan. Keep the page open and check the new containers afterward. |

> **Before an update**, move persistent data to volumes or bind mounts. Replacing a container loses files in its writable layer. The update reuses the current Docker configuration. To apply changed Compose settings or secrets, use a deployment.

## Publish a service

Suppose Studio runs at `http://10.0.1.1:8080`. You want people on your network to open `https://studio.example.com`. DNS should point to the proxy at `10.0.0.2`. The proxy forwards requests to Studio. Visitors need access to that private IP.

**First, connect NPM and at least one DNS provider** under **Settings → Provider**.

- **Cloudflare** needs the zone name and a token with Zone Read, DNS Read and DNS Edit for that zone.
- **Technitium DNS Server**. Enter the panel URL without `/api`, the Primary or Forwarder zone name and an API token with **View**, **Modify** and **Delete** permissions on that zone. Prefer HTTPS. Pilot manages DNS-only A, AAAA and CNAME records. Keep the `pilot-…` comment that identifies records created by Pilot. Let’s Encrypt must be able to resolve the challenge TXT record in public DNS.
- **Nginx Proxy Manager (NPM)** needs its HTTPS panel URL, login and permission to manage proxies and certificates. Enter the proxy IP alone in **Proxy IP**. Check that NPM can reach Studio.

In **Settings → Provider**, enable **Domain** for service records and new static records. Enable **ACME** for DNS-01 issuance and renewal. For example, select Domain on Technitium and ACME on Cloudflare. You can enable either scope on both providers. Each selected zone must cover the name. Pilot writes the same challenge to every ACME provider and removes it after validation. Leave both scopes off for read-only access. Existing connections keep both scopes after the upgrade.

**Resources → DNS records** lists all records from both inventories, including external records. Search by provider or name. Changes to an existing row affect only its provider. Changing scopes does not move or delete existing records. Republish a service to add missing records on a newly enabled provider. After a partial publication, check each provider and retry publication to complete the missing steps.

![New service dialog for Studio with a domain, external destination and TLS enabled](assets/guide/publication-en.png)

1. Choose **Infrastructure → Services → New service**. Enter the name and domain. Choose an external destination or a Docker container. You can also start from a published TCP port.
2. Enter the destination URL without a path. Enable TLS for HTTPS and WebSocket if the app needs it. Pilot can reuse a matching certificate or request one from Let’s Encrypt using DNS verification.
3. Under **Monitoring**, set a check path such as `/health` and the expected HTTP codes. Under **Advanced**, add any paths, extra names, redirects or TCP/UDP streams you need. Extra resources require appropriate write permissions.
4. Review the addresses before **Create and publish**. This changes live provider settings. Open the domain and inspect **Dependencies**. If DNS failed after proxy creation, reopen the saved service and use **Configure DNS and Proxy**.

**Change or remove a service.** Edit the destination and save the proxy update. For removal, review the listed DNS record and proxy. Pilot keeps containers, certificates and pre-existing resources. If only part succeeds, retry removal from the saved service.

## Resources

Use **Resources** to inspect DNS records, proxies, paths, redirects, TCP/UDP streams and certificates. Check ownership before editing.

| Origin | How to make changes |
| --- | --- |
| Managed | Edit the linked service so its proxy follows the new destination. |
| Static | Edit the expected configuration in Pilot. Use **Reconciliation** to compare it with the provider. |
| External | Inspect the existing resource. **Take management** records it as static after verification. Write permissions stay the same. |

In **Reconciliation**, choose **Apply desired state to all providers** to refresh inventories and preview changes across all providers, regardless of table filters. Pilot includes writable static and service resources and lists exclusions. Service writes require `PILOT_PROVIDER_WRITES=1` and NPM requires HTTPS. DNS records follow the **Domain** scope. Missing resources are not recreated. **Group Preview** still covers only visible static changes.

Review each difference before confirming a single change or a group. A group stops at the first error and keeps successful changes. **Delete on the provider** removes the live resource. Static resources require no additional settings. [Provider permissions](REFERENCE.md#write-access-to-configured-providers)

In **Certificates**, request a single name or wildcard. Pilot renews certificates it issues through DNS-01. Use **Renew certificate** for early renewal. For an imported certificate, **Migrate to DNS-01** shows which proxies can switch. Review exclusions before confirming. The original certificate remains in NPM.

## Dependencies

Open **Infrastructure → Services** and choose the affected service. Select each step to inspect its details.

![Studio has healthy dependencies and HTTP 200 on the domain, but the application returns HTTP 502](assets/guide/dependencies-en.png)

**What would you check first?** Studio’s domain responds with HTTP 200 and its container is active. The application check returns 502. Open **Availability → Configure checks**, verify the application path, then read the container logs at the time of the failure. A running process can still fail to serve requests.

If DNS points to the wrong address, compare it with the proxy IP. If the certificate is invalid, check the domain and expiry. If the host is offline, check the agent first.

## Monitoring

Open **Operations → Monitoring → Services**. Choose 24 hours, 7 days or 30 days. Green means available, orange indicates interruptions and grey means missing data. Maintenance and missing samples are excluded from the percentage.

![Service availability over 24 hours with brief interruptions for Studio and Cloud](assets/guide/monitor-en.png)

- **Configure checks** in the service details. Set the path, expected HTTP codes, interval and failure threshold. Degraded can mean a dependency failed. Offline indicates a connection problem. Error can indicate an unexpected response or invalid certificate. Unknown means Pilot lacks recent data.
- **Host and traffic** shows the last two hours. Select one interface to investigate a spike.
- **Rules** can watch services, hosts, containers and certificates. Try a host disk alert above 90% for 300 seconds. Preview the message, choose a channel and save. Check **Notifications** for the alert and recovery. Telegram, Gotify and webhooks need [channel settings](REFERENCE.md#optional-channels) and [tokens](REFERENCE.md#external-notifications).
- **Maintenance** pauses checks. Choose **Enable maintenance** on the service, set the duration and end early if needed. Eligible Pilot-managed proxies show visitors an HTTP 503 page immediately. Warn users first so they can save work.

### Automatic service recovery

Disabled by default. For a service that can safely restart, an administrator must [authorize the exact URL and container](REFERENCE.md#automatic-service-recovery). In **Recovery**, verify the host and ID, choose the failure count, minimum wait and channel. Use **Suspend** to prevent future restarts. Review the history and both HTTP checks. A replacement container needs fresh authorization. Keep Pilot and administration services excluded.

## Activity

![Activity filters and results of a deployment and a Docker task](assets/guide/activity-en.png)

**Operations → Activity** records host checks, Docker jobs, deployments and other changes. Filter by name, type or status. Expand a row to see the outcome. A confirmed job may continue after you close the page. Check its result before repeating it.

**Operations → Log** combines live Linux journal and Docker messages. Filter by host, source and Compose service, then search for the error. Optional [VictoriaLogs](REFERENCE.md#optional-history-with-victorialogs) provides older logs. [VictoriaMetrics](REFERENCE.md#optional-channels) stores longer metric histories. Check for sensitive data before sharing logs.

## Secrets

In **Deployment → Secrets**, choose **New secret**. Set the scope to `studio` and name to `database`. Enter the password only in the value field. Use the reference `secret://studio/database` in configuration. You cannot read the value back in the browser.

Link the secret to the destination stack or service and the required environment variable. Rotation changes the value while keeping links. Deploy again to apply the new version. Remove all links before deleting a secret.

## Projects

Choose **Gitea** or **GitLab** in **Settings → Provider**. Open the current provider to switch. Pilot keeps imported projects and their history associated with the original provider. See [GitLab setup](REFERENCE.md#gitlab) for tokens, webhooks and CI jobs.

![Repository view with the Studio project linked to the main branch and production environment](assets/guide/pipeline-en.png)

1. **Prepare the repository.** Add [pilot.yml](examples/bank/.pilot/production/pilot.yml) and [compose.yml](examples/bank/.pilot/production/compose.yml) under `.pilot/production/`. Check the host, stack and volume paths. Only authorize trusted repositories because mounted directories can expose host files.
2. **Import.** In **Deployment → Repository**, search by name, choose Import, branch and environment. Clear automatic deployment for a manual first release. Import alone leaves containers untouched.
3. **Connect builds.** Open **Projects**, choose the project and register its webhook. **Check build on GitLab** or **Check build on Gitea** looks for a verified release without starting deployment. If none appears, check the branch and [release artifact](REFERENCE.md#recover-a-build-from-gitea).

![Studio project summary with build check, permissions, secrets and deployment plan](assets/guide/project-en.png)

4. **Review and deploy.** Link secrets and authorize the host in **Permissions**. Select a verified build and choose **Check and distribute**. Check the image digest, secret versions and provider changes. Confirm within five minutes. Follow **History** and verify service health.
5. **Choose the next release.** Enable automatic deployment in Permissions for future verified builds. Use the environment import option for staging. Disconnecting and deleting a project removes its Pilot history and permissions. The repository and running stack remain.

Rollback depends on a compatible healthy release. It does not restore volume data. Back up data before irreversible migrations. [Deployment requirements](REFERENCE.md#deploy-a-verified-build)

### Deployment variables

Declare plain inputs in `.pilot/production/pilot.yml` and reference them in the service’s Compose environment. See the [manifest example](REFERENCE.md#deployment-variables). Import or update the environment, then open **Deployment → Projects → Summary → Deployment variables**. Complete the fields and choose **Save variables**. The next manual or automatic deployment uses the saved values. Redeploy the current release to apply changes immediately. Keep credentials in **Secrets**.

## Assistant and MCP

Enable the assistant in **Settings → Assistant** if available. Choose guided local answers, Ollama or OpenAI. Check usage limits and where data goes before connecting a model. [Server configuration](REFERENCE.md#chat)

Open **AI** and ask “Which hosts are online?” Use `@` to select a resource, `/` to see commands and `/tools` to list available actions. Try `/diagnose 1` with your service ID. Check source timestamps and reopen saved conversations from history.

| Mode | What to expect |
| --- | --- |
| Read access | Inspect status and run diagnostics. Start here. |
| Operations | Review proposed actions, such as `/stack 1 restart studio`. Check the host, affected containers and downtime before confirming. |
| Full Access | Pilot can act immediately and run shell commands on every enabled host. Output can reach the model. Use **Revoke** to return to reading. |

**Interrupt** stops the current request. Changes already made remain. Avoid sharing credentials. For an external client, [configure MCP separately](REFERENCE.md#mcp-with-delegated-access). Grant only the resources needed. Clients can read and prepare authorized plans, while confirmation and shell access stay outside MCP.

## Backup

1. Open **Settings → Backup and restore → Create backup**. Enter a unique passphrase of at least 12 characters twice and confirm with your administrator password.
2. **Download** the encrypted archive off the server. Store the passphrase separately. Use **Verify** to check the archive.
3. For this installation, select a saved archive or import a known `.pilot` file. Wait for operations to finish. **Restore** replaces Pilot’s state and may reactivate old credentials and automation. Enter the passphrase, current password and `RIPRISTINA`. Leave the page open and sign in with the restored credentials after restart.

Pilot saves a safety copy before restoring. The archive covers the database, vault key and agent certificate authority. Back up `.env`, Compose configuration, agent identities and application data separately. For a new installation use the [terminal recovery procedure](BACKUP.md#from-the-terminal).

[Back to the guide](#pilot-user-guide) · [Build and run locally](REFERENCE.md#build-and-run-locally) · [Technical reference](REFERENCE.md)
