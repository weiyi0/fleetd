# fleetd

[中文](README.zh-CN.md) · [Documentation](https://weiyi0.github.io/fleetd/)

Self-hosted monitoring and remote control for a small fleet of Linux servers and routers. One server, one
small agent per machine, and a web admin page for metrics, alerts, commands and a terminal.

![Machines overview](docs/screenshots/overview.png)

The point of fleetd: **a compromised server cannot run commands on your machines.** Every command is signed
in your browser with a key the server never sees, and each agent decides for itself what it allows.

## Features

- **Monitoring**: CPU, memory, load, disks, network rates, failed systemd units, Docker containers, WireGuard
  peers, with 7 days of history.
- **Alerts**: offline machines, sustained high CPU / memory, full disks, failed services, unhealthy containers,
  stale WireGuard handshakes. E-mail optional.
- **Commands and terminal**: run a command on many machines at once, or open a shell in the browser. Both
  require your signature; agents refuse anything else.
- **Per-machine permissions**: `monitor`, `allowlist` (named actions only) or `full`, set in the agent's
  own config.
- **Agents dial out**: no inbound ports on managed machines, works behind NAT. Traffic is end-to-end encrypted
  with Noise (WireGuard's primitives).
- **One-line install** on systemd hosts and OpenWrt / iStoreOS, and **signed remote updates**.
- Single static binaries, server in Go with PostgreSQL.

The admin page is available in English and Chinese.

## Screenshots

| Machine detail | Signed commands on several machines |
|---|---|
| ![Machine detail](docs/screenshots/machine.png) | ![Commands](docs/screenshots/commands.png) |

## How it compares

| | fleetd | Nezha | Zabbix | Ansible |
|---|---|---|---|---|
| Agent behind NAT | yes | yes | yes | no (SSH in) |
| Remote commands | signed by your browser | trusted to the panel | opt-in, unsigned | over SSH |
| Server compromise can run commands | **no** | yes | if enabled | n/a |
| Footprint | one 7 MB agent | one agent | agent + heavy server | none on hosts |

## Quick start (Docker)

```sh
git clone https://github.com/weiyi0/fleetd && cd fleetd
docker compose up -d
docker compose run --rm fleetd admin-add admin   # set a password; add -totp for two-factor
```

Open <http://localhost:8480>. For anything beyond a local try-out, put it behind HTTPS (see below).

## Production setup

1. **Release key** (on your own computer, once). It signs agent builds; keep it offline and backed up.

   ```sh
   go run ./server/cmd/fleetd-release keygen -key release.key   # prints release_key
   ```

2. **Server**: build with `VERSION=0.1.0 deploy/build.sh`, then on the server host:

   ```sh
   install -m 755 bin/fleetd-server-amd64 /usr/local/bin/fleetd-server
   useradd -r -s /usr/sbin/nologin fleetd
   mkdir -p /etc/fleetd && cp deploy/server.example.yaml /etc/fleetd/server.yaml   # edit it, set release_key
   fleetd-server -config /etc/fleetd/server.yaml keygen
   chown -R root:fleetd /etc/fleetd && chmod 640 /etc/fleetd/server.yaml /etc/fleetd/server.key
   fleetd-server -config /etc/fleetd/server.yaml admin-add -totp admin
   cp deploy/fleetd-server.service /etc/systemd/system/ && systemctl enable --now fleetd-server
   ```

   Put a reverse proxy with HTTPS in front of `127.0.0.1:8480` and forward WebSockets, for example with nginx:

   ```nginx
   location / {
       proxy_pass http://127.0.0.1:8480;
       proxy_http_version 1.1;
       proxy_set_header Host $host;
       proxy_set_header Upgrade $http_upgrade;
       proxy_set_header Connection "upgrade";
       proxy_set_header X-Forwarded-For $remote_addr;
       proxy_set_header X-Forwarded-Proto https;
       proxy_read_timeout 3600s;
   }
   ```

3. **Agent builds**: upload `bin/fleetd-agent-<version>-<arch>.release` in the admin page under Settings.

4. **Signing key**: in Settings, create a signing key in your browser. It is added to every agent installed
   afterwards.

5. **Machines**: copy the install command from Settings and run it as root on each machine:

   ```sh
   curl -fsSL https://fleetd.example.com/install.sh | sh -s -- --permission full
   ```

   The machine appears under "Waiting for approval". Check that the fingerprint matches the one printed by the
   installer, then approve it.

To update agents, build a new version, upload it, update one machine first, then the rest.

## Development

```sh
cd web && npm install && npm run dev     # UI dev server, proxies /api to 127.0.0.1:8480
go test ./...                            # unit tests
FLEETD_TEST_DB=postgres://user:pass@localhost/postgres?sslmode=disable go test ./...   # plus end-to-end
```

Layout: `server/` (server, release tool), `agent/`, `proto/` (shared protocol), `web/` (admin UI),
`deploy/` (configs, build script), `docs/` (this documentation site: `cd docs && npm install && npm run dev`). Read [docs/design.md](docs/design.md) for the architecture and security model.

## Security

See [SECURITY.md](SECURITY.md) for how to report a vulnerability and a hardening checklist.

## License

[MIT](LICENSE)
