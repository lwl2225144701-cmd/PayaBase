from typing import Literal

from pydantic import BaseModel, Field


class ChatRequest(BaseModel):
    message: str = Field(min_length=1)
    knowledge_base_id: str | None = None
    web_search: bool | None = None
    # 多模型可配置: 显式指定本次对话使用的模型(覆盖用户首选/系统默认)。
    # 形如 "builtin:deepseek-v4-flash" / "custom:<uuid>";为空回落首选 -> 系统默认。
    model_id: str | None = None
    # 思考模式: fast(快速简明) / deep(深度推理);为空由模型默认行为决定。
    thinking_mode: Literal["fast", "deep"] | None = None


class ChatResponse(BaseModel):
    message_id: str
    content: str
    citations: list[dict] = []
    token_count: int = 0
    latency_ms: int = 0


# Conversation/message DTOs 已移至 core/chat/（消除 core->api 反向依赖）
# 此处 re-export 保持向后兼容
from core.chat.conversation_dto import (  # noqa: E402,F401,I001
    ConversationCreate,
    ConversationListResponse,
    ConversationResponse,
    MessageResponse,
)
# ChatStreamChunk 已移至 core/chat/stream_types.py（消除 core->api 反向依赖）
from core.chat.stream_types import ChatStreamChunk  # noqa: E402,F401,I001
