import json
from http.server import BaseHTTPRequestHandler, HTTPServer
from threading import Thread

import pytest

from uniflot import Uniflot


class _Handler(BaseHTTPRequestHandler):
    def do_POST(self):  # noqa: N802
        length = int(self.headers.get("Content-Length", "0"))
        _ = self.rfile.read(length)
        body = {
            "id": "chatcmpl-test",
            "object": "chat.completion",
            "created": 1,
            "model": "code",
            "choices": [
                {
                    "index": 0,
                    "message": {"role": "assistant", "content": "bonjour"},
                    "finish_reason": "stop",
                }
            ],
        }
        raw = json.dumps(body).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("X-Uniflot-Service", "svc-a")
        self.send_header("X-Uniflot-OpenAI-Compat", "basic")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *_args):
        return


@pytest.fixture()
def gateway_url():
    server = HTTPServer(("127.0.0.1", 0), _Handler)
    thread = Thread(target=server.serve_forever, daemon=True)
    thread.start()
    host, port = server.server_address
    yield f"http://{host}:{port}"
    server.shutdown()


def test_uniflot_chat_and_headers(gateway_url):
    client = Uniflot(base_url=gateway_url, api_key="demo-key", max_retries=2)
    try:
        resp = client.chat.completions.create(
            model="code",
            messages=[{"role": "user", "content": "hi"}],
        )
        assert resp.choices[0].message.content == "bonjour"
        assert client.last_headers["X-Uniflot-Service"] == "svc-a"
        assert client.uniflot_header("service") == "svc-a"
        assert client.uniflot_header("openai-compat") == "basic"
    finally:
        client.close()


def test_base_url_appends_v1(gateway_url):
    client = Uniflot(base_url=gateway_url.rstrip("/"), api_key="k")
    try:
        assert str(client.base_url).rstrip("/").endswith("/v1")
    finally:
        client.close()


def test_requires_credentials():
    with pytest.raises(ValueError):
        Uniflot(base_url="http://localhost:8080")
