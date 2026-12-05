# Uniflot — Ansible / AWX deploy (Traefik external)

Deploy the Uniflot Docker Compose stack on Ubuntu hosts from AWX (or `ansible-playbook`).  
**Traefik is external** (already running elsewhere / on another stack). This playbook never installs or manages Traefik (`uniflot_traefik_manage: false` by default; setting it `true` fails the run). Uniflot containers only join Traefik’s existing Docker network and receive Docker provider labels (routers, TLS, middlewares).

## Layout

```
ansible/
  ansible.cfg
  README.md                          ← this file
  playbooks/deploy.yml               ← AWX Job Template playbook
  inventory/example/
    hosts.yml
    group_vars/uniflot.yml
    group_vars/uniflot.vault.yml.example
  roles/uniflot/
    defaults/main.yml                ← all tunable variables + defaults
    tasks/                           ← validate → docker → prepare → configure → deploy → health
    templates/
      compose.deploy.yaml.j2         ← production compose + Traefik labels
      env.j2                         ← env mirroring gateway/.env.example
```

Services (from root `compose.yaml`): `postgres`, `gateway`, `console`, and optionally demo helpers `ollama-fake-a` / `ollama-fake-b` / `fake-mcp` when `uniflot_demo_stack=true`.

## Prerequisites on the target host

1. Ubuntu 22.04/24.04 (Debian family).
2. Traefik already running and attached to a Docker network (default name `traefik`).
3. DNS A/AAAA records for `uniflot_console_host` and `uniflot_gateway_host` pointing at Traefik.
4. Traefik entrypoints (`web` / `websecure`) and a cert resolver name matching `uniflot_traefik_cert_resolver` (e.g. Let’s Encrypt).
5. SSH reachability for the AWX machine credential.

The role can install Docker Engine + Compose plugin (`uniflot_ensure_docker=true`). It **fails** if the Traefik network is missing when Traefik labels are enabled.

## AWX Job Template setup

| Field | Value |
|---|---|
| **Name** | `Uniflot deploy (Traefik)` |
| **Job type** | Run |
| **Inventory** | Any Ubuntu host(s) you will deploy to (group name optional) |
| **Project** | Git project → `https://github.com/vincenttisseront/uniflot.git` (branch/tag as needed) |
| **Playbook** | `ansible/playbooks/deploy.yml` |
| **Credentials** | Machine (SSH) + Vault and/or Custom Credential for secrets |
| **Privilege escalation** | Enable become (sudo) |
| **Limit** | **Pick the target host here** (or enable Prompt on launch). Playbook uses `hosts: all` by default so Limit works. |

> If you see `Could not match supplied host pattern, ignoring: uniflot` / `skipping: no hosts matched`, the Job Template Limit did not include a host in group `uniflot`. With current `main`, the playbook targets `all` — set **Limit** to your hostname (or leave empty to run on the whole inventory). Optional extra_var: `uniflot_hosts: uniflot` if you keep an inventory group named `uniflot`.
| **Verbosity** | 1 recommended for first runs |

> **Role path:** the role lives in `ansible/roles/uniflot`. AWX resolves it via
> `ansible/playbooks/roles` → symlink to `../roles`, the playbook’s
> `{{ playbook_dir }}/../roles/uniflot` reference, and the repo-root `ansible.cfg`
> (`roles_path = ansible/roles`). If you see `role 'uniflot' was not found`, pull
> latest `main` and re-sync the AWX project.

### Host selection in AWX

1. Job Template → **Inventory** = inventory containing your Ubuntu host  
2. **Limit** = hostname (or enable *Prompt on launch* and pick the host)  
3. Playbook uses `hosts: "{{ uniflot_hosts | default('all') }}"` so Limit applies  

Do **not** require an inventory group named `uniflot` unless you set Extra Variable `uniflot_hosts: uniflot`.

### Troubleshooting: `gateway is unhealthy`

Crash in a few seconds (not a long health timeout) usually means the gateway process exited — almost always **Postgres auth** (`database: …` in logs).

