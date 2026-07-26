"""模型标识值对象(ModelId)与解析。

model_id 协议:
- None / ""          -> None(调用方回落为系统默认 settings.llm_chat_*)
- "builtin:<spec>"   -> 内置模型
- "custom:<uuid>"     -> 用户自定义模型(对应 user_custom_models.id)
- "ollama:<name>"    -> Ollama 本地模型(如 "ollama:qwen2.5:7b")

解析失败统一抛 ModelIdError(ValueError 子类),便于上层转 400。
"""
from __future__ import annotations

import uuid
from dataclasses import dataclass

BUILTIN_PREFIX = "builtin:"
CUSTOM_PREFIX = "custom:"
OLLAMA_PREFIX = "ollama:"


class ModelIdError(ValueError):
    """model_id 格式非法。"""


@dataclass(frozen=True)
class ModelId:
    kind: str  # "builtin" | "custom" | "ollama"
    spec_id: str | None = None  # builtin/ollama: 规格 id 或模型名
    uuid: uuid.UUID | None = None  # custom: 行主键

    @property
    def raw(self) -> str:
        if self.kind == "builtin":
            return f"{BUILTIN_PREFIX}{self.spec_id}"
        if self.kind == "ollama":
            return f"{OLLAMA_PREFIX}{self.spec_id}"
        return f"{CUSTOM_PREFIX}{self.uuid}"

    def is_builtin(self) -> bool:
        return self.kind == "builtin"

    def is_ollama(self) -> bool:
        return self.kind == "ollama"


def parse_model_id(raw: str | None) -> ModelId | None:
    """解析 model_id 字符串 -> ModelId | None。

    Args:
        raw: 请求体传入的 model_id。None / "" 视为未指定。

    Returns:
        None 表示回落系统默认;否则返回强类型 ModelId。

    Raises:
        ModelIdError: 格式非法(非 builtin:/custom: 前缀,或 custom 部分非 UUID)。
    """
    if raw is None:
        return None
    raw = raw.strip()
    if raw == "":
        return None

    if raw.startswith(BUILTIN_PREFIX):
        spec_id = raw[len(BUILTIN_PREFIX):]
        if not spec_id:
            raise ModelIdError(f"Invalid builtin model id (empty spec): {raw!r}")
        return ModelId(kind="builtin", spec_id=spec_id)

    if raw.startswith(OLLAMA_PREFIX):
        spec_id = raw[len(OLLAMA_PREFIX):]
        if not spec_id:
            raise ModelIdError(f"Invalid ollama model id (empty name): {raw!r}")
        return ModelId(kind="ollama", spec_id=spec_id)

    if raw.startswith(CUSTOM_PREFIX):
        uuid_str = raw[len(CUSTOM_PREFIX):]
        try:
            parsed = uuid.UUID(uuid_str)
        except (ValueError, AttributeError) as exc:
            raise ModelIdError(
                f"Invalid custom model id (not a UUID): {raw!r}"
            ) from exc
        return ModelId(kind="custom", uuid=parsed)

    raise ModelIdError(
        f"Invalid model_id: {raw!r}. Expected 'builtin:<spec_id>', 'ollama:<name>', or 'custom:<uuid>'."
    )
