# Release Checklist

1. Run `go test -v ./...` on Linux and Windows.
2. Build web assets: `cd web && npm install && npm run build`.
3. Cross-compile release binaries for `linux/amd64`, `linux/arm64`, `windows/amd64`, `darwin/arm64`.
4. Tag release `vX.Y.Z` and publish checksums alongside binaries.
