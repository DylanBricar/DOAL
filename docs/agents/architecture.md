# Architecture

| Path | Role |
| --- | --- |
| `main.go` | Engine, CLI flags, start/stop/pause/rotate |
| `tracker_stats.go` | Per-tracker statistics shown in the UI |
| `config/` | JSON configuration and validation |
| `torrent/` | Bencode parser, validated imports, tracker lists, fsnotify watcher |
| `bandwidth/` | Speed dispatcher, organic and uniform speed models, per-torrent flow |
| `announce/` | HTTP tracker announces, scheduler with jitter, client emulation, uTLS, download lifecycle, matched lab ring |
| `peerwire/` | BT handshake, BEP 10, PEX, verified piece cache, on-demand piece proxy |
| `dht/` | Private participatory DHT node (BEP 5) |
| `networkpolicy/` | Public/private destination policy shared by outbound code |
| `persistence/` | Upload stats file |
| `web/` | HTTP + WebSocket server, STOMP 1.2, message handlers |
| `web/static/` | Embedded UI: `index.html`, built `app.css`, `lucide.min.js`, favicon |
| `web/assets/input.css` | Tailwind source for `app.css` |
| `clients/` | 94 BitTorrent client profiles (`.client`) |
| `scripts/` | Asset sync, dashboard tests, Windows launcher |

- Runtime data (`config.json`, `clients/`, `torrents/`, `upload-stats.txt`) lives
  in the `--conf` directory; the Windows launcher uses `%LOCALAPPDATA%\DOAL`.
- UI: local control dashboard with size-controlled Canvas charts and Lucide
  icons. Keep `app.css` and `lucide.min.js` synchronized with the build.
