"""文档解析领域端口接口(domain 层抽象，不含 IO)。

Application 层通过端口解析文档，
Infrastructure 层提供具体实现(如 DoclingDocumentParser)。
"""
from __future__ import annotations

from dataclasses import dataclass
from typing import Protocol


class DocumentParseError(Exception):
    """解析失败（服务未配置/不可达/非 2xx/结果为空），调用方应降级到内置解析器。"""


@dataclass(frozen=True)
class ParsedDocument:
    """解析端口返回的结构化结果。"""

    content: str          # 解析后的正文
    content_format: str   # 内容格式: "markdown" / "plain_text"
    parser_name: str      # 解析器标识, 如 "docling" (写入 chunk metadata 便于溯源)


class DocumentParserPort(Protocol):
    """文档解析端口 —— 外部解析引擎的抽象契约。

    Infrastructure 层实现此接口(如 DoclingDocumentParser 适配 docling-serve)，
    Application 层通过此端口解析文档，不直接依赖 IO 或具体解析库。
    未来切换解析引擎(如 MinerU)只需新增适配器，调用方零改动。
    """

    @property
    def available(self) -> bool:
        """解析器是否可用（已配置）。不可用时返回 False，不抛异常。"""
        ...

    def parse(self, filename: str, content: bytes, image_export_mode: str = "placeholder") -> ParsedDocument:
        """解析文档为结构化文本。

        Args:
            filename: 原始文件名（含扩展名，解析引擎据此识别格式）
            content: 文件字节
            image_export_mode: 图片导出模式 —
                placeholder: 纯文本注释占位（索引用，chunk 无图片噪声）
                embedded: 内嵌 base64 图片（预览用，前端直接渲染）

        Returns:
            ParsedDocument

        Raises:
            DocumentParseError: 解析失败时抛出，由调用方决定降级策略。
        """
        ...
