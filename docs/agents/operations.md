# Operations

- `release.yml` runs on every push to `main` (and manually): checks, then
  cross-platform binaries with checksums published as a GitHub release. Check
  its publication environment before pushing.
- Windows launcher `scripts/start-windows.ps1`: placed beside `doal.exe`,
  `config.example.json` and `clients/`; starts DOAL once, waits for the UI on
  port 5082, uses `%LOCALAPPDATA%\DOAL`, never overwrites existing config or
  profiles, and swaps a staged `doal.pending.exe` after the old process exits.
- Never start, restart or replace a running user instance without explicit
  authorization.
