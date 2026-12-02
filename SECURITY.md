# Security Policy

## Core Security Invariants
- HAMCACHE binds to `127.0.0.1:4873` by default. Non-localhost bindings automatically enforce Bearer/Basic token authentication.
- Access tokens are stored strictly as SHA-256 digests (`tokens.token_hash`), never in plaintext.
- Upstream URLs are validated by `security.ValidateUpstreamURL` against private/loopback/link-local/metadata IP ranges.
- All archive and URL paths are sanitized against traversal (`..`, backslashes, null bytes).
- Artifact integrity is verified via SHA-256 on write and on every read.

## Reporting Vulnerabilities
Please report security issues privately via GitHub Security Advisories on `mrzroot/hamcache`.
