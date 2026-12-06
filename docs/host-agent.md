# uniflot-host-agent — installation Ubuntu 24.04

Agent local minimal pour le **pilotage de services déclarés** sur l’hôte. Canal **indépendant** de l’API Ollama (fonctionne si Ollama est arrêté).

## Principes

- Privilèges minimaux ; uniquement les services listés dans la config.
- **Interdit** : terminal distant, commande libre, montage du socket Docker dans l’app web.
- Auth : jeton fort (`Authorization: Bearer`) ; TLS + mTLS optionnels.
- Backends locaux possibles : `systemd`, `process`, `script` (déclarés dans la config, pas choisis par l’API).

## Build

```bash
cd host-agent
go build -o uniflot-host-agent ./cmd/uniflot-host-agent
sudo install -m 0755 uniflot-host-agent /usr/local/bin/uniflot-host-agent
sudo cp contrib/uniflot-host-agent.service /etc/systemd/system/uniflot-host-agent.service
```

Le one-liner console écrit la config **et** l’unité systemd, puis installe le binaire s’il manque (téléchargement release GitHub `host-agent-v*`, ou `UNIFLOT_HOST_AGENT_BIN`, ou `git clone` + `go build`).

Sans Go sur l’hôte :

```bash
ARCH=$(uname -m); case "$ARCH" in x86_64) A=amd64;; aarch64|arm64) A=arm64;; *) echo unsupported; exit 1;; esac
curl -fsSL -o /tmp/uniflot-host-agent "https://github.com/vincenttisseront/uniflot/releases/download/host-agent-v0.9.0/uniflot-host-agent-linux-${A}"
sudo install -m 0755 /tmp/uniflot-host-agent /usr/local/bin/uniflot-host-agent
```

Le port **9100** est celui de l’agent Uniflot, pas Ollama (souvent 11434). Ouvre-le sur le firewall **uniquement** depuis la passerelle Uniflot (pas besoin d’exposer Ollama publiquement pour le pilotage agent).

## Config

```bash
sudo mkdir -p /etc/uniflot
sudo cp config.example.yaml /etc/uniflot/host-agent.yaml
sudo chmod 0640 /etc/uniflot/host-agent.yaml
# Éditer token + services (ex. unit systemd ollama.service)
```

Jeton via fichier ou `UNIFLOT_AGENT_TOKEN` (recommandé, ≥ 16 caractères).  
Capacité déclarée via `declared_capacity` ou `UNIFLOT_AGENT_DECLARED_CAPACITY` (sert à exposer la capacité hôte dans la console ; ne remplace pas la capacité service).

Écoute par défaut : `127.0.0.1:9100` (exposer seulement le réseau de confiance / reverse proxy mTLS).

## Unit systemd (exemple)

```ini
# /etc/systemd/system/uniflot-host-agent.service
[Unit]
Description=Uniflot host agent
After=network.target

[Service]
Type=simple
Environment=UNIFLOT_AGENT_TOKEN=change-me-long-random
ExecStart=/usr/local/bin/uniflot-host-agent -config /etc/uniflot/host-agent.yaml
Restart=on-failure
User=root
# Restreindre davantage si les backends le permettent (ex. polkit / user systemd).

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now uniflot-host-agent
curl -s http://127.0.0.1:9100/healthz
```

## API restreinte

| Méthode | Chemin | Rôle |
|---|---|---|
| GET | `/healthz` | santé agent (sans auth) |
| GET | `/v1/agent` | heartbeat, version, capacité, fingerprint, profil GPU, services découverts |
| GET | `/v1/discover/services` | scan local allow-list (ollama/vllm/llama.cpp/tgi + ports/units) |
| GET | `/v1/models` | catalogue modèles Ollama locaux |
| POST | `/v1/models/pull` | pull modèle (`{"name":"…"}`) → `operation_id` |
| POST | `/v1/models/delete` | delete modèle (`{"name":"…"}`) → `operation_id` |
| GET | `/v1/gpu/telemetry` | télémétrie NVIDIA (`nvidia-smi`) |
| GET | `/v1/update/status` | versions agent / ollama (canal update manuel) |
| GET | `/v1/services` | liste allow-list + états |
| GET | `/v1/services/{name}` | statut |
| POST | `/v1/services/{name}/start\|stop\|restart` | action → `operation_id` |
| GET | `/v1/operations/{id}` | suivi (`accepted` → `running` → `succeeded`/`failed`) |

