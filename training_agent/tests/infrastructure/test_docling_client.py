"""DoclingClient 单元测试（mock httpx，不发真实网络请求）。"""

import json

import httpx
import pytest

from core.domain.document_parsing.port import DocumentParseError
from core.infrastructure.docling.client import DoclingClient
from core.infrastructure.docling.parser import DoclingDocumentParser

BASE = "http://docling-test:5001"


def _response(status_code: int, json_payload=None, text: str = "") -> httpx.Response:
    if json_payload is not None:
        return httpx.Response(
            status_code=status_code,
            content=json.dumps(json_payload).encode("utf-8"),
            headers={"Content-Type": "application/json"},
        )
    return httpx.Response(status_code=status_code, text=text)


def test_parse_success_via_v1(monkeypatch):
    calls: list[str] = []

    def fake_post(url, **kwargs):
        calls.append(url)
        return _response(200, {"success": True, "document": {"md_content": "# 标题\n\n正文"}})

    monkeypatch.setattr(httpx, "post", fake_post)
    client = DoclingClient(base_url=BASE, timeout=10)
    result = client.parse("a.pdf", b"%PDF-fake")

    assert result == "# 标题\n\n正文"
    assert calls == [f"{BASE}/v1/convert/file"]


def test_fallback_to_v1alpha_when_v1_404(monkeypatch):
    calls: list[str] = []

    def fake_post(url, **kwargs):
        calls.append(url)
        if url.endswith("/v1/convert/file"):
            return _response(404, text="not found")
        return _response(200, {"document": {"md_content": "ok"}})

    monkeypatch.setattr(httpx, "post", fake_post)
    client = DoclingClient(base_url=BASE, timeout=10)

    assert client.parse("a.pdf", b"x") == "ok"
    assert calls[-1].endswith("/v1alpha/convert/file")


def test_both_paths_404_raises(monkeypatch):
    monkeypatch.setattr(httpx, "post", lambda url, **kw: _response(404))
    client = DoclingClient(base_url=BASE, timeout=10)
    with pytest.raises(DocumentParseError):
        client.parse("a.pdf", b"x")


def test_parse_not_configured_raises(monkeypatch):
    monkeypatch.setattr("core.infrastructure.docling.client.settings.docling_service_url", "")
    client = DoclingClient(base_url="")
    assert client.enabled is False
    with pytest.raises(DocumentParseError):
        client.parse("a.pdf", b"x")


def test_connection_error_raises(monkeypatch):
    def fake_post(url, **kwargs):
        raise httpx.ConnectError("connection refused")

    monkeypatch.setattr(httpx, "post", fake_post)
    client = DoclingClient(base_url=BASE, timeout=10)
    with pytest.raises(DocumentParseError):
        client.parse("a.pdf", b"x")


def test_server_error_raises(monkeypatch):
    monkeypatch.setattr(httpx, "post", lambda url, **kw: _response(500, text="boom"))
    client = DoclingClient(base_url=BASE, timeout=10)
    with pytest.raises(DocumentParseError):
        client.parse("a.pdf", b"x")


def test_empty_md_content_raises(monkeypatch):
    monkeypatch.setattr(
        httpx, "post", lambda url, **kw: _response(200, {"document": {"md_content": ""}})
    )
    client = DoclingClient(base_url=BASE, timeout=10)
    with pytest.raises(DocumentParseError):
        client.parse("a.pdf", b"x")


def test_multi_file_results_shape(monkeypatch):
    payload = {"results": [{"filename": "a.pdf", "document": {"md_content": "multi"}}]}
    monkeypatch.setattr(httpx, "post", lambda url, **kw: _response(200, payload))
    client = DoclingClient(base_url=BASE, timeout=10)
    assert client.parse("a.pdf", b"x") == "multi"


def test_adapter_returns_parsed_document(monkeypatch):
    monkeypatch.setattr(httpx, "post", lambda url, **kw: _response(200, {"document": {"md_content": "md"}}))
    parser = DoclingDocumentParser(client=DoclingClient(base_url=BASE, timeout=10))
    assert parser.available is True

    parsed = parser.parse("a.docx", b"x")
    assert parsed.content == "md"
    assert parsed.content_format == "markdown"
    assert parsed.parser_name == "docling"
