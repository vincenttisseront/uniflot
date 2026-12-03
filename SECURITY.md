# Security Policy

## Supported versions

Security fixes target the default branch (`main`) of this repository.

## Reporting a vulnerability

Please open a private security advisory on GitHub (or contact the maintainers) rather than filing a public issue for sensitive findings.

Do **not** commit real credentials, API keys, or production TLS private keys. Demo compose / `.env.example` / scripts use clearly labeled **placeholder** values only.

## Hardening notes

- Host-agent TLS: certificate verification is the default. Prefer `HOST_AGENT_CA_FILE`. `agent_tls_skip_verify` requires `DEMO_MODE` or `ALLOW_INSECURE_HOST_AGENT_TLS=true`.
- Production: set `DEMO_MODE=false`, inject secrets via the environment or a secret manager, and disable demo local accounts / OIDC mock.
