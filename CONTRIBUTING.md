# Contributing to HAMCACHE

1. Fork the repository and create a feature branch from `main`.
2. Ensure Go tests pass: `go test -v ./...`
3. Ensure web UI builds cleanly: `cd web && npm install && npm run build`
4. Keep security invariants intact (localhost default binding, SSRF guard, SHA-256 verification, no plaintext credentials).
5. Open a Pull Request describing the problem, solution, and test coverage.
