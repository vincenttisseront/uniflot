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
```

## Config

```bash
sudo mkdir -p /etc/uniflot
sudo cp config.example.yaml /etc/uniflot/host-agent.yaml
sudo chmod 0640 /etc/uniflot/host-agent.yaml
# Éditer token + services (ex. unit systemd ollama.service)
```

Jeton via fichier ou `UNIFLOT_AGENT_TOKEN` (recommandé, ≥ 16 caractères).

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
| GET | `/v1/services` | liste allow-list + états |
| GET | `/v1/services/{name}` | statut |
| POST | `/v1/services/{name}/start\|stop\|restart` | action → `operation_id` |
| GET | `/v1/operations/{id}` | suivi (`accepted` → `running` → `succeeded`/`failed`) |

Tout service non déclaré → **404**. Pas d’endpoint de shell.

## Côté passerelle Uniflot

Admin → configurer l’hôte :

```http
PUT /api/admin/hosts/{host}/agent
{"agent_base_url":"https://ubuntu-a:9100","agent_token":"…","agent_tls_skip_verify":false}
```

TLS : vérification des certificats **par défaut**. Fournir une CA via `HOST_AGENT_CA_FILE` (ou `DEMO_HOST_AGENT_CA_FILE`).  
`agent_tls_skip_verify` / `DEMO_HOST_AGENT_TLS_SKIP` ne s’appliquent que si `DEMO_MODE=true` **ou** `ALLOW_INSECURE_HOST_AGENT_TLS=true` (lab explicite) — sinon l’appel est refusé.

Ou variables démo : `DEMO_HOST_AGENT_URL`, `DEMO_HOST_AGENT_TOKEN` (applique à `ubuntu-a` au démarrage).

Migration `005_lot5` : colonnes `hosts.agent_*`, `services.agent_service_name`.

## Phases côté passerelle

`accepted` → `draining` → `command_accepted` → `completed` | `failed` | `timed_out`

- Timeout de drainage (`DRAIN_TIMEOUT`, défaut 2 m) → **pas d’arrêt forcé**.
- `completed` ≠ prêt au trafic : sonder la santé puis **Remettre en rotation**.