1. On the host **right now**:
   ```bash
   docker logs uniflot-gateway-1 --since 10m
   ```
   If timestamps are old (from a previous crash) and you only recreated containers, the **volume was not wiped**.
2. `28P01` / `password authentication failed` → wipe the volume **once** (required; recreate alone is not enough):
   ```bash
   cd /opt/uniflot && docker compose -p uniflot -f compose.deploy.yaml down -v
   docker volume rm -f uniflot_uniflot_pg
   docker volume ls | grep uniflot    # expect no uniflot_uniflot_pg
   docker logs uniflot-gateway-1 --since 2m   # after redeploy: fresh timestamps
   ```
   Or AWX Extra Vars for **one** run on **synced latest main**: `uniflot_reset_data: true`
   (job must show task “Wiped uniflot_uniflot_pg”; then set back to `false`).
3. Re-run with the **same** `uniflot_postgres_password`.

> **UNI-42 bug (fixed):** older playbooks flushed a compose `up` handler *before* `reset_data`,
> so a 28P01 failure aborted the play and the wipe never ran even when `uniflot_reset_data: true`.

### Still 28P01 after wipe / fresh timestamps?

Fresh container log timestamps only prove containers restarted — **not** that the Postgres volume was wiped or that `DATABASE_URL` matches `POSTGRES_PASSWORD`.

1. In the AWX job log, confirm the assert **“Wiped uniflot_uniflot_pg…”** ran (not skipped). If the wipe block was skipped, `uniflot_reset_data` was false for that job.
2. Ensure Extra Vars do **not** set `uniflot_database_url` (stale URL overrides the password → 28P01 even after wipe).
3. Job debug must show:
   - `postgres_password_len` / `database_url_len` / `database_url_override: false`
   - `.env` key lengths (`POSTGRES_PASSWORD len=…`, `DATABASE_URL len=…`)
   - encode check `ok raw_len=… enc_len=… host=uniflot-db`
4. Paste back (redact secret *values*, keep lengths):
   - AWX wipe task output (`down -v` + assert)
   - `docker volume ls` (expect only a fresh `uniflot_uniflot_pg` *after* up, none right after wipe)
   - `sed 's/=.*/=***/' /opt/uniflot/.env | head -40`
5. On the host:
   ```bash
   docker volume ls | grep uniflot
   docker exec uniflot-gateway-1 printenv DATABASE_URL | sed -E 's#(postgres://[^:]+:)[^@]+#\1***#'
   docker exec uniflot-postgres-1 printenv POSTGRES_PASSWORD | wc -c
   docker exec uniflot-gateway-1 printenv DATABASE_URL | wc -c
   ```
6. Sync AWX project to **latest main**, re-run **once** with `uniflot_reset_data: true` (and empty `uniflot_database_url`), then set it false.

### Minimal Extra Variables (Job Template)

**Secrets** (Credential / Vault — required):

```yaml
uniflot_postgres_password: "…"
uniflot_session_secret: "…"          # long random
# one-shot only if gateway fails with DB auth after prior attempts:
# uniflot_reset_data: true
```

**Public** (Extra Variables / Survey — required when Traefik labels are on, default):

```yaml
uniflot_console_host: console.exemple.com
uniflot_gateway_host: gateway.exemple.com
uniflot_traefik_network: traefik      # must already exist on the host
```

**If OIDC is left enabled** (defaults: `uniflot_oidc_enabled=true`, `uniflot_oidc_mock=false`):

```yaml
uniflot_oidc_issuer: https://idp.exemple.com/realms/xxx
uniflot_oidc_client_id: uniflot
uniflot_oidc_client_secret: "…"      # via Credential, not Survey
```

**Or disable OIDC for a first lab deploy:**

```yaml
uniflot_oidc_enabled: false
```

Leave `uniflot_traefik_manage: false` (default). Everything else has role defaults.

### Suggested Survey questions

Map survey answers to the same variable names (AWX Survey → Extra Variables).

