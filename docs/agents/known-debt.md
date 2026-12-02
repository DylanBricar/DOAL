# Known debt

## Authored files above 400 lines

| Lines | File |
| --- | --- |
| 1145 | `main.go` |
| 608 | `peerwire/proxy.go` |
| 604 | `announce/scheduler.go` |
| 604 | `dht/dht.go` |
| 588 | `web/handlers.go` |
| 577 | `announce/scheduler_test.go` |
| 533 | `announce/client_emulator.go` |
| 495 | `web/handlers_test.go` |
| 489 | `announce/announcer_test.go` |
| 488 | `peerwire/server.go` |
| 417 | `announce/announcer.go` |
| 417 | `config/config_test.go` |
| 407 | `bandwidth/dispatcher.go` |
| 401 | `bandwidth/dispatcher_test.go` |

`web/static/index.html` holds the whole UI script inline; consider splitting it
when it is next changed substantially.

## Gaps

- `torrent/trackers.go`, `bandwidth/organic_speed.go` and
  `bandwidth/random_speed.go` have no dedicated test file (covered indirectly).
- The Windows launcher has no automated test.
