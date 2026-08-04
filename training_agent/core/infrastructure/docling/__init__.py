"""Docling 文档解析基础设施（docling-serve HTTP 客户端 + 端口适配器）。"""

from core.infrastructure.docling.client import DoclingClient, get_docling_client
from core.infrastructure.docling.parser import DoclingDocumentParser

__all__ = ["DoclingClient", "DoclingDocumentParser", "get_docling_client"]