| Survey prompt | Variable | Type | Required | Default |
|---|---|---|---|---|
| Console hostname | `uniflot_console_host` | text | yes | — |
| Gateway hostname | `uniflot_gateway_host` | text | yes | — |
| MCP hostname (optional) | `uniflot_mcp_host` | text | no | empty |
| Expose MCP router | `uniflot_mcp_expose` | bool | no | false |
| Manage Traefik (must stay false) | `uniflot_traefik_manage` | bool | no | `false` |
| Traefik Docker network | `uniflot_traefik_network` | text | yes | `traefik` |
| HTTP entrypoint | `uniflot_traefik_entrypoint_http` | text | no | `web` |
| HTTPS entrypoint | `uniflot_traefik_entrypoint_https` | text | no | `websecure` |
| Cert resolver | `uniflot_traefik_cert_resolver` | text | no | `letsencrypt` |
| Enable TLS | `uniflot_traefik_tls` | bool | no | true |
| Environment label | `uniflot_environment_label` | text | no | `Production` |
| Demo mode | `uniflot_demo_mode` | bool | no | false |
| Demo stack (fake Ollama/MCP) | `uniflot_demo_stack` | bool | no | false |
| OIDC enabled | `uniflot_oidc_enabled` | bool | no | true |
| OIDC issuer | `uniflot_oidc_issuer` | text | if OIDC | — |
| OIDC client id | `uniflot_oidc_client_id` | text | if OIDC | — |
| Git ref to deploy | `uniflot_repo_version` | text | no | `main` |

**Do not put secrets in the Survey** (passwords, `SESSION_SECRET`, OIDC client secret, API keys). Use AWX Credentials (below).

### Credentials mapping (secrets)

| Secret | Role variable | AWX approach |
|---|---|---|
| PostgreSQL password | `uniflot_postgres_password` | Vault / Custom Credential → extra_vars |
| Session HMAC | `uniflot_session_secret` | same |
| OIDC client secret | `uniflot_oidc_client_secret` | same |
| Local / emergency passwords | `uniflot_admin_password`, `uniflot_*_password`, `uniflot_emergency_admin_password` | same |
| Client API keys | `uniflot_client_api_key`, `uniflot_redaction_api_key`, `uniflot_quota_api_key` | same |
| Host-agent token | `uniflot_host_agent_token` | same |

Example Custom Credential Injector (extra_vars):

```yaml
uniflot_postgres_password: "{{ uniflot_cred.postgres_password }}"
uniflot_session_secret: "{{ uniflot_cred.session_secret }}"
uniflot_oidc_client_secret: "{{ uniflot_cred.oidc_client_secret }}"
```

Encrypt a file with Ansible Vault for CLI use:

```bash
cp ansible/inventory/example/group_vars/uniflot.vault.yml.example \
   ansible/inventory/example/group_vars/uniflot.vault.yml
ansible-vault encrypt ansible/inventory/example/group_vars/uniflot.vault.yml
```

## CLI usage

```bash
cd ansible
ansible-playbook playbooks/deploy.yml \
  -i inventory/example/hosts.yml \
  -e @inventory/example/group_vars/uniflot.vault.yml \
  -e uniflot_console_host=console.example.com \
  -e uniflot_gateway_host=gateway.example.com \
  --ask-vault-pass
```

## What the playbook does (idempotent)

1. Validates required secrets and Traefik hostnames.
2. Ensures Docker + Compose (optional).
3. Clones/updates the Uniflot git repo on the host (`uniflot_sync_repo`).
4. Asserts the external Traefik Docker network exists.
5. Renders `compose.deploy.yaml` + `.env` under `uniflot_deploy_root` (`/opt/uniflot`).
6. `docker compose build` (or `pull`) then `up -d --remove-orphans`.
7. After health checks: prune unused Docker images, stopped containers, old build cache, unused networks, and stale config backups under `/opt/uniflot` (`uniflot_docker_prune=true` by default — **never** prunes volumes / Postgres).
7. Health-checks gateway `/healthz` and console `/` inside containers.

Re-runs only recreate containers when templates change or `uniflot_force_recreate=true`.

## Traefik integration notes

