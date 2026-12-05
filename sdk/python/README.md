# Uniflot Python SDK

Drop-in autour du [OpenAI Python SDK](https://github.com/openai/openai-python) pointé sur une passerelle Uniflot.

## Install

```bash
pip install -e sdk/python
# ou depuis la racine du monorepo :
pip install -e ./sdk/python
```

## Usage

```python
from uniflot import Uniflot

client = Uniflot(
    base_url="http://localhost:8080",  # /v1 ajouté automatiquement
    api_key="demo-client-key",
    max_retries=3,
)

resp = client.chat.completions.create(
    model="code",
    messages=[{"role": "user", "content": "bonjour"}],
    # tools / response_format relayés vers Ollama (lot 16)
)
print(resp.choices[0].message.content)
print(client.last_headers)  # X-Uniflot-Service, X-Uniflot-OpenAI-Compat, …
```

Variables d’environnement : `UNIFLOT_BASE_URL` / `UNIFLOT_API_KEY` (ou `OPENAI_BASE_URL` / `OPENAI_API_KEY`).

## Tests

```bash
cd sdk/python && pip install -e '.[dev]' && pytest -q
```
