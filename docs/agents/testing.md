# Testing

- Go tests sit beside each package (`*_test.go`); `web/security_test.go` covers
  the server boundary, `announce/resource_limits_test.go` the bounds.
- Dashboard JavaScript: `node --test scripts/dashboard.test.mjs`
  (`npm run test:web`).
- CI (`.github/workflows/ci.yml`) runs `npm ci`, the asset check, `go vet`,
  `go test -race` with coverage and a static build. `release.yml` repeats
  `npm run check:web`, vet and race tests before building binaries.
- Tests must stay isolated: no announces to external trackers, no real peers.
- On Windows a full parallel run has crashed inside the Go runtime; rerun with
  `GOMAXPROCS=2` and keep every assertion enabled.
- Compilation does not prove the installed binary or the Windows launcher
  work; report those as separate evidence.