- Labels use the **Docker provider** (`uniflot_traefik_provider=docker`). File provider is not rendered by this role.
- Routers: `{prefix}-console`, `{prefix}-gateway`, optional `{prefix}-mcp` (MCP proxied by gateway on `/mcp`).
- Shared Docker network name: `uniflot_traefik_network` (must already exist).
- Optional middlewares: compress + security headers generated under `{prefix}-compress` / `{prefix}-headers`, plus extra names via `uniflot_traefik_middleware_*` (comma-separated Traefik middleware references such as `auth-forward@file`).
- Path prefixes: `uniflot_console_path_prefix`, `uniflot_gateway_path_prefix`, `uniflot_mcp_path_prefix` (default `/mcp` when MCP router enabled).

## Parameter catalog (AWX extra_vars)

Every variable is overridable. Types: `string`, `bool`, `int`, `list`.  
**Required** means the role asserts a non-empty value (or conditional requirement).

### Deploy / Docker

| Variable | Type | Default | Required | Description |
|---|---|---|---|---|
| `uniflot_deploy_root` | string | `/opt/uniflot` | no | Host directory for compose + `.env` |
| `uniflot_compose_project_name` | string | `uniflot` | no | Compose project name |
| `uniflot_compose_file` | string | `compose.deploy.yaml` | no | Rendered compose filename |
| `uniflot_env_file` | string | `.env` | no | Rendered env filename |
| `uniflot_sync_repo` | bool | `true` | no | Git clone/pull application source |
| `uniflot_repo_url` | string | `https://github.com/vincenttisseront/uniflot.git` | no | Git remote |
| `uniflot_repo_version` | string | `main` | no | Branch, tag, or commit |
| `uniflot_repo_dest` | string | `{{ uniflot_deploy_root }}/src` | no | Clone path (build context) |
| `uniflot_build_images` | bool | `true` | no | Build images from source |
| `uniflot_pull_images` | bool | `true` | no | `--pull` on build, or `compose pull` when not building |
| `uniflot_force_recreate` | bool | `false` | no | `up --force-recreate` |
| `uniflot_gateway_image` | string | `uniflot-gateway:local` | no | Gateway image name/tag |
| `uniflot_console_image` | string | `uniflot-console:local` | no | Console image name/tag |
| `uniflot_postgres_image` | string | `postgres:16-alpine` | no | Postgres image |
| `uniflot_fake_ollama_image` | string | `uniflot-fake-ollama:local` | no | Demo fake Ollama image |
| `uniflot_fake_mcp_image` | string | `uniflot-fake-mcp:local` | no | Demo fake MCP image |
| `uniflot_demo_stack` | bool | `false` | no | Include fake Ollama A/B + fake-mcp |
| `uniflot_publish_host_ports` | bool | `false` | no | Publish host ports (usually off behind Traefik) |
| `uniflot_compose_bin` | string | `docker` | no | Compose executable |
| `uniflot_compose_args` | string | `compose` | no | Subcommand (Compose V2 plugin) |
| `uniflot_ensure_docker` | bool | `true` | no | Install/start Docker if missing |
| `uniflot_docker_users` | list | `[ansible_user]` | no | Users added to `docker` group |
| `uniflot_docker_prune` | bool | `true` | no | After health: prune unused images/containers/cache/networks + stale configs |
| `uniflot_docker_prune_images` | bool | `true` | no | `docker image prune -af` (keeps images used by running containers) |
| `uniflot_docker_prune_containers` | bool | `true` | no | `docker container prune -f` |
| `uniflot_docker_prune_build_cache` | bool | `true` | no | `docker builder prune -af` |
| `uniflot_docker_prune_build_until` | string | `168h` | no | Keep build cache younger than this; `""` = prune all unused cache |
| `uniflot_docker_prune_networks` | bool | `true` | no | `docker network prune -f` (in-use Traefik/Uniflot networks kept) |
| `uniflot_docker_prune_configs` | bool | `true` | no | Remove stale `*.bak` / `.env.*` / old compose backups under deploy root |
| `uniflot_docker_prune_config_age` | string | `1d` | no | Only delete config backups older than this |

### Application / env (mirrors `compose.yaml` + `.env.example`)

