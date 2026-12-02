# DOAL

Local BitTorrent tracker test client with protocol and traffic simulation,
rewritten in Go from JOAL. Single Go binary (Go 1.27, module `doal`) with an
embedded web UI (Tailwind CSS 4 and Lucide assets built by npm, Canvas chart,
STOMP over WebSocket).

## Commands

| Task | Command |
| --- | --- |
| Go tests | `go test ./... -count=1 -timeout=120s` |
| Go tests with race detector (CI) | `go test ./... -count=1 -timeout=120s -race` |
| Vet | `go vet ./...` |
| Build | `go build -trimpath -ldflags="-s -w" -o doal .` |
| Run locally | `./doal --conf=. --port=5082 --path-prefix=doal` (needs `DOAL_SECRET_TOKEN`) |
| Web assets install | `npm ci` |
| Rebuild embedded assets | `npm run build:web` |
| Dashboard JS tests | `npm run test:web` |
| Assets in sync (release gate) | `npm run check:web` |

On Windows, if the parallel suite crashes in the Go runtime, rerun it with
`GOMAXPROCS=2`; never disable a test.

## Critical rules

- The administrative HTTP/WebSocket server binds to `127.0.0.1` only. Never
  expose it; remote access goes through an SSH tunnel or a same-host HTTPS/WSS
  proxy.
- Never publish or log `DOAL_SECRET_TOKEN`; prefer the environment variable over
  `--secret-token`.
- Tests stay isolated and never announce to external trackers or real peers.
- Keep the outbound network policy fail-closed (see
  [security](docs/agents/security.md)).
- `web/static/app.css` and `web/static/lucide.min.js` are required embedded build
  outputs: regenerate them with `npm run build:web` and commit them in sync.
- Every push to `main` runs `release.yml` and publishes binaries.

## Where to look

| Topic | File | Read when |
| --- | --- | --- |
| Shared baseline | [docs/agents/engineering-standards.md](docs/agents/engineering-standards.md) | Every code change |
| Architecture | [docs/agents/architecture.md](docs/agents/architecture.md) | Navigating packages and the web UI |
| Security | [docs/agents/security.md](docs/agents/security.md) | Network, peers, proxy, auth, imports |
| Testing | [docs/agents/testing.md](docs/agents/testing.md) | Choosing and running checks |
| Operations | [docs/agents/operations.md](docs/agents/operations.md) | Release workflow and Windows launcher |
| Known debt | [docs/agents/known-debt.md](docs/agents/known-debt.md) | Touching large files |
| Configuration and features | [README.md](README.md) | Config fields, CLI flags, feature list |
