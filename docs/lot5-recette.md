# Recette lot 5 — pilotage Ubuntu réel

## Objectif

Sur un **hôte de recette autorisé** : drainer → arrêter le service via l’agent local → redémarrer alors que l’API Ollama est indisponible → vérifier la santé → remettre en rotation.

## Prérequis

- Ubuntu 24.04 avec un service déclaré (ex. `ollama.service`)
- `uniflot-host-agent` installé ([host-agent.md](./host-agent.md))
- Passerelle Uniflot joignant l’agent (réseau / jeton)
- Compte opérateur ou administrateur console

## Étapes

1. Vérifier l’agent : `curl -s http://127.0.0.1:9100/healthz` → `ok`
2. Dans la console, configurer l’URL/jeton agent de l’hôte (ou `DEMO_HOST_AGENT_*` en lab).
3. Fiche service : `remote_control` actif ; message ≠ « Pilotage distant non configuré ».
4. Lancer une génération longue via la passerelle ; observer N requêtes actives.
5. **Retirer du trafic** (drain) — ou enchaîner directement **Drainer puis redémarrer** (confirmation obligatoire).
6. Attendu : flux en cours terminés ; si timeout drainage → **aucune** commande stop forcée.
7. Pendant l’arrêt : `curl` direct sur l’API Ollama de l’hôte échoue ; l’agent répond toujours sur `/v1/...`.
8. **Démarrer** / fin de restart : phase `completed` côté opération ; santé passerelle après sync.
9. **Remettre en rotation** seulement si santé = sain.
10. Nouvelle requête modèle → l’hôte peut à nouveau être choisi.

## Sans essai sur hôte réel

**Lot 5 non validé sur hôte réel.**

Les tests simulateur + faux agent HTTP en CI (sans GPU) restent verts ; ils ne remplacent pas la recette ci-dessus.

## Démo locale (compose, sans GPU)

```bash
docker compose --profile demo up --build
# Par défaut aucun agent n’est branché → « Pilotage distant non configuré »
# Pour brancher un agent de lab : voir DEMO_HOST_AGENT_URL dans .env.example
bash scripts/demo-lot5.sh
```
