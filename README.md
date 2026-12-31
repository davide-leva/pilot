<p align="center">
  <img src="docs/assets/avel-logo.svg" alt="AVEL" width="180">
</p>

<h1 align="center">Pilot</h1>

<p align="center">
  A self-hosted dashboard for Linux hosts, Docker stacks and Proxmox VE.
</p>

<p align="center">
  <a href="docs/USER_GUIDE.md"><strong>User guide</strong></a> ·
  <a href="docs/USER_GUIDE.it.md"><strong>Guida in italiano</strong></a> ·
  <a href="https://github.com/davide-leva/pilot/releases/latest">Latest release</a>
</p>

[![Pilot overview with host load, connected agents and service status](docs/assets/guide/dashboard-en.png)](docs/USER_GUIDE.md#overview)

## What can I do with Pilot?

**Start with one host.** See which containers are running, how much memory they use and which ports they expose. Connect other tools as you need them.

| I want to… | Where to start |
| --- | --- |
| Find out why a website is down | [Trace the request](docs/USER_GUIDE.md#dependencies) through DNS, proxy, certificate, host and container. |
| Update a stack without surprises | [Review Docker dependencies](docs/USER_GUIDE.md#docker) and check which containers will restart. |
| Give an app an HTTPS address | [Publish a service](docs/USER_GUIDE.md#publish-a-service) with Cloudflare and Nginx Proxy Manager. |
| See what runs on a VM | [Explore Proxmox VE](docs/USER_GUIDE.md#proxmox-ve) and inspect affected services before maintenance. |
| Ship a build from Gitea | [Import a project](docs/USER_GUIDE.md#projects), connect secrets and follow the deployment. |

[![Pilot highlights an application error even though the domain responds](docs/assets/guide/dependencies-en.png)](docs/USER_GUIDE.md#dependencies)

*Studio returns HTTP 200 on its home page and 502 on its application check. The service view shows where to investigate next.*

## Quick start

> Pilot is designed for a private management network. The commands below use the latest stable release. The guides and screenshots follow the current source tree. Some features require a newer server or agent.

### 1. Install the server

On **Linux amd64**, install Docker with Compose, curl and OpenSSL. Run these commands in an empty directory.

```sh
release=$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/davide-leva/pilot/releases/latest)
tag=${release##*/}
curl -fsSLo compose.yaml "https://raw.githubusercontent.com/davide-leva/pilot/$tag/compose.yaml"
sed -i 's|build: ./deploy|image: ghcr.io/davide-leva/pilot:latest|' compose.yaml
(umask 077; set -C; echo "POSTGRES_PASSWORD=$(openssl rand -hex 32)" > .env)
docker compose up -d --wait --pull always
docker compose exec -T server /pilot-server setup-code
```

Open [Pilot](http://127.0.0.1:8090), enter the setup code within **10 minutes** and set the `admin` password.

### 2. Connect an agent

On each **Debian or Ubuntu amd64** host running systemd, install the agent package.

```sh
release=$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/davide-leva/pilot/releases/latest)
tag=${release##*/}
package="pilot-agent_${tag#v}_amd64.deb"
curl -fsSLO "https://github.com/davide-leva/pilot/releases/download/$tag/$package" &&
  sudo apt install "./$package"
```

> **Remote hosts** · Set `PILOT_AGENT_BIND_IP` in the server’s `.env` to its private IP, then run `docker compose up -d --wait` again on the server.

In **Settings → Agent**, enter the server address and port `8091`. Select **Generate command** and run it in Bash on the host. [Agent setup guide →](docs/USER_GUIDE.md#connect-an-agent)

### 3. Check your first host

Open **Overview** and look for the connected agent. Choose **Infrastructure → Docker** to inspect its containers. If the host has no IP or version yet, [check the first heartbeat](docs/USER_GUIDE.md#connect-an-agent).

## Explore further

- **Get started** · [English guide](docs/USER_GUIDE.md) · [Guida italiana](docs/USER_GUIDE.it.md) · [Backup and restore](docs/BACKUP.md)
- **Run from source** · [Development setup](docs/REFERENCE.md#build-and-run-locally) · [Architecture](docs/ARCHITECTURE.md) · [API](api/openapi/pilot.yaml)
- **Plan an upgrade** · [Releases](docs/RELEASE.md) · [Production checklist](docs/PRODUCTION.md) · [Roadmap](docs/ROADMAP.md)
