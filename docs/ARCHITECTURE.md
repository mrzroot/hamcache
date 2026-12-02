# HAMCACHE Architecture

HAMCACHE separates registry protocol handling, content-addressed storage, security enforcement, and lockfile bundling into clean Go packages:

- `internal/gateway`: Reverse proxy routing (`/npm/*`, `/pypi/*`, `/v2/*`), `RegistryAdapter` interface, and `singleflight` request coalescing.
- `internal/storage`: Content-addressed blob filesystem (`blobs/sha256/<2-char>/<digest>`) paired with SQLite (`artifacts`, `requests`, `tokens`) and LRU quota eviction.
- `internal/security`: SSRF IP validation, SHA-256 salted token auth, path traversal sanitization, and download size caps.
- `internal/resolver`: Parsers for `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`, `requirements.txt`, `poetry.lock`, and `uv.lock`.
- `internal/bundle`: Portable `.hcb` tar.gz packager with `manifest.json` SHA-256 verification.
- `internal/api`: Admin REST API (`/api/health`, `/api/stats`, `/api/artifacts`, `/api/requests`, `/api/tokens`, `/api/cache/clean`) and static dashboard serving.
