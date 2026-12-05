"""Drop-in OpenAI client pointed at a Uniflot gateway."""

from __future__ import annotations

import os
from typing import Any, Mapping

import httpx
from openai import OpenAI

from .headers import filter_uniflot_headers

UniflotHeaders = dict[str, str]

DEFAULT_MAX_RETRIES = 3


def _normalize_base_url(base_url: str) -> str:
    url = base_url.rstrip("/")
    if url.endswith("/v1"):
        return url
    return url + "/v1"


class Uniflot(OpenAI):
    """OpenAI-compatible client preconfigured for Uniflot.

    Usage::

        from uniflot import Uniflot

        client = Uniflot(base_url="http://localhost:8080", api_key="demo-client-key")
        resp = client.chat.completions.create(
            model="code",
            messages=[{"role": "user", "content": "bonjour"}],
        )
        print(client.last_headers)  # X-Uniflot-* from the last HTTP response
    """

    def __init__(
        self,
        *,
        base_url: str | None = None,
        api_key: str | None = None,
        max_retries: int = DEFAULT_MAX_RETRIES,
        timeout: float | httpx.Timeout | None = 60.0,
        default_headers: Mapping[str, str] | None = None,
        http_client: httpx.Client | None = None,
        **kwargs: Any,
    ) -> None:
        resolved_base = base_url or os.environ.get("UNIFLOT_BASE_URL") or os.environ.get("OPENAI_BASE_URL")
        if not resolved_base:
            raise ValueError("base_url or UNIFLOT_BASE_URL / OPENAI_BASE_URL is required")
        resolved_key = api_key or os.environ.get("UNIFLOT_API_KEY") or os.environ.get("OPENAI_API_KEY")
        if not resolved_key:
            raise ValueError("api_key or UNIFLOT_API_KEY / OPENAI_API_KEY is required")

        self._last_headers: UniflotHeaders = {}

        own_client = http_client is None
        if http_client is None:
            def _capture(response: httpx.Response) -> None:
                self._last_headers = filter_uniflot_headers(response.headers)

            http_client = httpx.Client(
                timeout=timeout if timeout is not None else 60.0,
                event_hooks={"response": [_capture]},
            )
            self._owns_http_client = True
        else:
            self._owns_http_client = False
            # Still install a capture hook when possible.
            hooks = list(http_client.event_hooks.get("response", []))
            hooks.append(lambda response: setattr(self, "_last_headers", filter_uniflot_headers(response.headers)))
            http_client.event_hooks["response"] = hooks

        merged_headers = {"User-Agent": "uniflot-python/0.16.0"}
        if default_headers:
            merged_headers.update(dict(default_headers))

        super().__init__(
            base_url=_normalize_base_url(resolved_base),
            api_key=resolved_key,
            max_retries=max_retries,
            timeout=timeout,
            default_headers=merged_headers,
            http_client=http_client,
            **kwargs,
        )
        self._owned_http = own_client

    @classmethod
    def from_env(cls, **kwargs: Any) -> "Uniflot":
        """Build a client from ``UNIFLOT_*`` / ``OPENAI_*`` environment variables."""
        return cls(**kwargs)

    @property
    def last_headers(self) -> UniflotHeaders:
        """``X-Uniflot-*`` headers from the most recent HTTP response."""
        return dict(self._last_headers)

    def uniflot_header(self, name: str, default: str | None = None) -> str | None:
        """Lookup one Uniflot header (case-insensitive, with or without ``X-Uniflot-`` prefix)."""
        want = name.lower()
        if not want.startswith("x-uniflot-"):
            want = "x-uniflot-" + want.lstrip("-")
        for key, value in self._last_headers.items():
            if key.lower() == want:
                return value
        return default

    def close(self) -> None:
        if getattr(self, "_owns_http_client", False):
            try:
                self._client.close()
            except Exception:
                pass
        try:
            super().close()
        except Exception:
            pass

    def __enter__(self) -> "Uniflot":
        return self

    def __exit__(self, *args: Any) -> None:
        self.close()
