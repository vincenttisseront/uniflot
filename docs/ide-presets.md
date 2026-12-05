# Presets IDE — proxy transparent Uniflot

Uniflot expose une façade OpenAI sur `/v1`. Pour Cursor, Continue et Open WebUI, il suffit de pointer la base URL et une clé cliente Uniflot.

## One-liner

```bash
OPENAI_BASE_URL=http://localhost:8080/v1
```

Remplacez l’hôte par l’URL publique de la passerelle (`PUBLIC_BASE` / admin). La clé = Bearer Uniflot (`UNIFLOT_API_KEY` ou clé Applications).

| Client | Réglage | Fichier preset |
|---|---|---|
| **Cursor** | Models → OpenAI Compatible → Base URL = `…/v1` | [`presets/cursor.json`](../presets/cursor.json) |
| **Continue** | `provider: openai`, `apiBase: …/v1` | [`presets/continue.json`](../presets/continue.json) |
| **Open WebUI** | `OPENAI_API_BASE_URL=…/v1` | [`presets/open-webui.env`](../presets/open-webui.env) |

Admin : `GET /api/admin/ide-presets` renvoie la même one-liner + liste des presets.

## Vérification rapide

```bash
curl -s -H "Authorization: Bearer $UNIFLOT_API_KEY" "$OPENAI_BASE_URL/models" | head
```