| Variable | Type | Default | Required | Description |
|---|---|---|---|---|
| `uniflot_environment_label` | string | `Production` | no | Console environment banner |
| `uniflot_demo_mode` | bool | `false` | no | `DEMO_MODE` |
| `uniflot_gateway_listen` | string | `:8080` | no | Gateway listen address |
| `uniflot_console_port` | string | `3000` | no | Console container port |
| `uniflot_health_interval` | string | `10` | no | Gateway health poll interval (s) |
| `uniflot_sync_interval` | string | `30` | no | Sync interval |
| `uniflot_migrations_path` | string | `/app/migrations` | no | SQL migrations path in image |
| `uniflot_drain_timeout` | string | `2m` | no | Drain timeout |
| `uniflot_console_host` | string | `console.example.com` | if Traefik | Public console Host |
| `uniflot_gateway_host` | string | `gateway.example.com` | if Traefik | Public gateway Host |
| `uniflot_mcp_host` | string | `""` | no | Optional MCP Host (defaults to gateway host) |
| `uniflot_public_gateway_url` | string | `https://{{ gateway_host }}` | no | `PUBLIC_GATEWAY_URL` |
| `uniflot_cors_origin` | string | `https://{{ console_host }}` | no | `CORS_ORIGIN` |
| `uniflot_console_api_base` | string | `https://{{ gateway_host }}` | no | `NUXT_PUBLIC_API_BASE` (build + runtime) |
| `uniflot_postgres_user` | string | `uniflot` | no | Postgres user |
| `uniflot_postgres_db` | string | `uniflot` | no | Postgres database |
| `uniflot_postgres_password` | string | `""` | **yes** | Postgres password (secret) |
| `uniflot_postgres_sslmode` | string | `disable` | no | SSL mode in `DATABASE_URL` |
| `uniflot_database_url` | string | `""` | no | Full URL; if empty, built from postgres_* |
| `uniflot_session_secret` | string | `""` | **yes** | Console/session HMAC (secret) |
| `uniflot_local_auth_enabled` | bool | `false`* | no | Local login accounts (*auto `true` when OIDC off) |
| `uniflot_local_auth_auto` | bool | `true` | no | Auto-enable local auth when `uniflot_oidc_enabled=false` |
| `uniflot_admin_user` | string | `admin` | no | Demo/local admin user |
| `uniflot_admin_password` | string | `""` | conditional | Admin password (secret) |
| `uniflot_operator_user` | string | `operateur` | no | Operator user |
| `uniflot_operator_password` | string | `""` | conditional | Operator password (secret) |
| `uniflot_chat_user` | string | `chat` | no | Chat user |
| `uniflot_chat_password` | string | `""` | conditional | Chat password (secret) |
| `uniflot_emergency_admin_user` | string | `""` | no | Break-glass user |
| `uniflot_emergency_admin_password` | string | `""` | conditional | Break-glass password (secret) |
| `uniflot_client_api_key` | string | `""` | no | Bootstrap fleet API key (secret) |
| `uniflot_redaction_api_key` | string | `""` | no | Redaction API key (secret) |
| `uniflot_quota_api_key` | string | `""` | no | Quota demo API key (secret) |
| `uniflot_quota_rpm` | string | `2` | no | Quota RPM for demo key |
| `uniflot_demo_capacity` | string | `4` | no | Demo capacity |
| `uniflot_oidc_enabled` | bool | `true` | no | Enable OIDC SSO |
| `uniflot_oidc_mock` | bool | `false` | no | Built-in mock IdP (lab only) |
| `uniflot_oidc_issuer` | string | `""` | if OIDC | OIDC issuer URL |
| `uniflot_oidc_client_id` | string | `""` | if OIDC | OIDC client id |
| `uniflot_oidc_client_secret` | string | `""` | if OIDC | OIDC client secret |
| `uniflot_oidc_redirect_uri` | string | `https://{{ console }}/login/oidc/callback` | no | OIDC redirect |
| `uniflot_oidc_scopes` | string | `openid profile email` | no | OIDC scopes |
| `uniflot_host_agent_url` | string | `""` | no | Optional host-agent URL |
| `uniflot_host_agent_token` | string | `""` | no | Host-agent token (secret) |
| `uniflot_host_agent_tls_skip` | bool | `false` | no | Skip TLS verify (lab) |
| `uniflot_host_agent_ca_file` | string | `""` | no | PEM CA path for host-agent |
| `uniflot_allow_insecure_host_agent_tls` | bool | `false` | no | Allow insecure agent TLS |
| `uniflot_demo_ollama_a_token` | string | `""` | no | Demo fake Ollama A token |
| `uniflot_demo_ollama_b_token` | string | `""` | no | Demo fake Ollama B token |
| `uniflot_demo_mcp_token` | string | `""` | no | Demo fake MCP token |
| `uniflot_demo_mcp_name` | string | `demo-readonly` | no | Demo MCP backend name |

