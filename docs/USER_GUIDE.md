# User Guide

## Local Development
Start HAMCACHE on `127.0.0.1:4873`:
```bash
./bin/hamcache start --quota-mb 4096
```

Configure npm:
```bash
npm config set registry http://127.0.0.1:4873/npm/
```

Configure pip:
```bash
pip install --index-url http://127.0.0.1:4873/pypi/simple/ fastapi
```

## Team LAN Sharing
1. Generate a team token: `hamcache token create team-dev`
2. Start bound to LAN: `hamcache start --addr 0.0.0.0:4873` (authentication is automatically enforced)
3. Clients authenticate with `Authorization: Bearer hc_...` or basic auth password.

## Offline Transfer (`.hcb`)
```bash
hamcache prefetch ./examples/sample-project
hamcache bundle create ./examples/sample-project -o project.hcb
hamcache bundle verify project.hcb
hamcache bundle restore project.hcb
```
