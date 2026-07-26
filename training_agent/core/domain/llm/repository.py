"""LLM 领域端口接口(domain 层抽象，不含 IO)。

Application 层通过端口与外部模型提供者交互，
Infrastructure 层提供具体实现(如 OllamaModelProvider)。
"""
from __future__ import annotations

from typing import Protocol


class ModelProviderPort(Protocol):
    """模型列表端口 —— 外部模型提供者的抽象契约。

    Infrastructure 层实现此接口(如 OllamaModelProvider)，
    Application 层通过此端口获取可用模型列表，不直接依赖 IO。
    """

    def list_available_models(self) -> list[dict]:
        """返回可用模型列表。

        每项至少包含:
        - name: str  模型标识(如 "qwen2.5:7b")

        可包含额外字段(size, modified_at 等)供展示使用。
        不可用时返回空列表，不抛异常。
        """
        ...
