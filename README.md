<p align="center">
  <img src="docs/assets/avel-logo.svg" alt="AVEL" width="180">
</p>

<h1 align="center">Pilot</h1>

<p align="center">
  Manage hosts, Docker containers and services from one dashboard.
</p>

<p align="center">
  <a href="docs/USER_GUIDE.md"><strong>User guide</strong></a> ·
  <a href="docs/BACKUP.md">Backup &amp; restore</a> ·
  <a href="https://github.com/davide-leva/pilot/releases/tag/v0.1.2">Release v0.1.2</a>
</p>

## 1. Install the server

On **Linux amd64**, install Docker with Compose, curl and OpenSSL. Run these commands in an empty directory.

```sh
curl -fsSLo compose.yaml https://raw.githubusercontent.com/davide-leva/pilot/v0.1.2/compose.yaml
sed -i 's|build: ./deploy|image: ghcr.io/davide-leva/pilot:0.1.2|' compose.yaml
(umask 077; set -C; echo "POSTGRES_PASSWORD=$(openssl rand -hex 32)" > .env)
docker compose up -d --wait
docker compose exec -T server /pilot-server setup-code
```

Open [Pilot](http://127.0.0.1:8090), enter the setup code within **10 minutes** and set the `admin` password.

## 2. Connect an agent

On each **Debian or Ubuntu amd64** host running systemd, install the agent package.

```sh
curl -fLO https://github.com/davide-leva/pilot/releases/download/v0.1.2/pilot-agent_0.1.2_amd64.deb
sudo apt install ./pilot-agent_0.1.2_amd64.deb
```

> **Remote hosts** · Set `PILOT_AGENT_BIND_IP` in the server’s `.env` to its private IP, then run `docker compose up -d --wait` again on the server.

In **Settings → Agent**, enter the server address and port `8091`. Select **Generate command** and run it in Bash on the host. [Agent setup guide →](docs/USER_GUIDE.md#connect-an-agent)
