# Security

- The admin server always binds to `127.0.0.1`. WebSocket auth uses
  `DOAL_SECRET_TOKEN` (32+ characters); the value `x` disables auth for local
  development only. Never publish the token or expose the clear-text port.
- Tracker announces: public HTTP(S) destinations only by default. Reject
  malformed URLs, embedded credentials, HTTPS-to-HTTP redirects and private or
  special-use destinations; pin direct-connection DNS results against
  rebinding. `allowPrivateNetworks` is an explicit opt-in for trusted isolated
  labs, and proxy mode requires it because the proxy resolves DNS itself.
- Peer data is fail-closed: without a verified local file, advertise an empty
  bitfield and reject requests; never manufacture random bytes. The piece proxy
  (off by default) serves only SHA-1-verified pieces from a globally bounded
  cache cleared at shutdown, and rejects private peers unless opted in.
- The matched lab ring is off by default and limited to 2-8 counterparties.
- Torrent imports validate metainfo before registration and reject duplicate
  info hashes and existing filenames. Data files are verified (size and every
  piece SHA-1) before use.
- Diagnostic downloads exclude identifiers, configuration and history text.
- Keep resource limits on peers, DHT, announces and caches (see
  `announce/resource_limits_test.go`).
