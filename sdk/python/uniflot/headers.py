"""Helpers for X-Uniflot-* response headers."""

from __future__ import annotations

from typing import Mapping


def filter_uniflot_headers(headers: Mapping[str, str] | None) -> dict[str, str]:
    """Return only ``X-Uniflot-*`` headers with stable ``X-Uniflot-…`` casing."""
    if not headers:
        return {}
    out: dict[str, str] = {}
    for key, value in headers.items():
        lower = key.lower()
        if not lower.startswith("x-uniflot-"):
            continue
        rest = key.split("-", 2)
        suffix = rest[2] if len(rest) > 2 else lower[len("x-uniflot-") :]
        canon = "X-Uniflot-" + "-".join(seg.capitalize() for seg in suffix.split("-") if seg)
        out[canon] = value
    return out
