# Local development and releases

Build p2pstream from source, run the local development stack, and understand how branches turn into published releases.

## Prerequisites

- GNU Make and the Go version in `go.mod`.
- [Bun](https://bun.sh/) for the management UI and documentation site. Use the version pinned in each `package.json` (currently 1.4.5).
- Docker Engine with the Compose plugin for the container targets.
- Python 3 and Bash for the local development token and the checks in `make verify`.

## Make targets

| Target | What it does |
| --- | --- |
| `make dev` | Starts the Vite management UI, a live-reloading server, and a local agent, then prints the management URL. |
| `make test` | Runs the Go tests, the vendored Yamux tests, and the management UI typecheck. |
| `make verify` | Runs the clean-tree CI gate described below. |
| `make build` | Builds the management UI and the server binary. |
| `make docker-build` | Builds the runtime image as `p2pstream:local`. |
| `make docker-smoke` | Runs the Docker Compose smoke test. See [Build inputs, provenance and Docker smoke tests](./build-security). |

## Local bind addresses

`make dev` and `make run` bind management to `127.0.0.1` by default; Vite also binds loopback. Explicit `MANAGEMENT_BIND_ADDRESS` settings in the environment or `.env` are preserved for intentional remote access. Existing database-configured public listeners are unchanged.

## First local login

Open the management URL printed at startup. When setup requires a token, use your configured `MANAGEMENT_SETUP_TOKEN` or read `${CONFIG_DIR:-p2pstream-data}/setup-token` on the server. Create the first account within five minutes. See [First login](../getting-started/first-login) for the direct loopback exception and recovery.

## Development agent token

Without an explicit `AGENT_TOKEN`, `make dev` and `make run` use Python 3 to generate a random 256-bit token once at `${CONFIG_DIR:-p2pstream-data}/.local-dev/agent-token`. Its directory is private (`0700`) and the token file is `0600`, ignored by Git, and published atomically without printing the credential.

Keep this file with your development database: bootstrap startup updates the stored agent token hash, so deleting the file or changing from an explicit token to the generated default changes that agent's credential on the next start. The first upgrade from the old public development fallback intentionally replaces that insecure token once.

An explicit `AGENT_TOKEN` (at least 32 characters) always takes precedence and is never written to this file. Unsafe or malformed saved files cause an error rather than silent replacement.

## Browser tests and screenshots

From the repository root, install the management dependencies and Chromium. The screenshot fixture also uses the `sqlite3` CLI.

```bash
make frontend-install
(cd web/management && bun run e2e:install)
make docs-screenshots
```

The last command overwrites the gallery PNGs in `docs/assets/new/`. Use free ports for the fixture because its cleanup step stops processes on the configured ports. The defaults are 19091 for management, 5173 for Vite, 19080 for HTTP and 19443 for HTTPS. Override them with `DOCS_SCREENSHOT_MANAGEMENT_PORT`, `DOCS_SCREENSHOT_FRONTEND_PORT`, `DOCS_SCREENSHOT_HTTP_PORT` and `DOCS_SCREENSHOT_HTTPS_PORT`.

Browser test and documentation screenshot runners generate separate agent and administrator credentials per invocation and share them through the runner environment with their backend and workers. Helpers require those values and have no static fallback.

Fixture listeners bind loopback; disposable databases keep the production welcome seed but disable its default public listeners before any socket opens. Tests explicitly enable their own loopback listeners.

`bun run e2e:sites` uses only a built UI and a disposable Go server in a private temporary directory; run `bun run build` first. The default E2E and screenshot configurations also start Vite. Treat retained traces and test reports as private: they can contain credentials from that disposable run.

## Verification gate

`make verify` is a clean-tree CI-style gate: run it with no staged, unstaged, or untracked files. It regenerates code and fails if generation leaves any tracked diff or untracked generated file, then runs installer syntax and lifecycle checks, Docker downloader, smoke runner and fixture tests, Go tests and vet, the separate Yamux suite and short race tests, management UI unit tests, typecheck, and production build. GitHub Actions runs those checks and also builds the runtime Docker image.

For benchmark packets, validation receipts, and investigation handoffs, follow [Evidence storage and handoff](./evidence). Raw evidence is maintained in a separate private repository.

## Database migrations

Database migrations use the embedded Goose library at runtime. Existing databases must already have Goose migration history; see [Upgrades](../operations/upgrades) before using an older database or backup.

For one-off migration scaffolding, run the pinned CLI outside the tracked tool set:

```bash
go run github.com/pressly/goose/v3/cmd/goose@v3.27.3 -dir internal/db/migrations -s create example_change sql
```

## Documentation site

The documentation is a VitePress site in `docs/`:

```bash
cd docs
bun install --frozen-lockfile
bun run docs:dev
```

Use `bun run docs:build` to check a production build. The output in `docs/.vitepress/dist/` includes the sitemap and [machine-readable docs](../reference/llms). The Pages workflow deploys from `main`.

## Branches

Development happens on the `dev` branch.

| Branch | Purpose |
| --- | --- |
| `dev` | Target for normal feature and dependency pull requests. Rebuilt nightly as the `nightly` image. |
| `staging` | Merge `dev` here to publish staging binaries and images for validation. |
| `main` | Merge `staging` here only when you want to publish a stable release. |

## Releases

GitHub Actions verifies the project and publishes each release in one automatic workflow. A `staging` push publishes a unique `vX.Y.Z-staging.N` prerelease; stable publishing is dispatched from `main` with an exact `vX.Y.Z`.

Both channels:

1. Build Linux `amd64`/`arm64` binaries and images.
2. Generate and verify a canonical SHA-256 manifest.
3. Publish immutable version and commit aliases.
4. Create a draft GitHub release, download and compare its assets with the verified build, then publish the draft.
5. Move only the matching channel alias, `staging` or `latest`.

Managed agents verify release identity and asset digests using GitHub Releases. Operators can also verify [signed image provenance](./build-security).

A scheduled nightly workflow builds the current `dev` branch and publishes the Docker-only `ghcr.io/kirari04/p2pstream:nightly` tag. Nightly images are for development validation and should not be used as repeatable production pins.

## Related links

- [Docker reference](../reference/docker) for image tags and channels
- [Upgrades](../operations/upgrades)
- [Managed agent updates](../operations/managed-agent-updates)
- [License](../reference/license)
