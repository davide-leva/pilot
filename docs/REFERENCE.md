# Pilot technical reference

[English user guide](USER_GUIDE.md) · [Guida in italiano](USER_GUIDE.it.md) · [Installation](../README.md)

| Area | Procedures and configuration |
| --- | --- |
| Server | [Local build](#build-and-run-locally) · [Setup](#initial-setup) · [Agents](#connect-an-agent) · [Backup](BACKUP.md) |
| Infrastructure | [Overview](#customize-the-overview) · [Inventory](#inventory) · [Proxmox VE](#proxmox-ve) · [Network](#network-devices-and-topology-links) · [Files](#files-and-workspace) · [Console](#linux-host-console) |
| Services | [Publication](#publish-a-service) · [Providers](#services-and-providers) · [Write access](#write-access-to-configured-providers) · [Certificates](#migrate-an-external-certificate) |
| Docker | [Volumes](#docker-volumes) · [Commands](#docker-commands-and-shared-networks) · [Updates](#docker-updates) |
| Operations | [Activity](#activities) · [Logs](#live-logs) · [Monitoring](#monitoring) · [Recovery](#automatic-service-recovery) |
| Deployment | [Secrets](#deployment--secrets) · [Projects](#deployment--projects) · [Builds](#deploy-a-verified-build) |
| Integrations | [Assistant](#assistant-and-mcp) · [AI console](#host-console) · [MCP](#mcp-with-delegated-access) |

[Architecture](ARCHITECTURE.md) · [Production](PRODUCTION.md) · [OpenAPI](../api/openapi/pilot.yaml) · [Releases](RELEASE.md)

## Build and run locally

Install Docker Compose, a Go version compatible with `go.mod`, Node.js with npm, Make and OpenSSL. The `@avel/ui` package is included in `frontend/vendor`. `npm ci` does not need to reach Gitea. The web build precedes Go compilation because the server incorporates `frontend/dist`.

```sh
npm ci --prefix frontend
make up
curl -fsS http://127.0.0.1:8090/api/health
```

Use Node.js 24 as in CI to run the TypeScript tests with `npm test --prefix frontend`. Run `npm run typecheck --prefix frontend` to check the application and tests. The production build runs this check before Vite bundles the frontend.

To update `@avel/ui`, run `npm install` in `frontend`. The `preinstall` script checks the registry configured in `.npmrc` for a newer stable release within the supported range (`^0.5.0`, or `0.5.x`). If the registry is unreachable, the script keeps the valid local copy. Use `npm install --offline` to skip this check. Commit the updated `.tgz` archive, `package.json` and `package-lock.json` together. Use `npm ci` to reproduce the locked versions.

Open [Pilot](http://127.0.0.1:8090). For frontend development with hot reload, also run `npm run dev --prefix frontend` and open [Vite](http://127.0.0.1:5173). Vite proxies API requests to port 8090. Set `PILOT_API` to change the destination.

If `.env` is missing, `make up` creates a private file with a random PostgreSQL password.

## Initial setup

On an empty database without `PILOT_ADMIN_PASSWORD`, open [Pilot](http://127.0.0.1:8090) and follow the procedure.

1. Use the code obtained during installation. To generate a new one, run `docker exec pilot /pilot-server setup-code` on the Docker host. Paste the code within ten minutes. Running the command again invalidates the previous code. Choose the `admin` password. OTP is optional and pre-selected. If you keep it active, scan the QR code with a TOTP app and store the eight single-use recovery codes separately.
2. Configure the providers you want to connect now. You can add the others later.
   - Connect **Technitium DNS Server**, **Cloudflare** or both. Technitium needs the panel URL, a Primary or Forwarder zone and a zone API token with View, Modify and Delete. Cloudflare requires the DNS zone name (e.g. `example.com`) and the API token with Zone Read and DNS Read on the specified zone. DNS Edit is also required to publish.
   - **Router** allows you to connect one router at a time, including after setup, under **Settings → Provider → Router**. Use a private IPv4 that can be reached from the server and HTTP only on a trusted network. Pilot encrypts the password after verification.
     - **FRITZ!Box**. Enable access to applications via TR-064 and enter the username and password of a local account with access to router settings. The address proposed is `http://192.168.178.1:49000`. Without explicit port Pilot uses 49000 for HTTP and 49443 for HTTPS with verifiable certificate. The connector reads model and firmware via `DeviceInfo:GetInfo`. To list active devices and build the network map, Pilot also needs [Hosts:X_AVM-DE_GetHostListPath](https://fritz.support/resources/TR-064_Hosts.pdf). Pilot updates the data every three minutes and on request from **Infrastructure → Network → Router**. When the firmware supports it, Pilot also reads WAN, Wi-Fi, DHCP pool and IPv4 forwards. For [the TR-064 restrictions](https://fritz.support/resources/TR-064_WAN_IP_Connection.pdf), the management concerns permanent forwarding to the same LAN address as Pilot. With a Docker bridge or an unverifiable address, the view can be read-only. For DHCP reservations and other recipients open the FRITZ!Box panel.
     - [TP-Link Archer NX200](https://www.tp-link.com/it/home-networking/3g-4g-router/archer-nx200/). Enter the local panel password. Pilot detects the access profile from the panel page. **Verify and import** reads model, hardware and firmware before saving the encrypted password. **Update data** repeats the verification. **Infrastructure → Network → Router** shows mobile signal, traffic, LAN, active devices, leases and DHCP reservations. The server reads the data every three minutes even in the background. **Refresh** requires a new reading. In case of connection error, the latest snapshot remains visible. A rejected password suspends automatic attempts. **Disconnect** deletes the connection and password. Automatic synchronization is read-only. On NX200 with compatible interface, **NAT ports** allows you to modify, deactivate or delete existing IPv4 forwards. **Reserve IP** associates a LAN IP to a device's MAC via DHCP. Pilot checks the configuration before writing and rereads it after confirmation. The IP address changes when the device renews its DHCP lease. NAT forwards remain on the configured destination until you explicitly change them. The Docker image includes Python 3.12 and [tplinkrouterc6u](https://github.com/AlexandrErohin/TP-Link-Archer-C6U) 5.47.0, which is also necessary to execute the connector outside of Docker. [TP-Link](https://commons.wikimedia.org/wiki/File:TPLINK_Logo_2.svg) and [FRITZ!](https://commons.wikimedia.org/wiki/File:Fritz!_Logo_2025.12.svg) vector logos from Wikimedia Commons.
   - **Nginx Proxy Manager** requires the panel URL if it is not already configured, email and password. Pilot renews the session in the background and keeps encrypted emails and passwords to reconnect after a prolonged stop. For previous links with already expired tokens, sign in again.
   - **Gitea** or **[GitLab](#gitlab)** supplies repositories, build data and project webhooks. Select one active provider.
3. In **Agent**, enter the gRPC address that you can reach from the hosts, choose the options and press **Generate command**. Copy the Bash command to the host with `pilot-agent` installed. The same flow applies to the Pilot machine. Wait for **Connected** to continue or choose **Add host**.
4. Confirm name, URL and time zone. Add any services and channels. Only **Send test** sends a test notification. Pilot automatically controls the services published through the configured proxy.
5. Configure the optional assistant in read-only mode or skip this step. The model check only queries metadata.
6. Review the summary and choose **Open dashboard**. Integrations remain available through the **Settings** icon in the top bar.

After the creation of `admin` you can exit and resume from the saved step. The installations already initialized retain the previous login. For non-interactive startup on a new database, explicitly set `PILOT_ADMIN_PASSWORD` creates the legacy account and skips the wizard. Change the variable later leaves the saved password unchanged.

- Enter username and password. If the OTP is active, enter the six-digit code of the app on the next screen or choose **Use a recovery code**. You have five minutes and five attempts before you have to reinstate the credentials.
- From **Settings → Administrator** you can turn on or off the OTP. Confirm with your current password and app code. To turn it off you can also use a recovery code instead of the app code. The change closes the other sessions and cancels the ongoing access checks.
- The session lasts 12 hours. **Sign out** asks the server to revoke the session and removes the local token. If the server is unreachable, the token can remain valid on the server until the expiry.
- The dashboard shows agents, networks, hosts and Docker resources. You can review and confirm container operations here.

`make up` rebuilds the frontend and server and updates containers. `docker compose down` stops the project while maintaining the PostgreSQL volume. The server is only published on loopback. This HTTP configuration is intended for local development.

### Migrating from Pilot Old (0.1.x only)

During **Provider** setup, choose a trusted `config.yml`. Pilot reads the file in your browser. Review the Cloudflare zone and token and the Nginx Proxy Manager credentials, panel URL and proxy IP. If the panel uses localhost, Pilot suggests the old proxy host instead. Check the destination before pressing **Verify and connect** for each provider. Existing connections are skipped. Propagation delays and certificate entries are ignored.

After setup, open **Settings → Monitoring → Services** and choose `services.yml`. Review the selected services and optionally link each one to an available Docker container. **Import** adds catalog entries, preserving the original upstream, TLS and WebSocket flags. It leaves external DNS, proxies and certificates untouched. Existing domains are skipped. Successful imports remain saved if another entry fails.

Both files have a 1 MB limit. A services file can contain up to 1,000 entries. The migration tools require a 0.1.x release tag in the build history and are unavailable from 0.2.0 onward.

## Backup and restore

[Guide to encrypted backup and restore](BACKUP.md). Before overwriting data, Pilot creates and verifies an automatic copy of the current state.

## Testing

`make test` compiles the project, performs Go tests on an isolated temporary PostgreSQL and starts testing the frontend. The integration test also checks double initialization, incorrect credentials, expiry and revocation of sessions.

## Publish a service

In **Settings → Provider → Nginx Proxy Manager**, enter the **Proxy IP** without protocol or port. If the panel is already connected, choose **Save proxy IP** without reinserting the credentials. The new value applies to the services that you will post later. Existing records remain unchanged.

In **Infrastructure → Services → New service** choose an external destination or a Docker container. You can also start from a TCP port published on the Docker page. With **Create and publish** Pilot it checks the area and any conflicts, it creates the host proxy on NPM and rereads it. Then it creates an A record for IPv4 or AAAA for IPv6 in Solo DNS mode, with 300 seconds TTL. Pilot verifies the new record with the DNS provider. If they are incomplete, check the ID record and repeat only the readings without duplicating the creation.

In the service detail, **Dependencies** shows DNS, proxy, TLS certificate and, for Docker services, host and container. Select a step to compare the data with the data collected and open the resource.

When you change a service with a managed proxy, **Save and update proxy** applies to NPM the complete destination (protocol, host and port), TLS and WebSocket. Pilot checks the configuration before saving the service. The associated domain remains fixed and the DNS continues to point to the proxy IP. If another administrator has modified the proxy, if it is shared between multiple domains or if it contains custom directives, Pilot stops the update. The external proxies remain the property of the provider.

With **Remove service**, Pilot shows the resources it will eliminate. When confirming, it checks the identifiers and the configuration on the providers, then removes the DNS record and NPM proxy created for that service. It keeps containers, certificates and pre-existing resources. If the removal only succeeds in part, the service remains in the catalog. Repeat **Remove service** to complete the remaining operations.

To re-align a previously saved destination, reopen **Edit** and save or run `docker compose exec -T server /pilot-server sync-service-proxy SERVICE_ID`. Pilot rereads the proxy and writes only different fields. The command requires an NPM association already present.

For example, with `http://admin.example.net:81` panel, `10.0.0.2` proxy IP and `http://10.0.1.1:8080` destination, the `app.example.org` domain resolves to `10.0.0.2`. NPM forwards requests to `10.0.1.1:8080`. The destination must be reached from NPM. A private IP requires connectivity to the private network.

- Proxy and certificate management permissions are required in NPM and write and delete permissions on the DNS zone. Use HTTPS for the NPM panel. With HTTP, the certificate's private key and NPM credentials travel clear.
- With active TLS, Pilot reuses a valid certificate in NPM, giving precedence to the exact name compared to a wildcard of a level. If missing, Pilot requires a certificate to Let’s Encrypt via DNS-01 before creating the proxy or when you enable TLS. Pilot creates a temporary TXT record under `_acme-challenge` and checks its exact value for up to two minutes. It queries the assigned Cloudflare nameservers directly (outbound DNS on UDP/TCP port 53), then falls back to the system resolver if needed. A cached negative response on the system resolver can outlast this window. Technitium uses the system resolver. Pilot removes the TXT record even if validation fails, by ID on Cloudflare or by exact TXT value on Technitium. Port 80 can stay closed.
- The DNS provider token and the ACME account key remain in the Pilot vault. Pilot sends NPM certificate, chain and TLS key. Automatic renewal only concerns certificates issued by Pilot and maintains the same ID in NPM. It starts when a third of the validity remains, up to 30 days before expiry. In case of Pilot error, try again after six hours. The removal of a service preserves the certificate and its renewal.
- The configured IP enables publication for the connected panel. If `PILOT_SERVICE_PUBLISH_ORIGIN` is set, it must match the panel URL. General write permissions remain separate.
- A conflict interrupts creation before the writes. An identical external resource preserves its origin. If the DNS fails after the proxy is created, the service and the verified proxy remain saved. To complete the publication or post a pre-existing service, open the detail and use **Configure DNS and Proxy**.
- From local terminal, `docker compose exec -T server /pilot-server publish-service SERVICE_ID` prepares the preview. Repeat the command by adding the plan identifier confirms the operation as administrator.

## Connect an agent

1. On Debian and Ubuntu, install the [pilot-agent package](RELEASE.md) to use systemd. For manual execution, install the latest binary in the PATH of each Linux host. For example, after copying the binary built by `make build`, use `install -Dm755 deploy/pilot-agent ~/.local/bin/pilot-agent` if `~/.local/bin` is in the PATH.
2. By default, Compose binds gRPC port 8091 to loopback. For remote hosts, set `PILOT_AGENT_BIND_IP` in the server’s `.env` to the server’s private IP and run `docker compose up -d --wait` again. You can also use a tunnel. Keep this port off the public internet.
3. In the setup wizard, settings or dashboard, specify the gRPC address, port and agent options. Run the generated command in Bash on the host. The single-use token expires after ten minutes. The command passes it through stdin using `<<<`. Protect your shell history because it may contain the token. Closing the panel leaves the invitation valid.
4. When **Start automatically (systemd)** is enabled, the command uses sudo and starts the service as root after registration. Identity and options remain in `/var/lib/pilot-agent/identity.json`. Check the status with `systemctl status pilot-agent` and logs with `sudo journalctl -u pilot-agent -f`. Use `sudo systemctl disable --now pilot-agent` to disable it. The agent sends the host name automatically. The IP is the one seen from the server and can reflect NAT or tunnel. Without access to the Docker socket, the agent continues collecting host metrics.
5. To run the binary in the foreground, turn off **Start automatically (systemd)** before copying the command. Use Ctrl+C to stop it. To reconnect, run `pilot-agent --server pilot.example.com:8091` from the same directory, with your address and options already selected, omitting registration and token. Protect `.pilot-agent/identity.json` or the selected file with `--identity`. Each host must have a distinct identity.

The code contains the SHA-256 fingerprint of the CA and the token. Before sending the token, the agent checks the server's TLS fingerprint and certificate. The operating connection also uses the individual certificate of the agent. The Docker `agentca` volume retains the private CA and must be preserved together with `pgdata`. Agent certificates last a year. Renewal of certificates is manual.

To remove an agent, in **Settings → Agent** or in the dashboard choose **Remove** and confirm after checking the host’s name, ID and IP. Pilot revokes identity, closes connections and records removal in tasks. The history and the services remain saved. The program remains installed and can continue to attempt reconnection until you stop it on the host. To register it again, generate a new invitation and use `--register`. If the identity file exists, after registration the client retains a private copy with `.bak-…` suffix and saves the new identity on the same path. A rejected invitation leaves the file unchanged. The new host will have a different ID and will not inherit the previous links.

Use `--register` only for a new registration. To restart the agent from a different folder, specify the identity path already registered with `--identity`. If Pilot rejects the identity, the agent stops and indicates the file used.

The [agent protocol](../api/proto/agent.proto) also carries B03 snapshots. B02 agents can continue sending heartbeats alone. The generated Go files are included in the project. To regenerate them with `protoc`, `protoc-gen-go` and `protoc-gen-go-grpc` in the PATH use the following command.

```sh
protoc --go_out=paths=source_relative:. --go-grpc_out=paths=source_relative:. api/proto/agent.proto
```

### Registered agent with no IP or version

**Registered** means Pilot issued an identity. The IP, version and capabilities arrive with the first heartbeat. If the host stays in this state, check the service on the agent host before generating another invitation.

```sh
systemctl show pilot-agent -p FragmentPath -p DropInPaths -p ActiveState -p NRestarts
sudo journalctl -u pilot-agent -n 30 --no-pager
```

The Debian package starts `/usr/bin/pilot-agent --systemd`. A local unit in `/etc/systemd/system` takes precedence over the packaged unit in `/usr/lib/systemd/system`. An error about an unknown `--token-file` flag indicates a legacy command. Back up the conflicting unit, switch to the packaged service, run `sudo systemctl daemon-reload` and enable and start the service. Keep `/var/lib/pilot-agent/identity.json` in place. If the service is running, verify that the host can reach the configured gRPC address and port.

An `unknown user` error means the account configured for `--assistant-shell` does not exist on the host. Version 0.1.2 stops sending heartbeats in this case. Back up the identity file, correct the authorized account or clear `service.AssistantShell` to disable the AI shell, then restart the agent. With the fix, the agent logs a warning and continues reporting inventory without granting shell access.

## Search and notifications

Open the **Ctrl+K** (**⌘K** on Mac) lens to find pages, services, hosts, topology, containers and provider resources. Select a result with arrows and press Enter. The bell collects the last 100 monitoring events, with warning filters and resets. Reading is personal. The **Activity** card shows the last 25 operations recorded.

## Customize the overview

Among the panels you can add the history of CPU, memory, disk and network traffic. Choose a host and a range of 15 minutes, one hour or two hours in each chart.

Open **Overview → Customize**. In the right bar, at full height, choose the panels and indicators to show. Drag the cards in the respective section to reorder or use the × to remove them. Drag a side edge to change width or double-click the edge to alternate minimum and maximum width. Use the top right button to reduce the bar and reopen it without losing any changes, even on mobile. Keep at least one card visible.

Use the gear on each card to filter data independently. For example, you can show all hosts in the state and calculate the average CPU only on two hosts. The choice "All" also includes the new elements. Filters also apply to counts and graphs. For activities choose sources, for inventory types of resources and for router devices to be counted.

**Save** applies filters, selection and order to your account on all devices. **Cancel** or **Esc** discards changes. **Restore** followed by **Save** shows the default view.

Retail panels include the status of services, configured HTTPS coverage, response times, certificate deadlines, availability of Docker hosts, containers for hosts, free space and network inventory. The charts show up to six voices. The deadlines are required only when the relevant panel is visible.

CPU, memory and disk Docker indicators use the available measurements on Docker hosts within reach. The CPU is an average per host, memory and disk are calculated on the overall measured capacity. The card router shows the last read available.

## Inventory

From the real overview, select the host name or open **Infrastructure → Network** and **Infrastructure → Docker**. The views are updated every 15 seconds when the card is visible. The agent sends a sample every 10 seconds. The traffic chart and the container CPU require two readings. The host's history covers two hours.

The Linux agent reads local interfaces, network meters, system information and use of the root partition. For Docker, he interviews the Unix `/var/run/docker.sock` socket with GET. Access to the socket is privileged even when the client only performs readings. The server does not mount the socket. Environmental variables, controls, healthcheck logs and labels are excluded other than project and Compose service. The inspections include mount paths and network addresses.

If the Docker list is not readable, Pilot signals the unavailableness and retains the last valid list with its date. A valid answer is empty instead of emptying the list. Individual statistics and inspections are optional. The current limit is 3 MiB for the filtered Docker inventory.

## Activities

**Operations → Activity** collects Docker results, inventory, deploy, catalog and AI consoles. You can filter by text, type and state. To start a control open the host card and press **Check inventory**. `host.inventory.check` control compares the identity of the agent, address and interfaces with a sample received after confirmation. The verification records the outcome in Pilot without giving commands to the host.

- The plan is unchangeable and expires after ten minutes. Prepare a new one if the starting state changes. Confirmation requires the full version of the plan and a valid administrative session.
- Pilot only comes with one River job per plan and allows only one active verification per host. The job also continues by closing the browser. A pending plan can be canceled, as well as a job until the verification registration.
- The worker waits for up to 25 seconds per attempt, with three attempts at the most. After a break, check first if the outcome is already recorded. The history shows the author and advancement of the last 50 user operations.
- The server applies River migrations to start after application migration. River uses the same PostgreSQL and turns into the Pilot process. Integration tests create and remove isolated patterns in the temporary database.

## Proxmox VE

During the **Initial configuration**, **2 · Providers**, **Proxmox VE** expands. The connection is optional. The final summary shows the related origins.

After the first start you can use **Settings → Provider → Proxmox VE** (`#/settings/pve`) to connect a source, add others or update the token. From **Infrastructure → Proxmox VE** you can also consult the inventory, synchronize it and disconnect a source. These operations are reserved to the administrator.

Configure a source for clusters or autonomous servers.

1. Assign a name and enter the HTTPS address of a node that can be reached from the Pilot server, such as `https://pve.example.org:8006`. Use a DNS name or an IP address that exists between the alternative names of the node certificate.
2. Enter the ID of a dedicated API token, for example `pilot@pve!inventario`, and the value of the token. Allow reading on nodes, VMs, LXC containers and censor storage. Pilot sees only the authorized resources and requires at least one visible node.
3. For an internal CA paste the public certificate of the CA in PEM format. If you leave the blank field, Pilot uses system CAs. TLS verification is always active.
4. Press **Verify and save**. Pilot reads `GET /api2/json/cluster/resources` and completes the map with nodes interfaces, guest card configuration and visible VNet SDNs. Save the encrypted token in the vault after the first successful reading. The token is not rereadable from the interface or available to deploys.

If synchronization succeeds but only the nodes appear, check user permissions in **Datacenter → Permissions** and, with active **Privilege Separation**, also token permissions. To see all VMs and LXC assigns token the **PVEAuditor** reading role on `/vms` with active propagation. For storage use `/storage`. The user must have at least the corresponding permissions. Then press **Sync** to Pilot.

The page groups the resources by source. You can filter by type and search by name, node or VMID. Pilot identifies VMs and LXCs with the source torque and VMID, even when changing nodes. The templates are listed in the list.

Pilot updates the inventory about every three minutes even in the background. **Sync** requires immediate reading. After an error or after 15 minutes without successful synchronization, Pilot retains previous data and indicates them as outdated. **Update access** requires to reinsert the token. **Disconnect** removes the token and local inventory without modifying Proxmox.

In **Deployment → Secrets** you can find the encrypted token as `pilot/pve`. Pilot automatically transfers existing credentials. If the reference is already occupied, each new origin uses `pilot/pve-<id>`. To change only the value of the token, use **Rotate** in Secrets. To change the ID also uses **Update access** on the origin. PVE tokens are reserved to the provider and are not associated with stacks.

### PVE metrics in the overview

From **Overview → Customize → Panels** you can add three cards, each resizeable from one to four columns. Open the single card settings to choose the **Save** nodes and press. Without filter, future nodes are also included.

- **PVE nodes** shows status, CPU usage and physical RAM for node.
- **VMs and LXC PVE** shows status, vCPU, RAM and disk assigned to each guest. For running guests also shows CPU and RAM in use, if available. Expand the line to see the resources allocated even in the narrow cards. Templates are excluded.
- **Storage PVE** shows state, used space and capacity of each node storage. The bar becomes orange from 80% use and red from 90%. Pilot avoids adding capabilities because multiple nodes can share the same storage.

Panels require administrator access and use the latest PVE sync. The dash indicates an unavailable value. After upgrading Pilot, wait for the first synchronization or use **Sync** in **Proxmox VE**.

### Manage PVE virtual machines

In **Infrastructure → Proxmox VE**, select a card to filter inventory by resource type. Press the card again or choose **All** to remove the filter. You can search by name, node or VMID and filter by state. On desktop select the header of a column to sort rows. For VMs and LXC the Disk column indicates the capacity assigned.

Open the row of a VM or LXC to access the side panel. Templates are excluded. Readings depend on the permissions of the same token used for inventory.

- **Impact** lists agent, stack, container, services and domains known by Pilot. Check the automatic correspondences by name before intervention.
- **Protection** shows snapshot history and visible copies of node backup storage. Pilot reports the older copies of seven days. You can create or delete snapshots, restore them to the host off and start an [backup](https://github.com/proxmox/pve-manager/blob/master/PVE/API2/VZDump.pm). Restore eliminates changes after snapshot.
- **Resources** allows you to change cores, RAM, automatic start and start order. Some changes apply to the next start.
- **History** uses Proxmox RRD samples per hour, day, week or month. CPU and RAM tips are indicative and do not change resources.

Only administrators can send commands. On the new origins choose **Source → Enable VM and LXC management → Check and enable**. In the same panel you can find **Update access** and **Disconnect**. The already enabled origins maintain the setting. Assign permissions on the individual guest, for example `/vms/101`. Pilot checks `VM.PowerMgmt` for startup, tidy shutdown and restart, `VM.Snapshot` to create or delete snapshots, `VM.Snapshot.Rollback` for recovery, `VM.Backup` for backup, and `VM.Config.CPU`, `VM.Config.Memory` or `VM.Config.Options` for individual changes. Proxmox also checks permissions on the resources involved, including storage. See the [VM](https://github.com/proxmox/qemu-server/blob/master/src/PVE/API2/Qemu.pm) and [LXC](https://github.com/proxmox/pve-container/blob/master/src/PVE/API2/LXC/Status.pm) APIs.

**Maintenance** confirms the association with an online agent in **Edit topology → PVE resource** first. Check the services involved. Pilot suspends alerts, activates managed maintenance pages and creates a snapshot before rebooting. The snapshot is stored. Pilot awaits the return of the agent and container associated with the services, closes the window and checks HTTP responses.

Check **Activity → Proxmox VE** for the outcome. If the ten-minute wait expires, check the [task on Proxmox](https://github.com/proxmox/pve-manager/blob/master/PVE/API2/Tasks.pm) before retrying. Pilot does not automatically repeat commands.

**Disable Management** leaves the token and inventory active. If you change the CA or token ID you need to rehabilitate management.

## Network devices and topology links

In **Infrastructure → Network → Topology**, the administrator can also choose **Edit topology** on an empty map. **Add device** inserts a switch, router, firewall, access point, NAS or other device. Indicates a name and, if useful, IP and notes. You can also choose a subnet for an IP-free switch. With the automatic selection Pilot, use the IP address. Without IP or subnet the device appears in **Infrastructure**.

Select a registered host via agent and choose **Edit type**. You can indicate, for example, **Proxmox VE (PVE)** for the server and **Virtual machine (VM)** for each guest. **Automatic (inventory)** restores the original type. The change only concerns the map.

With a Proxmox source connected, in **Infrastructure** the administrator also sees the PVE nodes and the VM and LXC guests without agent. The orange lines indicate which node houses each resource. After a migration, the next Pilot synchronization updates the destination node and retains the guest's location and manual links.

The turquoise lines show the [PVE interface](https://github.com/proxmox/pve-manager/blob/master/PVE/API2/Network.pm) connections. The topology opens the first available PVE network, otherwise the first IP subnet or the **Infrastructure** view. Select a network from the top bar. Each bridge, VLAN and VNet has a dedicated view. For guests with multiple cards, each view shows only the links of the selected network. An device inserted by a PVE view is connected to the network on the map of Pilot. Sunset bridges on different nodes remain separate. The SDN VNets are shared within the origin. The map describes the visible configuration at the token. It does not deduce external cablings or subnets without declared addresses.

Pilot associates the hosts according to the type and VMID, if set, otherwise it searches for an exact match of the name without distinguishing uppercases and lowercases. If the match is ambiguous, choose **Edit topology**, select the host with the **To be associated** indication and choose the source and resource in **PVE resource**. Press **Save topology** to confirm. You can also choose **No association** to separate the two elements.

Drag a node to align it to the grid of 20 px. Pilot shows the router without automatically connecting it to the hosts detected on the LAN. With **Connect**, choose two nodes and, if you want, indicate a port or a label. On HTTPS or localhost you can also drag from the right point of one node to the left point of another. The dotted lines are manual. Select a node to see links and remove manual ones. Remove an device also eliminates its links. **Save topology** saves the shared map on the server, **Cancel** discards the draft.

Manual equipment is a map note. Pilot does not send commands to the network and maintains separate data from routers and agents. Connections are visible when both ends are in the current view.

## Automatic network discovery

In real mode, **Infrastructure → Network** automatically shows active IPv4 networks on Ethernet, Wi-Fi, VPN, tunnel, VLAN and bond. **Filters** allows you to enable IPv6, inactive and virtual adapters, correct an interface classification or hide it. Preferences apply to the current browser. The addressless interfaces are available in the classification. Link-local, multicast and unspecified addresses are excluded from the map.

The Linux agent from the 0.3.1 version reads the connection type and routes via Netlink. The unique destinations of the tunnels are shown in the detail of the network, separated from the local addresses. The active state indicates the interface status. The accessibility of the peer VPN is not verified. Docker bridges are recognized by type and name conventions. For a custom-name bridge you can choose the category manually.

Pilot separates the networks detected by host, interface and prefix. For VPNs, the IP family tunnel addresses are grouped. Hosts who share a CIDR remain distinct until they are explicitly associated with **Edit network**. Visibility preferences do not change the inventory collected by the agent.

## Deployment → Secrets

On the server, log in as administrator and choose **New secret**. Scope and name form the public reference, for example `secret://studio/database`. Use only the **Value** field for sensitive data. The value is transmitted to the server and is not rereadable by the browser. Keep HTTP access on loopback and use HTTPS before exposing Pilot on the network.

With **Link** choose a Docker environment, a Compose stack or its service and the required variable. Recent inventory destinations can be selected. **Rotate** replaces the value and increases the version leaving the associations intact. The change of an association increases the revision used to prevent competing writes. To delete a secret disconnect it first from each destination.

B05 records associations in Pilot. The containers in operation remain unchanged. Pilot applies the variables to the confirmed release during the deployment.

### Vault key

On the first start, the server generates a 32-byte key in `/state/secrets.key` in the Docker `agentca` volume, with 0600 permissions. PostgreSQL retains the key's fingerprint, metadata and values encrypted with AES-256-GCM. **Store a protected copy of the key separately from PostgreSQL backup.** If the key is lost the values become irrecoverable. The server refuses to boot if an initialized archive does not find its own key. Do not use `docker compose down -v` for normal reboot.

## Docker volumes

In **Docker → Volumes** choose a host and search for volume, route or container. Pilot also shows the bind mounts and distinguishes reading and writing. With an agent advertising `docker.volumes.v1`, an administrator can use **Check usage** to search for unused volumes and control size and references, if available from the daemon. The view uses the last manual verification.

You can create local volumes and remove local volumes without options and without references, by typing the name. The elimination is final. Before proceeding check backups also for the currently absent stack volumes. The agent rechecks the creation date and requires Docker to remove it without force. The bind mounts remain read-only.

## Docker commands and shared networks

Upgrade the agent to version 0.6.0 while keeping the identity file. The agent declares `docker.control.v1` and receives commands via the mTLS stream. Operations require write access to the local Docker socket. The server does not receive direct access to the socket.

In **Docker**, open a container or Compose stack and choose **Start**, **Stop** or **Restart**. Review the names and IDs in the confirmation dialog. Only the listed containers are affected. Start applies to created or stopped containers. Stop and Restart apply to running containers. These commands operate on existing containers without recreating them or applying secrets.

You can cancel until Pilot sends the first command. Pilot rechecks the state before each command and stops at the first error. Completed steps remain in effect. If no response arrives within 45 seconds, check the current state before preparing another plan. Pilot never retries the command automatically.

**Docker → Network dependencies** lists the namespace owner, dependent containers across stacks, published ports and host sockets. Sharing a bridge alone does not create this dependency. Stop dependent containers before restarting the owner. When stopping a stack, Pilot stops its dependent containers first. Running dependents outside the stack block the operation. To restart the group, start the owner first and wait for Docker to report `healthy`. The Docker health check does not independently verify the VPN tunnel.

## Live logs

With the agent 0.7.0 open **Operations → Logs** or follow the link from the detail of a host or container. The journal requires Linux, `journalctl` and the user’s read permissions of the agent. Docker needs the local socket and a driver to read logs. Sources available depend on inventory. **Reconnect** also updates the container list.

The view combines the last 100 messages of the selected sources, then follows the new ones. The filters for hosts, source and Compose service act on the flow. Text and level filter the 500 most recent lines in the browser. **Pause** freezes the view and continuous reception. After a break the browser reconnects and discards the repetitions. Messages out of the recovery window can be lost.

The agent uses an independent gRPC mTLS channel from the controls. The browser receives SSE with session tokens in the header Authorization. Pilot rechecks the session every two seconds. Proxies must allow answers without buffering. Without archive, the last disconnection frees buffers and stops readings of sources. No log row is saved in PostgreSQL.

### Optional history with VictoriaLogs

To activate it set `PILOT_VICTORIALOGS_URL` with the URL base of a dedicated instance and reachable from the server, then run `make up`. Leave the empty variable to disable it. With Pilot enabled history, it also collects new messages in the background. It does not matter retroactively the content of the files. The **24-hour history** button requires up to 500 lines from current sources. Storage depends on VictoriaLogs. Sending is asynchronous and can lose messages if the queue fills or the archive does not respond.

The rows are limited to about 4 KiB. The agent obscures some common formats of passwords, tokens, cookies and credentials in the URLs. The filter cannot recognize any sensitive data. Avoid writing secrets in application logs and protect access to the archive.

## Files and workspace

Open a host in **Network** or **Docker**, then choose **Files** next to **Console**. In **File explorer**, select files and click **Add to the work area**. Repeat for other folders or hosts. The workspace holds up to 500 file references for the current browser tab and survives page reloads. Removing a reference or choosing **Clear** leaves the original files intact.

To transfer selected items, open the host and the destination folder in **File explorer**, then choose **Copy here** or **Move here**. After a copy, the references remain available. Each successful move removes the corresponding reference. If a file changes, add it again to update the version.

Choose **Download ZIP** to download the selected files in one archive, grouped by `host-<id>/path`. Choose **All** to include every file. The server streams the ZIP without storing a permanent copy. Downloads time out after 30 minutes.

File transfers require a Pilot administrator account. Install the agent with `files.v1` on both hosts while maintaining existing identities. The Linux console can be disabled. By default, File explorer starts at `/` of the selected host. With the systemd service run as root, the Pilot administrator can also transfer system files and confidential data. The `/proc`, `/sys` and `/dev` virtual directories are excluded. To limit access to a dedicated folder, set `PILOT_FILES_ROOT` on the agent. For example, with `sudo systemctl edit pilot-agent` you can set

```ini
[Service]
Environment=PILOT_FILES_ROOT=/srv/shared
```

After creating the directory, restart the agent with `sudo systemctl restart pilot-agent`. For manual startup, pass the same environment variable to the process. Each host can use a different root.

Pilot transfers files in chunks over the agents’ mTLS connections. The destination agent verifies the SHA-256 checksum of the temporary copy before creating the final file. It requires a filesystem that supports hard links and never overwrites existing files. For **Move**, the source agent deletes the original only after the destination confirms success and the agent verifies that the original is unchanged. The agent user owns the new files, with permissions set to 0600. Pilot discards the original ownership, permissions and other metadata.
The selection covers regular files with only one hard link. Folders, symbolic links and special files are not transferable. Limits of 4000 entries per folder, one operation at a time per host and ten minutes per file. The first Pilot error interrupts the sequence and keeps the operations already completed. In case of interruption, check both paths before retrying.

## Linux host console

Pilot is an administrative tool for a private network. Don't expose it on the Internet. Open the frontend from localhost or vian HTTPS in the management network. The proxy must support WebSocket on `/api/console/` and preserve the Host header.

The agent 0.7.1 offers the console only if started with `--console`. For a registered host, restart the agent while retaining the same identity and any `--server` and `--identity` parameters.

```sh
pilot-agent --server pilot.example.com:8091 --console
```

From **Network** or **Docker** open the host detail and press **Console**. CPU and RAM show the last 15 minutes. The update of the metrics keeps the interactive session. With an unprivileged agent the terminal indicates the local account of the agent and uses `su --login`. At the Password prompt enter the Linux password of that account. If the agent turns as root, the `login` system program requires the username and applies local authentication. A PTY and the system access program are required. You don't need a SSH demon.

One session per host. **Disconnections**, the exit from the view and the revocation of the administrative session close the link. The limit is 15 minutes without input and an overall hour. The reconnection is manual and opens a new session. To disable the function restart the agent without the flag.

## Docker Updates

**Operations → Updates** Pilot shows the latest available comparisons. With compatible agents, the verification automatically starts every 10 minutes even on closed page. **Check again** starts a manual control. If a host or registry is not responding, the previous results will remain available with the date of verification. The scan contacts the logs through Docker and compares the digests of the same tag. The results last 15 minutes. The images fixed to digest and the logs that require credentials are not up-to-date from this view.

Select active containers, check the plan and confirm. Pilot awaits the new inspection of each container before moving to the next. Keep the page open during the sequence. Confirmed jobs can be found in **Activity**. Upgrade in two separate steps the image of a network owner and those of its dependent containers.

Recreation resumes the current configuration of Docker. It does not reread Compose files and does not apply new secret. Replacing the container discards its writable layer. Use named volumes or bind mounts for persistent data. Configurations with anonymous volumes, static IPs, automatic removal or inherited volumes are blocked. If the job is interrupted, check the container and any copies stopped `pilot-old-…` before intervention. For Gluetun keep VPN health control active. The agent also checks the presence of the tunnel and the connection to the new namespace.

## Services and providers

From **Infrastructure → Services** register a domain, an upstream HTTP or HTTPS and, if necessary, a Docker container. A TCP port published in Docker allows you to pre-compile the service. The detail shows the container, the connection to the logs and the number of associated resources. "Container active" describes the Docker state. Application availability is available in Monitoring.

1. In **Settings → Provider** expand the provider to connect. For Cloudflare enter the zone name, for example `example.com`, and the API token with **Zone Read** and **DNS Read**, plus **DNS Edit** permissions for publication. Pilot searches for the exact name and keeps the ID for later readings.
2. For Nginx Proxy Manager, enter the panel URL without `/api`, the proxy IP, email and password. HTTP and HTTPS are accepted. On HTTP, credentials travel clear. Pilot renews the session in the background and keeps encrypted emails and passwords to reconnect after a prolonged stop. For previous links with already expired tokens, sign in again. General Proxy Writes require HTTPS. The publication of the services can use the configured HTTP panel.
3. Pilot automatically updates the inventories every about three minutes and try again every 30 seconds on failure. **Verify** forces an immediate reading. After 15 minutes without a successful reading or if the manual verification fails, the last inventory is available only on read date. The rotation of the token hides the previous data until a new successful verification.
4. From **Resources** choose DNS records, proxy, routes, redirect, TCP/UDP streams or certificates. The hand-created elements in Pilot are **Static**, those created by the service are **Managed** and the existing elements on the provider are **External**. Open an external resource and choose **Take management** to make it static. Pilot rereads the configuration on the provider and registers the local reference only if it matches the one displayed. Writing permissions remain unchanged. Each resource is imported individually. To change a path to the provider, the parent proxy must also be managed. Managed resources remain associated with the service.

Pilot supports one zone per DNS provider and one Nginx Proxy Manager instance. To change the zone or target, disconnect the provider and configure it again. The disconnection also eliminates the local associations of that provider. The rotation of secret keeps them.

In **Settings → Provider**, enable **Domain** for service records and new static records. Enable **ACME** for DNS-01 issuance and renewal. For example, select Domain on Technitium and ACME on Cloudflare. You can enable either scope on both providers. Each selected zone must cover the name. Pilot writes the same challenge to every ACME provider and removes it after validation. Leave both scopes off for read-only access. Existing connections keep both scopes after the upgrade.

**Resources → DNS records** lists all records from both inventories, including external records. Search by provider or name. Changes to an existing row affect only its provider. Changing scopes does not move or delete existing records. Republish a service to add missing records on a newly enabled provider. After a partial publication, check each provider and retry publication to complete the missing steps.

### Technitium DNS Server

Use Technitium 14.3 or later with the [HTTP API](https://github.com/TechnitiumSoftware/DnsServer/blob/master/APIDOCS.md). In **Settings → Provider → Technitium DNS Server**, enter the panel URL (for example `https://dns.example.com:53443`), a Primary or Forwarder zone name and an API token. Use HTTPS to protect the bearer token. Pilot checks the zone and inventory before saving the token in the vault. **View** allows inventory reads, **Modify** allows creation and updates, and **Delete** allows removal and DNS-01 cleanup.

Pilot creates DNS-only A, AAAA and CNAME records. In a Forwarder zone these are local records. Pilot leaves forwarding rules unchanged. Local overrides do not update the upstream public DNS zone. The `pilot-…` comment is a stable identifier. Removing it breaks the binding. Disabled or expiring records, records with third-party comments and ambiguous external records of the same name and type are read-only. For DNS-01, both the Pilot resolver and Let’s Encrypt must see the TXT value. For a private zone, select a public DNS provider for ACME or use an existing certificate in NPM.

### Comparing inventories

In **Resources → Reconciliation**, refresh the provider inventories. Pilot compares static resources and resources linked to a service. Review the differences and confirm the changes you want to apply.

The managed proxy inherits from the target service, TLS and WebSocket. The presence of the association in the inventory is verified for certificates. Managed DNS records keep the data of the first association as reference. For static resources, saving only updates the expected value in Pilot. Review the differences in Reconciliation and confirm the changes to apply them to the provider.

## Deployment → Projects

In **Deployment → Repository** you can search for repositories, branch or project. Pilot reads repositories with the active Git provider token configured in settings and also shows the destinations already connected. **Import** shows the branches and importable environments. Pilot automatically records the webhook to the confirmation.

For an imported project, **Disconnect** opens a confirmation with repository, branch and environment. **Disconnect and delete** removes from Pilot the selected project, permissions, project associations to secret and build and deploy history. During an active deployment the disconnection is blocked. Pilot revokes the webhook key and asks the Git provider to remove only the webhook registered for the project. If the provider does not confirm removal, Pilot shows a warning. The repository, values in the vault, other environments and stacks already distributed remain unchanged.

To add another environment of the same repository, open the project and choose **Import or update environment**.

### GitLab

1. Open **Settings → Provider** and expand **Gitea / GitLab** or the current Git provider. Choose **GitLab**, enter the HTTPS origin without an API suffix, and supply a token with `api` scope. Use a project Maintainer account to manage [project webhooks](https://docs.gitlab.com/api/project_webhooks/). Select **Verify and connect**. Pilot lists projects where the account is a member, including subgroups.
2. Set Pilot’s public HTTPS URL in **Settings → Instance**. Import a branch and environment as described below. Pilot registers push and pipeline events at `/api/projects/<name>/gitlab` with a separate secret token. After changing the public URL, check registration in the project overview.
3. In **Deployment → Repository → Pipeline**, preview a CI job and choose **Create merge request** to propose a new `.gitlab-ci.yml`. Pilot uses the project registry and GitLab’s temporary job credentials. If the file exists, add the job from the preview manually. The runner needs Docker Buildx, jq and any selected test tools. Use the preview image path without a tag in Compose.
4. Set `deploy.triggers[0].workflow` in `pilot.yml` to the GitLab job name. The successful push pipeline on the configured branch must publish [a job artifact](https://docs.gitlab.com/api/job_artifacts/) named `release.json` at its root. Set `run_id` to the numeric `CI_PIPELINE_ID`, `sha` to `CI_COMMIT_SHA` and provide `image` and `digest` or the multi-service `images` array. The image revision label must match the commit. Pilot uses the job ID to distinguish retries.
5. For private images, enable `read_registry`, set `private_registry: true` in the manifest and configure Docker pull access on the deployment host. Pilot verifies the image under the registry prefix reported by the project. **Check build on GitLab** verifies the current branch tip without starting a deployment.

Switching providers preserves projects, permissions and history. Pilot stops accepting builds from the inactive provider. Switching back requires verifying credentials again. Switching does not migrate repositories or rewrite remote CI files. Disconnect a project while its provider is active if Pilot should remove its remote webhook.

### Import from Gitea

1. Update the `pilot-agent` on the hosts. At the registration, choose **Deployment folder**. The default value is `/docker`. The `--deploy-root /srv/stacks` option is saved in the local identity. The agent user must be able to create the directory and write to it. Previous identities use `/docker` after upgrade.
2. On the selected branch, create `.pilot/<environment>/pilot.yml` and `.pilot/<environment>/compose.yml`. See [pilot.yml](examples/bank/.pilot/production/pilot.yml) and [compose.yml](examples/bank/.pilot/production/compose.yml) for two services of the same stack. With the YAML extension of VS Code, add the following directive as the first line of the manifest, adapting the origin of Pilot.

   ```yaml
   # yaml-language-server: $schema=http://127.0.0.1:8090/api/schemas/pilot.json
   ```

3. In **Deployment → Repository → Import** choose branch and environment. Pilot shows the folders valid to the selected commit. The branch must coincide with the trigger. With **Import and authorise**, it also confirms the automatic deployment on the host indicated by `deploy.host` and, if present, the domain management shown. Uncheck the box to import without authorizing the deploy. Each environment has a unique project name. The host and stack pair is reserved for that project.
4. With automatic deployment enabled, Pilot reads the files at the next verified build commit and updates services, images, ports, mounts and stack checks. If the host is busy, Pilot waits and prioritizes the latest verified build. For an existing project, enable this mode in **Permissions**. Changes to hosts, stacks, domains, providers, workflows, secret references or private registries require explicit authorization. Manual mode keeps the imported configuration. Importing a project leaves containers stopped. Changing the stack or host leaves existing containers in their original location.

The agent composes all services in one operation. After the success saves `<folder>/<deploy.stack>/compose.yml` with images for digest and placeholder for secret. The example directory is `/docker/bank`. The values are passed into memory. The local file alone is not enough to restart services that require secret. A pre-existing compound without Pilot header blocks writing.

Each service can set a unique literal `container_name` such as `search` with Pilot and pilot-agent v0.1.17 or later. Use up to 48 lowercase letters, digits, underscores or hyphens, starting with a letter or digit.

The format accepts 1 to 32 services with `image` tag-free, optional TCP publication for service in `"8080:80"` and `environment` format with `NAME: ${NAME}` references declared in `secrets` or `variables`. Each image must be produced by the same execution. For private logs all images must use the same log. Only one proxy destination with a published port is supported for HTTPS input. The `services.<service>.volumes` mounts and the `volumes` global section are also supported. The other Compose fields, including customised networks, are excluded.

### Deployment volumes

Declare mounts in `.pilot/<environment>/compose.yml`. The `pilot.yml` manifest continues to indicate `deploy.compose: compose.yml`. Pilot accepts the short and extended Compose syntax, including driver options and external volumes.

```yaml
services:
  backend:
    image: registry.example.org/team/backend
    volumes:
      - ./data:/app/data
      - /mnt/shared:/app/shared:ro
      - cache:/app/cache
      - type: bind
        source: /srv/config
        target: /app/config
        read_only: true
        bind:
          create_host_path: false
volumes:
  cache: {}
```

With the default folder and `bank` stack, the `./data` path indicates `/docker/bank/data` on the Docker host. The repository checkout is not copied to the host. Compose solves the names of volumes in the stack project. To use an existing volume, use `external: true` and, if necessary, `name`. Mount values are literal and do not interpolate the variables of the agent.

**Authorize only trusted repositories.** The bind mounts do not have a list of routes allowed. A container can read or edit the mounted files according to the permissions granted and can get the host's control. Do not insert credentials in the volume options, which appear in the saved Compose. The automatic deployment also accepts new mounts from the repository. For these stacks, you need an agent with `compose.deploy.v3`. Rollback does not restore volume data.

For monorepe, the workflow must produce a single `pilot-release` artifact containing `release.json` in the following format. Replace the placeholders with SHA complete of the commit and actual digest. Pilot checks every image and refuses missing, unexpected or duplicated services.

```json
{
  "run_id": 42,
  "sha": "<commit>",
  "images": [
    {"service": "backend", "image": "registry.example.org/team/bank-api", "digest": "sha256:<digest-api>"},
    {"service": "frontend", "image": "registry.example.org/team/bank-web", "digest": "sha256:<digest-web>"}
  ]
}
```

### Deployment variables

Declare non-sensitive inputs alongside secrets in `.pilot/<environment>/pilot.yml`. The optional `label` changes the field title in Pilot. Without it, the title is the environment variable name.

```yaml
variables:
  LOG_LEVEL: {label: Log level}
  TZ: {}
secrets:
  DATABASE_URL: secret://bank/database-url
```

Reference names in the service’s `environment` in the corresponding `compose.yml`. A plain variable can also set the host port with `ports: ["${DEPLOY_PORT}:8080"]`. Declare `DEPLOY_PORT` under `variables` and enter a unique port from 1 to 65535. The container port stays fixed.

```yaml
environment:
  LOG_LEVEL: ${LOG_LEVEL}
  TZ: ${TZ}
  DATABASE_URL: ${DATABASE_URL}
```

Pilot stores plain values in the project settings for that environment. All declared inputs require a non-empty value. Use Secrets for confidential data. Changing a value invalidates pending plans and takes effect on the next deployment. After adding or removing variable names, import the updated environment to review the change. Values for unchanged names carry over.

### Recover a build from Gitea

In the summary of an imported project, **Check build on Gitea** awards. Pilot searches for `pilot-release` among the last 50 artifacts returned for the branch and checks that the configured workflow has completed a push on the current commit. Check OCI manifests, digests and revisions. Manual verification uses the read token of the Gitea provider of the same origin. For public packages on the same server, you can request an anonymous read-only token. For private packages on the same server, if necessary, Pilot exchanges the token of the provider with a token of pulls limited to the package. The token of the provider is not transmitted to external registers or agents. To download private Docker images on the host must have access to the registry.

The recovery only records verified releases, without booting automatic deployments. It is also available with `docker compose exec -T server /pilot-server check-build PROJECT_NAME`. The next builds are received via the webhook. Gitea must be able to reach Pilot.

### Credentials and authorisations

1. In **Settings → Provider → Gitea** uses a token with access to the repository and Actions, `write:repository` and webhook management permissions. Gitea also enables `read:user` and `read:package` for private packages. The server keeps the token of the provider in the vault, without duplicating it by project.
2. **Settings → Instance** checks the **Public URL**. Pilot records an [webhook Gitea](https://docs.gitea.com/usage/webhooks/) for `push` and `workflow_run` at `<public URL>/api/projects/<name>/gitea`. The HMAC key is generated internally and saved encrypted. Use an HTTPS URL that can be reached from Gitea. On a remote server `localhost` points to the Gitea server itself. Changing URLs or saving the provider initiates synchronization of imported projects. In the summary, the date of the last signed event is checked. If the registration fails, correct the settings and press **Register webhook** without repeating the import. For already imported projects you can also run `docker compose exec -T server /pilot-server register-hook PROJECT_NAME`. The external import legacy projects maintain the dedicated credentials.
3. In the repository add the following two files. The `.gitea/workflows/build.yml` workflow must publish the image with the OCI `org.opencontainers.image.revision` label equal to the complete SHA. Publish the artifact v4 `pilot-release` with the `release.json` file only according to the [Contract B12.2](ARCHITECTURE.md#b122--release-identity).
4. In **Summary**, choose the release to be examined or open **Chronology** to check out the last 30 executions. A repository policy change requires a new build.
5. In **Secrets** create or rotate the project value. To reuse a secret already associated with the stack or target service, select it next to the variable. In **Permissions** enable the destination and, if necessary, the project resources. Permissions are persistent. Save them doesn't start the deployment.
6. **Injection Verification** rechecks the release, permissions and versions in the vault. The server prepares the `NAME=value` variables in memory, without interpolating or returning the values. The verification does not change container or file. During the Pilot deployment, recheck permissions and send the variables to the agent on mTLS.

To also test the transition to a networkless temporary container, run `PILOT_TEST_INJECTION_DOCKER=1 make test` with the local `node:24-bookworm-slim` image. The test uses a temporary vault, a synthetic value and the Docker client of the development machine.

```yaml
# .pilot/production/pilot.yml
version: 1
name: studio
deploy:
  host: harbor
  stack: studio
  compose: compose.yml
  triggers:
    - {event: build.success, workflow: build, branch: main}
secrets:
  API_KEY: secret://studio/api-key
```

```yaml
# .pilot/production/compose.yml
services:
  studio:
    image: registry.example.org/team/studio
    environment:
      API_KEY: ${API_KEY}
```

## Monitoring

Open **Operations → Monitoring**. Pilot samples services in the background and stores rules in PostgreSQL. **Notifications** shows the last 100 events.

- **Services** shows availability over the last 1, 7 or 30 days. For an NPM route with a configured proxy IP, Pilot checks the domain from the server network every 30 seconds. It verifies that DNS resolves to the expected IP before sending an HTTP or HTTPS GET request. Pilot also checks DNS every minute, the port and NPM configuration every 30 seconds and the TLS certificate every five minutes. Certificate warnings start 30 days before expiry.
- Manual and scheduled checks request fresh DNS answers for service and upstream names in the configured zone. When both Domain providers are enabled, Pilot prefers Technitium. Pilot tries the Technitium host on port 53 or a Cloudflare authoritative nameserver. If the panel sits behind a reverse proxy, set `PILOT_HEALTH_DNS_SERVER` on the Pilot server to the DNS server IP, optionally with a port (for example `10.0.0.53:5353`). Pilot accepts a negative answer or an IP mismatch as a failed check. If the direct lookup is unavailable, or the name is outside the zone, Pilot uses the system resolver. System resolvers and forwarding servers may return cached answers.
- Under **Services → Details → Availability → Configure checks**, set the path (default `/`), accepted HTTP status codes (`200-399`), application and domain intervals (15 and 30 seconds), timeout (3 seconds) and failure threshold (3 consecutive domain errors). For HTTPS upstreams, **Ignore the TLS certificate of origin** preserves encryption and HTTP checks but skips origin authentication. Public TLS verification stays active. The exception defaults to off and resets when the upstream changes. Requests omit credentials and never follow redirects. Choose a read-only path. Pilot probes the application directly only when recent NPM inventory confirms the domain and destination of the enabled route. For Docker services, it checks the agent, inventory, container state and health check every five seconds.
- **Degraded** indicates a dependency problem or a domain failure below the threshold. Once the threshold is reached, a connection failure yields **Offline** and an unexpected HTTP response or invalid certificate yields **Error**. Availability history counts failures from the first failed domain check. Maintenance pauses checks and excludes the interval from history. Without recent samples, the status is **Unknown**.
- For services published outside Pilot, use Docker data, release checks and HEAD probes for exact URLs listed in `PILOT_MONITOR_URLS` (comma-separated). Automated domain checks do not authorize restarts.
- **Monitoring** shows maintenance status. Open the service and choose **Enable maintenance** or **End maintenance**. Select a preset duration or enter 1 to 10,080 minutes. After maintenance, the duration counter restarts with the first valid sample.
  - An overlapping automatic maintenance window ends independently of the manual window.
  - Pilot opens a window during Docker restarts, stops and updates for linked containers, including recreated network dependencies, and during Compose deployment and rollback. It restores the proxy before release checks and reports containers that remain stopped. Unexpected failures do not trigger maintenance.
  - For an active Pilot-created NPM proxy with a single domain and no custom configuration, visitors see a maintenance page with HTTP 503, a 60-second Retry-After header and caching disabled. DNS stays unchanged. Without a managed proxy, maintenance only affects monitoring.
  - Pilot adds a small script to the managed services HTML pages on the same domain. OpenResty (verified with NPM 2.17.1) communicates the state via SSE. Open tabs show a 10-second countdown, configurable from 0 to 120 in the activation dialog. The choice remains valid also for automatic interventions. Proxy comes into maintenance immediately, so unsaved changes can be lost. If the maintenance ends during the countdown, the notice disappears. When the service is reopened, the maintenance cards reload the original URL.
  - The automatic step requires JavaScript and a page loaded after the script installation. Pilot respects the Content Security Policy and leaves unvaried attachments, non-HTML responses, already compressed data and pages with Cache-Control no-transform. POST requests are not re-invited. The routes /.pilot/maintenance.js and /.pilot/maintenance-events are reserved on the proxy.
  - Activation and restoration require Pilot to NPM. In case of Pilot error, it shows the state in detail and automatically repeats. Custom configurations are preserved.
- **Host and traffic** opens the last two hours history. The traffic selector allows you to switch from total physical interfaces to a single interface, including virtual ones.
- **Rules** supports services, hosts, containers and certificates. The preview shows the notice text. Pilot replaces `{service}`, `{host}`, `{container}` or `{domain}` with the resource concerned when taking the rule. For example, choose a host, disk greater than 90%, duration 300 seconds and channel Panel. An episode generates only one alarm and one return. Missing samples interrupt the duration and do not produce a return. Certificates require an NPM inventory checked for less than 15 minutes.

### Optional channels

For Telegram create the `secret://monitor/telegram` secret with the bot token in the vault and set `PILOT_TELEGRAM_CHAT_ID` in `.env`. After `make up` explicitly choose Telegram in the rule. Invitations include the name of the rule, resource, severity and type of event. If the response is lost, delivery remains unconfirmed and Pilot does not retry automatically.

To extend the storage of `PILOT_VICTORIAMETRICS_URL` metrics with the HTTP or HTTPS base of the instance and relaunch `make up`. The server exports the available numerical metrics and the availability of services via `/api/v1/import/prometheus`. The Pilot interface consults PostgreSQL. The extended history is consulted in VictoriaMetrics.

### Deploy a verified build

1. Open the imported project in **Deployment → Projects**. Configure its secret references and authorize the target host and required provider resources.
2. Choose a verified build, press **Verify and deploy** and check the digest, secret versions, and provider differences in the dialog. Confirmation is valid once and expires after five minutes.
3. Follow the deployment in the project history. Check the release status and the configured health checks before proceeding.
4. To deploy the next builds activate the automatic deployment. A new push alone leaves the release unchanged. Waiting builds are compared by execution number and attempt.

For an external agent, docker CLI, the Compose v2 plugin with support for `--wait` and access to the local socket. For private registers prepare the authentication of reading on the node. The token of the connector remains on the server. The container environment is accessible to Docker administrators. Domain deploy requires enabled providers and managed resources already associated with the service, including a valid certificate. Without domain, the Compose deploy is independent of the providers.

For an irreversible migration set `deploy.irreversible: true` in the release manifest. In case of Pilot error, manual intervention is required. An automatic recovery is about the image, the versions of the still available secret and the managed fields modified by the single execution. Data and volumes remain unchanged.

## Assistant and MCP

On the dashboard, open **AI** in the header. The default assistant uses live Pilot data without calling external models. Try “What is the latest healthy release of my project?” or “Which hosts are online?” Use the selector to reopen a saved conversation. Each source shows a timestamp and flags missing, partial or outdated results.

Chat and MCP are independent and disabled by default. Configure the server service and recreate it to apply changes. Only the Pilot administrator can use chat. The default mode (`PILOT_AI_MODE=copilot`) supports planning. Set `PILOT_AI_MODE=observer` and recreate the server to restrict chat to diagnostics. Monitoring rules run independently of chat.

### Operations from the chat

Ask «Prepare a plan to restart the Studio stack» to a model with tools. Alternatively, `/stack 1 restart studio` prepares the plan directly without sending the request to the model. Replace 1 with the host ID. The available shares are `start`, `stop` and `restart`.

1. In **Operations** mode check destination, container order, possible interruptions and expiration in the message. Press **Cancel** or **Confirm**.
2. Follow the job in the conversation. The server updates the chat via SSE and recovers the status at the reopening. The job also continues by closing the chat.
3. For start and restart check the separate HTTP result. You need a service associated with the container and a control of the release or the exact upstream in `PILOT_MONITOR_URLS`. Without a test following the Pilot job, it shows that the accessibility remains to be checked.

The chat can create A, AAAA and CNAME records in the configured DNS zone, with the same write permissions of the catalog. In read-only mode, Pilot asks to switch to Operations. In Operations shows name, type, destination, TTL and proxy before confirmation. In Full Access, the provider is explicitly requested and rereads. Private IPs only use DNS. The record is visible to clients of the zone. Automatic TTL uses 300 seconds on Technitium.

Copilot can also propose the alignment of a single DNS record or a route already managed by the configured providers. For deploys, select the last verified build, apply project controls and binds the secret versions. The secret values remain in the vault. The proposals appear in the chat room, with a five-minute deadline. For Docker, the plan expires after ten minutes.

### Host Console

Type `@` to search for hosts, services, projects, stacks, containers, DNS records, proxy, routes, redirects, streams and certificates. You can mention more resources in the same question. With `/diagnose @` and `/recover @` services only appear, with `/console @` and `/stack @` only host. Pilot checks the references at the time of sending. A mention does not allow permission.

Type `/` in the chat to open the command menu. Use the arrows and Tab to complete, Esc to close. Use `/tools` to list the operating functions of the chat in the current mode. You can filter by name or description with `/tools docker` or `/tools DNS`. This local command does not question the AI provider.

In read-only mode, you can request an immediate HTTP, TLS, DNS or TCP control of a published service. Pilot uses the same destinations and monitoring rules, without registering samples or resetting meters. For a specific port, compare the host's ratings with Docker publications. You can also consult performance historys, secret metadata, imported projects and environments valid in `.pilot` on a Git branch.

In Operations you can prepare creation and removal of proxies, paths, redirects, streams and static DNS records. DNS-01 certificates are issued and renewed and the host inventory update request is available. Catalog controls apply, including properties, conflicts, plan validity and verification on the provider. Full Access directly applies the required interventions. The new chat features do not extend the MCP delegates.

Below the message you will find the configured model and current permission. Each new chat starts in **Read access**. In the same tab, Pilot remembers the permission chosen for each conversation until the end of the session. The assistant can consult the read-only tools and ask for permission when needed. **Operations** allows you to prepare plans that require confirmation in the message. The console is available exclusively in **Full Access**.

To create a Compose stack from chat, specify the application and host. In **Full Access**, Pilot can use the agent console if the Linux account can access Docker and the installation directory. Docker plans remain available for existing stacks. For HTTPS publication, Pilot first checks the backend and creates a service linked to the container. The service manages the proxy and DNS record it creates and reuses a valid certificate or requests a new one. You can also request separate static resources. If the application requires an initial administrator account, create it in a private environment before exposing the application.

In chats with an AI model, the `page_title` tool offers a short title to the first message and reevaluates it after every five new user messages (1, 6, 11, ...). The title only changes if the main topic changes. The verification uses a separate request that counts toward usage, with the current title and up to five recent questions. If the model does not propose a valid title, Pilot maintains the current one or uses an extract from the first question. The commands managed directly by Pilot and the built-in assistant do not send requests to the model.

During an answer, open the indicator above the message box to see the steps in order and the time spent. If you close the chat, the floating button reopens the detail. In **Response analysis**, the last 100 steps remain, with short labels without arguments or command output.

**Warning** — In Full Access, Pilot immediately executes new Docker, restore, deployment, DNS and proxy requests in the conversation. Earlier proposals keep their original status. The model can also run shell commands without further confirmation on **all enabled hosts**, including hosts that connect during the conversation. Commands can delete data. The model receives command output, which may contain confidential information. Automatic filtering can miss credentials.

To enable a host, install the updated Agent and start it with `--assistant-shell pilot-ai`, indicating an existing Linux account with the necessary privileges. The account name is configured locally. The old `--assistant-console` flag alone does not enable the shell. Human interactive access remains separate. To check the account on host 2, run `/console 2 id -un`. Replace 2 with your host ID. Full Access applies to all enabled hosts.

**Agent console** shows in real time the same Bash session used by AI. It opens at the first command on each host with Bash and an agent that exposes `console.shell.pty.v1`. Commands share directory and variables. The keyboard acts on the AI account. During a Pilot command, you can stop it with Ctrl+C. Hiding the panel keeps the shell active and occupies the host console channel. Use `exit` to get rid of it. Previous agents still run single commands without shared consoles. With **Revoke**, you return to read-only mode and delete the Full Access stored for that chat. By closing the panel, the ongoing intervention continues until the page is connected. When the chat is closed, Pilot releases the console. Also passing to another chat you release the console. Reopening the conversation in Full Access, Pilot requires a new proxy to the server automatically. The proxy expires at the end of the login or after 90 seconds without contact. The changes already applied remain. With `/outcome` you can recover the last account of the conversation interventions.

### Chat

New and saved answers support Markdown, tables and code blocks. OpenAI and Ollama receive [instructions and examples](../internal/server/assistant_format.md) to insert JSON `avel-ui` blocks into the text. Pilot shows the status of a resource with `StatusPanel`, compares more resources with `Card` and `Badge`, reports problems with `Alert` and displays percentages with `Progress`. To try the comparison ask «Compare the hosts in a card with a badge for each one».

The client checks type, fields, tones and sizes. Unknown or invalid blocks remain readable code. The cards represent the model's response and can contain errors. To verify the data use the links to the sources added by the server. The model cannot create actions, upload images or insert active links.

To use OpenAI, set `PILOT_AI_ENABLED=1`, `PILOT_AI_PROVIDER=openai` and `PILOT_AI_MODEL` in the server environment. Recreate the server and store the API key under **Deployment → Secrets** with scope `pilot` and name `openai`. Saving the key takes effect without a restart. To return to local responses, set `PILOT_AI_PROVIDER=guided` and recreate the server.

Set `PILOT_AI_ENABLED=1` and choose `PILOT_AI_PROVIDER`.

- `guided` uses predefined local responses, without model.
- `ollama` requires `PILOT_AI_MODEL` and an `PILOT_OLLAMA_URL` address that can be reached **from the server**, for example `http://ollama:11434` on a private Docker network. Pilot checks the model's capabilities. Without support for instruments, the model can explain the reading chosen by Pilot.
- `openai` requires `PILOT_AI_MODEL` compatible with Responses and function calling. Create the key in the vault with the reserved reference `secret://pilot/openai`. Pilot uses the official endpoint with `store=false`. By choosing this provider, you are authorised to send the application, to a maximum of three previous exchanges and to the results filtered to the external service. No automatic switching from Ollama to OpenAI takes place.

In **Settings → Assistant** you can configure the limits of interventions. The initial values are 30 minutes and 100 calls to the tools per application (`PILOT_AI_TIMEOUT_SECONDS` and `PILOT_AI_MAX_CALLS`), 20 MB cumulatives sent to the provider (`PILOT_AI_INPUT_BYTES`) and 16000 tokens generated by call (`PILOT_AI_OUTPUT_TOKENS`). The shared console includes 5 minutes and 256 KiB per command. Previous agents can apply lower limits.

If the output is truncated Pilot provides the model with an extract, the output code and indications to restrict the verification. Blocks the identical command repetition on the same host during the operation. Up to 5 attempts by consecutive error (`PILOT_AI_RETRIES`), are planned within the limits of the intervention. For temporary errors of the provider only the request to the model is repeated. **Interrupt** stops the request without canceling any changes already applied. The ongoing interventions do not survive the reboot of the server.

The monthly budget OpenAI (`PILOT_AI_MONTHLY_CENTS`, UTC month) is deactivated with zero value. When calling the instruments is exhausted, Pilot asks the model to conclude with the data already collected. If the budget runs out before the synthesis, the chat keeps the sources and the exit codes of the commands. To limit the estimated cost of each OpenAI question set `PILOT_AI_MAX_CENTS` and model prices in cents per million tokens `PILOT_AI_INPUT_CENTS_PER_MILLION` and `PILOT_AI_OUTPUT_CENTS_PER_MILLION`. Use entire positives, rounding the prices for excess. Before each call Pilot estimates a byte token plus 1024 tokens of margin and reserves the full maximum output. The actual count depends on the provider. Also set the limits of spending at the provider.

The chat keeps questions, answers and references in PostgreSQL. `PILOT_AI_RETENTION_DAYS` indicates inactivity days before expiry, 30 by initial setting. Cleanliness is timely. The filter recognizes the common forms of credentials, but cannot identify them all. Avoid pasting confidential data. The separate audit keeps metadata of calls to instruments.

### MCP with delegated access

Pilot acts as an OAuth resource server. We need an external server authorization that manages authentication, consent and release of access tokens. Expose Pilot behind HTTPS, store the original Host header and restrict direct access to the internal HTTP port. Example of configuration for a single client in `.env`:

```dotenv
PILOT_MCP_ENABLED=1
PILOT_MCP_ORIGIN=https://pilot.example.org
PILOT_MCP_ISSUER=https://identity.example.org
PILOT_MCP_PUBLIC_KEY=<base64-encoded RSA SPKI public key in DER format>
PILOT_MCP_CLIENTS='[{"client_id":"diagnostics","sub":"user-123","username":"admin","resources":{"hosts:read":["1"],"services:read":["4"],"projects:read":["studio"]}}]'
```

To get the value of **public key** from a PEM file use `openssl pkey -pubin -in issuer-public.pem -outform DER | openssl base64 -A`. The private key remains at the issuer. To rotate the key or revoke a delegation update the configuration and recreate the server service. Use short-lived tokens. The verification is local with a fixed public key, without introspection or JWKS update.

The client uses `https://pilot.example.org/mcp` with Streamable HTTP, POST JSON-RPC and JSON responses. Versions supported `2025-11-25` and `2025-06-18`. Metadata is in `/.well-known/oauth-protected-resource/mcp`. The Bearer token must be an access JWT with `typ=at+jwt`, RS256, key of at least 2048 bits, `iss`, `aud` containing the complete URL of /mcp, `sub`, `client_id`, `iat`, `exp` and `scope` space-separated. If present, Pilot also checks `nbf`. The browser clients must have the same origin.

| Scope delegate | Permitted resources |
| --- | --- |
| `hosts:read`, `network:read`, `docker:read`, `logs:read` | Host ID |
| `services:read` | ID service |
| `dns:read`, `certs:read`, `proxy:read` | Exact domain |
| `projects:read` | Project name |
| `operations:read` | User Operation ID |
| `docker:plan` | Host ID with `docker:read` |
| `dns:plan`, `proxy:plan` | Domain with the respective read permission |
| `deploy:plan` | Project name with `projects:read`. If you manage a domain, you also need `dns:plan`, `proxy:plan` and `certs:read` on the domain |

Pilot exposes two tools to the model and to MCP clients. Refresh the MCP tool list after upgrading. Direct MCP tool names are no longer accepted. Use `search` to discover the authorized catalog and `execute` to call its methods. Both accept a JavaScript function as `code`.

```json
{"name":"search","arguments":{"code":"() => tools.filter(t => t.name === 'stack_plan')"}}
```

MCP clients start in read-only mode. Add the planning permissions to both the proxy and token to expose the relevant tools. Call example to prepare a plan without performing it.

```json
{"name":"execute","arguments":{"code":"async () => pilot.stack_plan({resource:'1', action:'docker.restart', container:'', stack:'studio'})"}}
```

For a single container use `container_id` value of `docker_status` and leave `stack` empty. For `proxy_plan`, `dns_plan` and `deploy_plan` pass only `resource`. The confirmation and delegation of the console are excluded from the MCP tools.

Each list contains strings. Use `"*"` only to delegate all the resources of the scope. The catalog in `search` is the intersection of delegation and token scopes. For `tools/call` use for example `{"name":"execute","arguments":{"code":"async () => (await pilot.host_status({resource:'1'})).items"}}`. An empty string lists the authorized resources, with a maximum of 30 results and 16 kB data. `logs_search` requires a host ID, `minutes` from 1 to 1440 and `limit` from 1 to 30. Use the VictoriaLogs archive and return times, severity and event categories, without raw messages.

### Write access to configured providers

Administrators can create, edit and delete static resources on configured providers without extra settings. The provider credentials must allow the requested operation. Pilot uses the configured NPM address. Prefer HTTPS because HTTP sends credentials in clear text.

To enable reconciliation for service-managed resources, set `PILOT_PROVIDER_WRITES=1` and use a token limited to the configured DNS zone or configure `PILOT_NPM_URL` with the HTTPS origin of the NPM API. Pilot verifies the TLS chain of management. Route controls use the same hostname on ports 80 and 443 with the domain name in the Host field and SNI.

For NPM 2.17.1 streams, run [the inventory feed](../deploy/listeners.py) on the Linux host running Docker and NPM. It needs Python 3, iproute2 and access to Docker. Set `PILOT_NPM_CONTAINER` to the NPM container name. Create a private directory (mode `0700`), set `PILOT_INVENTORY_SOCKET` to the absolute path of `live` inside it and run `python3 deploy/listeners.py`. In another shell, set `PILOT_INVENTORY_DIR` to that directory and run `docker compose -f compose.yaml -f deploy/compose.streams.yaml up -d`. The server receives a read-only inventory without access to the Docker socket. Manage host port bindings separately in Docker.

With the updated inventory, the creation button indicates the selected resource type. Check the preview and confirm within five minutes. To remove a static resource open it and choose **Delete on the provider**. From **Certificates** you can request an exact name or a wildcard like `*.example.org` in the configured area. For Pilot DNS-01 certificates you can anticipate renewal with **Renew certificate**. Issue and renewal are also available with the only publication of the services enabled. In Reconciliation, **Apply desired state to all providers** refreshes inventories and previews eligible static and service changes across all providers, ignoring search and status filters. Review excluded items before confirming. **Group Preview** covers visible static changes. Both actions recheck the provider, service, inventory revision and proposed changes before each write. The first error interrupts the group and leaves the changes already verified active.

### Migrate an external certificate

After **Take management**, the certificate becomes static and retains the previous renewal. To entrust the renewal to Pilot, reopen the certificate and select **Migrate to DNS-01**. The plan lists the interested and excluded proxy. Confirmation requires a separate certificate for the same name or reuse the verified DNS-01 certificate of Pilot. Pilot updates only the TLS reference of the listed proxy and retains the original certificate in NPM. Disabled, shared, customized or off-covered proxy, streams and redirects keep the original certificate. Migration accepts certificates with only one name, even wildcard. If you stop, check NPM and get back from the original certificate.

### External notifications

Each rule sends events to the panel and, at your choice, to an external channel. For Gotify, configure `PILOT_GOTIFY_URL` with the HTTPS base and save the application token in `secret://monitor/gotify`. For Webhook configure `PILOT_WEBHOOK_URL` with HTTPS destination and save the Bearer token in `secret://monitor/webhook`. The POST JSON contains id, title, message, severity, kind and resource. Use URLs without credentials or queries. Pilot does not follow redirect and does not repeat the sendings with uncertain outcome.

### Deployment targets

To import another environment use **Import or update environment**. Pilot reads the immediate subfolders of `.pilot/` on the chosen branch. Previous projects keep the original `.pilot/` or `.pilot/targets/<environment>/` routes. The legacy configurations of `PILOT_PROJECTS` remain readable for compatibility.

**Diagnosis in chat**. Read-only access limits the assistant to queries. Copilot can compare the last-hour HTTP samples, the 95° percentile of latency and alarms with deploy history. With a valid Docker scan can also prepare the update of a single image. Use the card in the message to check dependencies, digests and expected interruptions, confirm or cancel. The card follows the execution and distinguishes the job status from HTTP verification.

To analyze a service, use `/diagnose 1` by replacing 1 with the service ID. If the associated container is stopped, **Prepare to start the service** proposes the plan to be examined. You can also use `/recover 1`. Confirm the plan only after checking host, container and impact. **Learn more** rereads a negative or incomplete HTTP verification.

### Automatic service recovery

Restore is disabled by default and also works without the AI model. To enable it on a sacrificial application service, connect the service to the local Docker container through its full ID. Set up the exact control URL on the server in `PILOT_MONITOR_URLS` and the `ID_HOST/ID_CONTAINER` torque in `PILOT_AUTONOMOUS_TARGETS`. Both accept separate lists from commas. Use an endpoint that supports HEAD, without credentials or queries. Exclude Pilot, its components and administrative access services. The server relies on the operator selection to identify these services.

After you recreate the server, open **Monitoring → Recovery** as administrator. Check host and full ID, choose from 3 to 10 consecutive errors, from 15 to 1440 minutes minimum waiting and the notification channel. The panel is always available. Telegram, Gotify and Webhook require the configuration of notifications and its secret.

Samples must be followed by authorization, recent and far to the maximum 12 seconds between them. They count missing answers and HTTP 5xx errors. Maintenance, a change of destination and an expired inventory block sending. **Suspend** revokes the rule for future envoys. A command already delivered can end. Recreation of the container requires a new authorized ID and a new rule.

Pilot requires Docker verification and two successful HTTP controls after rebooting. After 90 seconds without confirmation report availability as uncertain. It waits for a positive feedback and the expiration of the range before it intervenes again. The history in Monitoring → Restoration reports the last 20 interventions. Host events categories are available with VictoriaLogs. Time correlation is a clue to check. A reboot is not reversible. The rollback of the releases remains subject to the rules of the project and requires a healthy compatible release.
