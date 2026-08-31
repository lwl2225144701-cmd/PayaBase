"""Docling 文档解析适配器(infrastructure 层)。

实现 domain 层 DocumentParserPort 端口，通过 DoclingClient 调用
docling-serve 服务解析文档为 Markdown。

与 infrastructure/ollama/client.py(OllamaModelProvider) 平级。
"""
from __future__ import annotations

import logging

from core.domain.document_parsing.port import (
    DocumentParserPort,
    ParsedDocument,
)
from core.infrastructure.docling.client import DoclingClient, get_docling_client

logger = logging.getLogger(__name__)


class DoclingDocumentParser:
    """文档解析端口适配器 —— Docling (docling-serve) 实现。"""

    def __init__(self, client: DoclingClient | None = None) -> None:
        self._client = client or get_docling_client()

    @property
    def available(self) -> bool:
        """是否配置了 DOCLING_SERVICE_URL。未配置时调用方应直接走内置解析器。"""
        return self._client.enabled

    def parse(self, filename: str, content: bytes, image_export_mode: str = "placeholder") -> ParsedDocument:
        """解析文档为 Markdown。

        Args:
            filename: 文件名（含扩展名）
            content: 文件字节
            image_export_mode: placeholder=纯文本索引, embedded=内嵌 base64 图片(预览用)

        Raises:
            DocumentParseError: 服务不可达、非 2xx 或结果为空。
        """
        md_content = self._client.parse(filename, content, image_export_mode=image_export_mode)
        return ParsedDocument(
            content=md_content,
            content_format="markdown",
            parser_name="docling",
        )

    def parse_dual(self, filename: str, content: bytes) -> tuple[str, str | None]:
        """一次转换双导出: (placeholder_md, embedded_md | None)。

        索引链路专用 — placeholder 喂分块, embedded 落存供预览直读。
        服务端旧版不支持 both 时 embedded 为 None。
        """
        return self._client.parse_dual(filename, content)


def _satisfies_port(parser: DoclingDocumentParser) -> DocumentParserPort:
    """静态类型检查锚点：确保适配器满足端口契约。"""
    return parser
