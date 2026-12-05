# Sandbox contract tests

Lot 20 — suite publique (`contracts/`) pour valider qu’un client parle correctement à Uniflot.

Voir [`contracts/README.md`](../contracts/README.md).

```bash
# Démo locale
docker compose --profile demo up --build -d
bash scripts/demo-lot20.sh

# Profile Compose dédié (monte la stack + runner)
docker compose --profile contracts up --build --abort-on-container-exit
```

La suite couvre health, discovery, modèles OpenAI, chat, embeddings, mint JWT TTL, 401, et `/api/tags`.