### Traefik (labels + network only)

| Variable | Type | Default | Required | Description |
|---|---|---|---|---|
| `uniflot_traefik_manage` | bool | `false` | no | **Must be false.** Refuse Traefik install/manage (external only) |
| `uniflot_traefik_enabled` | bool | `true` | no | Attach Traefik network + emit labels |
| `uniflot_traefik_network` | string | `traefik` | if Traefik | Existing Docker network name |
| `uniflot_traefik_network_external` | bool | `true` | no | Mark network `external: true` |
| `uniflot_traefik_entrypoint_http` | string | `web` | no | HTTP entrypoint |
| `uniflot_traefik_entrypoint_https` | string | `websecure` | no | HTTPS entrypoint |
| `uniflot_traefik_cert_resolver` | string | `letsencrypt` | no | Traefik certResolver name |
| `uniflot_traefik_tls` | bool | `true` | no | Enable TLS on routers |
| `uniflot_traefik_redirect_https` | bool | `true` | no | HTTP→HTTPS redirect middleware |
| `uniflot_traefik_priority` | int | `10` | no | Router priority |
| `uniflot_traefik_provider` | string | `docker` | no | Documented provider (labels only) |
| `uniflot_traefik_router_prefix` | string | `uniflot` | no | Router/middleware name prefix |
| `uniflot_console_path_prefix` | string | `""` | no | Optional PathPrefix for console |
| `uniflot_gateway_path_prefix` | string | `""` | no | Optional PathPrefix for gateway |
| `uniflot_mcp_path_prefix` | string | `/mcp` | no | PathPrefix for MCP router |
| `uniflot_mcp_expose` | bool | `false` | no | Add dedicated MCP Traefik router on gateway |
| `uniflot_traefik_middleware_console` | string | `""` | no | Extra middlewares (comma-separated) |
| `uniflot_traefik_middleware_gateway` | string | `""` | no | Extra middlewares for gateway |
| `uniflot_traefik_middleware_mcp` | string | `""` | no | Extra middlewares for MCP |
| `uniflot_traefik_compress` | bool | `true` | no | Emit compress middleware labels |
| `uniflot_traefik_headers_sts` | bool | `true` | no | HSTS in headers middleware |
| `uniflot_traefik_headers_framdeny` | bool | `true` | no | `frameDeny` header |
| `uniflot_traefik_headers_content_type_nosniff` | bool | `true` | no | `contentTypeNosniff` |

### Health checks

| Variable | Type | Default | Required | Description |
|---|---|---|---|---|
| `uniflot_health_retries` | int | `30` | no | Health retry count |
| `uniflot_health_delay` | int | `5` | no | Seconds between retries |
| `uniflot_health_gateway_path` | string | `/healthz` | no | Gateway health path |
| `uniflot_health_console_path` | string | `/` | no | Console health path |

## Security notes

- Never commit real passwords, API keys, or OIDC secrets. Root `.env.example` and demo compose values are **placeholders only**.
- Production SSO: `uniflot_demo_mode=false`, `uniflot_oidc_mock=false`, `uniflot_oidc_enabled=true` (local auth stays off unless break-glass).
- Local-only (no IdP): set `uniflot_oidc_enabled=false` — the role auto-enables `LOCAL_AUTH_ENABLED`; the console offers **Créer le compte administrateur** on first visit (no default credentials in Git).
- `.env` on the host is mode `0600`.
