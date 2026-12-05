from uniflot.headers import filter_uniflot_headers


def test_filter_uniflot_headers():
    got = filter_uniflot_headers(
        {
            "x-uniflot-service": "svc-a",
            "X-Uniflot-OpenAI-Compat": "tools,json",
            "Content-Type": "application/json",
            "x-request-id": "ignore",
        }
    )
    assert got["X-Uniflot-Service"] == "svc-a"
    assert any(k.lower() == "x-uniflot-openai-compat" for k in got)
    assert got[[k for k in got if k.lower() == "x-uniflot-openai-compat"][0]] == "tools,json"
    assert "Content-Type" not in got
    assert len(got) == 2


def test_empty():
    assert filter_uniflot_headers(None) == {}
    assert filter_uniflot_headers({}) == {}
