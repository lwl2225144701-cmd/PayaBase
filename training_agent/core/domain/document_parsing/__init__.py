"""文档解析领域模块：端口定义与解析结果模型。"""

from core.domain.document_parsing.port import (
    DocumentParseError,
    DocumentParserPort,
    ParsedDocument,
)

__all__ = ["DocumentParserPort", "ParsedDocument", "DocumentParseError"]
