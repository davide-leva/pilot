# AvelStudio · Ideas for Pilot

## Proxmox VE

Inventory, topology and metrics require only read access. VM and LXC management is optional. Pilot checks token permissions for each operation.

- [x] **[PVE and inventory providers](USER_GUIDE.md#proxmox-ve)** — Read-only inventory of nodes, VMs, LXC containers and storage by source. Encrypted tokens in the vault, manual and periodic synchronization, source identification and VMID and stale data indication.
- [x] **[Topology](USER_GUIDE.md#network-devices-and-topology-links)** — Pilot connects VM and LXC to the PVE node, recognizes hosts with agent and asks the administrator to resolve ambiguous matches. After a migration, it updates the map while maintaining manual links.
- [x] **[Overview and metrics](USER_GUIDE.md#pve-metrics-in-the-overview)** — Three resizeable panels with independent node and origin filters. Node status, CPU and RAM, assigned resources and use of guests, capacity and use of storage.
- [x] **[Basic VM management](USER_GUIDE.md#manage-pve-virtual-machines)** — Start, turn off and restart from VM detail with the same inventory token, confirm name, node and VMID and outcome in Task.

### PVE extensions

1. [x] **LXC Management** — Start, graceful shutdown and restart.
2. [x] **Snapshot** — History, creation, removal and restoration with confirmation.
3. [x] **Impact** — Host, stack, container, services and domains involved.
4. [x] **Backup** — Start, last visible copy and protection status.
5. [x] **History and optimization** — CPU and RAM with sample-based indications collected.
6. [x] **Resources and startup** — CPU, RAM and automatic start.
7. [x] **Orchestrated maintenance** — Service window, snapshot, restart and return controls.
8. [x] **Internal networks** — Connections between ports, bonds, bridges, VLANs, SDN networks and VM and LXC interfaces in topology.

## Features already available

### Overview and navigation

- **Customize the overview** — Each user can choose indicators and panels, filter individual cards, drag them between columns and insert horizontal separators. The edges allow you to resize cards up to four columns. Host status and Monitoring have a minimum of two columns when the space allows it.
- **Header and search** — The chip before Search shows the Git tag of the release or DEV in yellow. Global research with Ctrl+K finds pages and resources.
- **Activities and notifications** — Pilot collects recent operations, alerts and resets. Each user manages the notification read status.

### Infrastructure and services

- **Network Topology** — Pilot detects networks and hosts. The topology integrates the PVE inventory and also supports manual equipment and links.
- **Docker** — Pilot shows updates, shared networks, container dependencies, published ports, volumes and bind mount. Dependencies can be consulted before intervention on containers.
- **Log and Monitoring** — Live log of host, container and Compose services, optional historical with VictoriaLogs, availability controls and maintenance windows.
- **Provider and publication** — Inventory and reconciliation for Cloudflare and Nginx Proxy Manager, DNS management, proxy and certificates. The lab includes the [verification cases for routes, redirects and streams](./ARCHITECTURE.md#shared-networks-proxies-and-streams).

### Deployment and assistant

- **GitOps projects** — Import from Gitea, pipeline, manifest in `.pilot/`, image and dependencies verification, deployment history and rollback of compatible releases.
- **Secrets** — Encrypted archive, references for stacks and services, rotation of values and application of variables to the confirmed deploy.
- **Assistant and MCP** — Integrated chat on the server, consultation of authorized data and preparation of plans with confirmation and tracking of operations.

For operational procedures see the [user guide](USER_GUIDE.md). The [Plan B17](PRODUCTION.md) remains separated from the ideas for PVE.
