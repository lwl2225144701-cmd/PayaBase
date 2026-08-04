"""文档解析应用层组合根：按配置装配 DocumentParserPort 实现。

调用方（索引任务/聊天附件解析/预览接口）只依赖 domain 层端口，
经由本工厂获取具体实现，未来切换解析引擎（如 MinerU）只需改这里。
"""
from __future__ import annotations

import logging

from core.domain.document_parsing.port import DocumentParserPort

logger = logging.getLogger(__name__)


def get_document_parser() -> DocumentParserPort | None:
    """返回当前可用的文档解析器；未配置 Docling 时返回 None（调用方走内置解析器）。"""
    from core.infrastructure.docling.parser import DoclingDocumentParser

    parser: DocumentParserPort = DoclingDocumentParser()
    if parser.available:
        return parser
    return None
