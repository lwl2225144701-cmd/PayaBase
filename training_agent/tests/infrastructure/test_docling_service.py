"""Docling 自建设 serve 的接口测试（mock docling，不依赖真实包/权重）。

验证：
- /v1/health 返回 200
- /v1/convert/file 返回与官方 docling-serve 兼容的格式
  （单文件: {"success": true, "document": {"md_content": ...}}）
- 该格式能被 core/infrastructure/docling/client.py 的 _extract_md_content 正确解析
"""
import sys
import types
from pathlib import Path
from unittest import mock

import pytest
from fastapi.testclient import TestClient

# main.py 位于 infra/docling-service/，加入路径以便 import
_SERVICE_DIR = Path(__file__).resolve().parents[2] / "infra" / "docling-service"
sys.path.insert(0, str(_SERVICE_DIR))

import main  # noqa: E402


@pytest.fixture
def client():
    return TestClient(main.app)


def _fake_markdown() -> str:
    return "# 标题\n\n这是一段来自 Docling 的结构化 Markdown。"


def _fake_result():
    return types.SimpleNamespace(
        status="success",
        document=types.SimpleNamespace(export_to_markdown=_fake_markdown),
    )


def _fake_converter():
    return types.SimpleNamespace(convert=lambda source: _fake_result())


def test_health(client):
    r = client.get("/v1/health")
    assert r.status_code == 200
    assert r.json()["status"] == "ok"


def test_convert_single_file_format(client):
    """单文件应返回 {success, document:{md_content}}，且能被 client 解析。"""
    with mock.patch.object(main, "get_converter", return_value=_fake_converter()):
        files = {
            "files": (
                "demo.docx",
                b"PK\x03\x04 fake docx bytes",
                "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
            )
        }
        r = client.post("/v1/convert/file", files=files)
    assert r.status_code == 200
    body = r.json()
    assert body["success"] is True
    assert body["document"]["md_content"] == _fake_markdown()

    # 与 client.py 的解析逻辑对齐校验
    from core.infrastructure.docling.client import DoclingClient

    assert DoclingClient._extract_md_content(body) == _fake_markdown()


def test_convert_failure_returns_500(client):
    """转换异常应返回 500，调用方据此降级到内置解析器。"""

    def _boom(source):
        raise RuntimeError("model exploded")

    with mock.patch.object(main, "get_converter", return_value=types.SimpleNamespace(convert=_boom)):
        files = {"files": ("bad.pdf", b"%PDF-1.4 fake", "application/pdf")}
        r = client.post("/v1/convert/file", files=files)
    assert r.status_code == 500