Tout service non déclaré → **404**. Pas d’endpoint de shell.

## Lot 23 — ops flotte (gateway admin)

| Méthode | Chemin | Rôle |
|---|---|---|
| POST | `/api/admin/host-resolve-identity` | URL → nom hôte suggéré |
| POST | `/api/admin/host-probe` | détection auto (identité + healthz + inventaire /v1/agent + CIDR) |
| POST | `/api/admin/host-discover` | CIDR / cibles → probe `/healthz` |
| POST | `/api/admin/hosts-bulk` | actions bulk par labels (`quarantine` / `drain`) |
| GET | `/api/admin/hosts/{host}` | fiche ops (labels, santé, drift, fingerprint) |
| PATCH | `/api/admin/hosts/{host}` | labels / desired_config |
| POST | `/api/admin/hosts/{host}/discover-services` | proxy scan agent |
| GET/POST | `/api/admin/hosts/{host}/models` · `…/pull` · `…/delete` | catalogue / pull / delete |
| GET | `/api/admin/hosts/{host}/gpu-telemetry` | télémétrie GPU |
| GET | `/api/admin/hosts/{host}/health` | score composite 0–100 |
| GET/POST | `/api/admin/hosts/{host}/drift` · `…/drift-remediate` | drift + remédiation |
| POST | `/api/admin/hosts/{host}/quarantine` | cordon (bloque l’admission router) |
| POST | `/api/admin/hosts/{host}/ssh-bootstrap` | commande SSH one-shot (pas d’exec gateway) |
| POST | `/api/admin/hosts/{host}/tls-enroll` | empreinte TLS + guide mTLS |
| GET | `/api/admin/hosts/{host}/warm-pins` | suggestions pin VRAM |

Console : `/flotte/onboarding`, `/flotte/discover`, `/flotte/{host}`. Migration `017_lot23_hosts`.

## Côté passerelle Uniflot

Admin → configurer l’hôte :

```http
PUT /api/admin/hosts/{host}/agent
{"agent_base_url":"https://ubuntu-a:9100","agent_token":"…","agent_tls_skip_verify":false}

## TLS amont Ollama (hors agent)

L’inférence utilise `services.base_url` (API native `/api/*`), indépendante de l’agent.
Pour un HTTPS auto-signé (ex. OllamaBuntu `:11443`) : toggle **Ignorer la vérification TLS amont**
sur la fiche service (`POST …/services/{name}/tls` avec `tls_skip_verify`), autorisé seulement si
`DEMO_MODE=true` ou `ALLOW_INSECURE_UPSTREAM_TLS=true` sur le gateway.
```

TLS : vérification des certificats **par défaut**. Fournir une CA via `HOST_AGENT_CA_FILE` (ou `DEMO_HOST_AGENT_CA_FILE`).  
`agent_tls_skip_verify` / `DEMO_HOST_AGENT_TLS_SKIP` ne s’appliquent que si `DEMO_MODE=true` **ou** `ALLOW_INSECURE_HOST_AGENT_TLS=true` (lab explicite) — sinon l’appel est refusé.

Ou variables démo : `DEMO_HOST_AGENT_URL`, `DEMO_HOST_AGENT_TOKEN` (applique à `ubuntu-a` au démarrage).

Lot 8 ajoute un wizard console (`/flotte/onboarding`) qui :

- génère un one-liner d’installation / configuration ;
- enregistre l’URL + le jeton côté console ;
- déclenche un test de connectivité via `/v1/agent` ;
- remonte heartbeat, version, CPU, GPU, VRAM et driver dans la vue Flotte.

## Limite connue

Le wizard et les tests CI couvrent le **chemin simulé / démo**.  
La **recette Ubuntu réelle UNI-8** reste séparément bloquée tant qu’un hôte autorisé n’est pas disponible ; ne pas considérer cette recette comme validée par ce document seul.

Migration `005_lot5` : colonnes `hosts.agent_*`, `services.agent_service_name`.

## Phases côté passerelle

`accepted` → `draining` → `command_accepted` → `completed` | `failed` | `timed_out`

- Timeout de drainage (`DRAIN_TIMEOUT`, défaut 2 m) → **pas d’arrêt forcé**.
- `completed` ≠ prêt au trafic : sonder la santé puis **Remettre en rotation**.
