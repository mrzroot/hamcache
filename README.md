<p align="center"><a href="https://mrzroot.github.io/hamcache/"><picture><source media="(prefers-color-scheme: dark)" srcset=".github/assets/mrz-banner-dark.svg"><img src=".github/assets/mrz-banner-light.svg" alt="HAMCACHE — Download Once. Build Anywhere." width="100%"></picture></a></p>

<p align="center">
  <a href="LICENSE"><img alt="License Apache-2.0" src="https://img.shields.io/github/license/mrzroot/hamcache?style=flat-square"></a>
  <img alt="Go &amp; SQLite" src="https://img.shields.io/badge/Go-SQLite%20%2B%20SHA--256-059669?style=flat-square">
  <img alt="npm · PyPI · Docker V2" src="https://img.shields.io/badge/registries-npm%20%7C%20PyPI%20%7C%20OCI-0284c7?style=flat-square">
  <a href="https://github.com/mrzroot/hamcache/commits"><img alt="Last commit" src="https://img.shields.io/github/last-commit/mrzroot/hamcache?style=flat-square"></a>
</p>

<p align="center"><a href="https://mrzroot.github.io/hamcache/?lang=en">Website &amp; Console</a> · <a href="https://mrzroot.github.io/hamcache/?lang=fa">سایت فارسی</a> · <a href="README.fa.md">فارسی</a> · <a href="CHANGELOG.md">Changelog</a> · <a href="CONTRIBUTING.md">Contributing</a></p>

# HAMCACHE — Download Once. Build Anywhere.

HAMCACHE is a local-first package caching proxy, offline dependency bundler, and team artifact registry built for slow, unstable, or restricted network environments.

## Why HAMCACHE?
- **Cache Once, Reuse Everywhere**: Caches npm tarballs, PyPI wheels/sdists, and Docker Registry V2 blobs in a SHA-256 content-addressed store backed by SQLite metadata.
- **Portable Offline Bundles (`.hcb`)**: Resolve lockfiles (`package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`, `requirements.txt`, `poetry.lock`, `uv.lock`), pack verified artifacts into a `.hcb` archive, and restore on air-gapped machines.
- **Coalesced Downloads**: Concurrent requests for the same package share a single upstream fetch (`singleflight`).
- **Safe by Default**: Binds to `127.0.0.1:4873`, enforces Bearer/Basic token auth automatically when bound to a non-localhost interface, guards against SSRF & path traversal, and verifies SHA-256 on every read.

## Quickstart

```bash
go build -o bin/hamcache ./cmd/hamcache
./bin/hamcache start --quota-mb 4096
```

Configure package managers:
```bash
npm config set registry http://127.0.0.1:4873/npm/
pip install --index-url http://127.0.0.1:4873/pypi/simple/ fastapi
```

## CLI Commands
- `hamcache start` — Start proxy daemon, admin REST API, and web console
- `hamcache status` — Check running daemon health
- `hamcache stats` — View cache hit ratio, stored bytes, and bandwidth saved
- `hamcache prefetch <lockfile-or-dir>` — Pre-populate cache from project lockfiles
- `hamcache bundle create <project-dir> [-o bundle.hcb]` — Export portable offline bundle
- `hamcache bundle verify <bundle.hcb>` — Verify archive manifest and SHA-256 blobs
- `hamcache bundle restore <bundle.hcb>` — Import verified bundle into local store offline
- `hamcache cache inspect` / `hamcache cache clean` — Inspect or purge cached artifacts
- `hamcache token create <name>` — Create a LAN team access token (stored SHA-256 hashed)

## Open Core & License
Core daemon, CLI, storage engine, and web UI are licensed under **Apache-2.0**. See [LICENSE](./LICENSE), [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md), [docs/INSTALL.md](./docs/INSTALL.md), and [docs/USER_GUIDE.md](./docs/USER_GUIDE.md).
