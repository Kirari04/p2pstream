<p align="center">
  <img src="docs/public/logo-mark.svg" width="96" height="96" alt="p2pstream logo">
</p>

# p2pstream

p2pstream is a self-hosted public reverse proxy with a web management UI. It routes public traffic to services the server can reach directly, or to services on private networks through outbound agent connections.

## Features

- **Remote agents** reach private networks through outbound tunnels without opening inbound ports on agent hosts.
- **Agent pools** balance a route across agents, with optional retries through another agent.
- **Built-in TLS** issues and renews certificates from the UI, wildcards included.
- **Rate limits** with four algorithms and custom keys per rule.
- **WAF challenges** with captcha and waiting rooms.
- **Route sign-in** with local users or forward auth.
- **Live tracing** of where a request was blocked, cached, or routed.
- **Draft Sites** to prepare changes without touching live traffic.
- **Agent updates** rolled out from the UI.
- **One console** for multiple instances.

## Quick Start

You need Linux amd64/arm64, a local Docker Engine accessible over a Unix socket, the Compose plugin, and curl.

```bash
curl -fsSL https://raw.githubusercontent.com/Kirari04/p2pstream/main/scripts/setup-server.sh | sh
```

The script creates `compose.yaml` and `.env` in `./p2pstream`, starts the server, and prints the local management URL. The script asks ipify for the public IPv4 address to use in agent links. Supply [a hostname](https://kirari04.github.io/p2pstream/getting-started/quickstart#optional-one-command-setup) to skip the lookup.

Docker initially publishes management on loopback. To get started, open `https://localhost:8081` on the server or through SSH port forwarding, and create the first admin user within 5 minutes of server start. Run `docker compose exec p2pstream cat /data/setup-token` from the Compose directory and paste the generated token into the setup form. Restarting before setup replaces the generated token. Manual deployments can provide `MANAGEMENT_SETUP_TOKEN` instead.

**Backups and upgrades.** Stop the server and back up the database before upgrading. The first start encrypts stored outbound credentials and WAF secrets. Back up `p2pstream.db.key` separately and restrict access to it. A custom SQLite path uses the same filename with `.key` appended. Restoring an encrypted database requires its matching key. Keep pre-upgrade backups private and restore a pre-upgrade backup for rollback. Password recovery revokes all management API tokens on the instance.

To open management to agents and remote operators, use your own domain, change ports, or set up the two files by hand, see the [Docker Compose quickstart](https://kirari04.github.io/p2pstream/getting-started/quickstart).

The server publishes ports `80` and `443` for public traffic and `8081` for the management UI, API, and agent connections. Compose includes a [server updater](https://kirari04.github.io/p2pstream/operations/server-updates) with host-level Docker access and automatic installation disabled by default.

## Documentation

Full documentation is at <https://kirari04.github.io/p2pstream/>.

| Topic | Pages |
| --- | --- |
| Install | [Quickstart](https://kirari04.github.io/p2pstream/getting-started/quickstart), [first login](https://kirari04.github.io/p2pstream/getting-started/first-login), [Docker Compose details](https://kirari04.github.io/p2pstream/getting-started/docker-compose) |
| Publish apps | [Publish a service](https://kirari04.github.io/p2pstream/guides/publish-a-service), [expose a home lab app](https://kirari04.github.io/p2pstream/guides/expose-a-home-lab-app), [agents](https://kirari04.github.io/p2pstream/concepts/agents) |
| Secure | [TLS](https://kirari04.github.io/p2pstream/concepts/tls), [WAF](https://kirari04.github.io/p2pstream/reference/waf), [identity-aware access](https://kirari04.github.io/p2pstream/reference/access-control), [security hardening](https://kirari04.github.io/p2pstream/operations/security-hardening) |
| Operate | [Upgrades](https://kirari04.github.io/p2pstream/operations/upgrades), [managed agent updates](https://kirari04.github.io/p2pstream/operations/managed-agent-updates), [backup and restore](https://kirari04.github.io/p2pstream/operations/backup-restore), [troubleshooting](https://kirari04.github.io/p2pstream/operations/troubleshooting) |
| Reference | [Configuration](https://kirari04.github.io/p2pstream/reference/configuration), [Docker images and tags](https://kirari04.github.io/p2pstream/reference/docker), [ports](https://kirari04.github.io/p2pstream/reference/ports) |

## Development

```bash
make dev      # management UI, live-reloading server, and a local agent
make test
make verify   # clean-tree CI gate
```

Open pull requests against `dev`. See [Local development and releases](https://kirari04.github.io/p2pstream/development/local-development) for the remaining targets, migrations, the branch flow, and the release process.

## License

p2pstream is licensed under the GNU Affero General Public License version 3 or later (`AGPL-3.0-or-later`). See [LICENSE](LICENSE) and [NOTICE](NOTICE).
