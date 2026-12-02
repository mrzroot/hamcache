# Installation Guide

## Build from Source
Requirements: Go 1.24+, Node.js 20+ (optional, for building the dashboard).

```bash
git clone https://github.com/mrzroot/hamcache.git
cd hamcache
go build -o bin/hamcache ./cmd/hamcache
cd web && npm install && npm run build
```

## Docker
```bash
docker compose up -d
```
