"""内置模型注册表(代码硬编码,非数据库)。

落地时按实际使用的云厂商/模型调整 BUILTIN_MODELS 与对应 .env key。
registry 是唯一的改点:
- 改 base_url / model / api_key_env 即可,不需要动其它层。
- 前端展示名 display_name 用于列表与 chip。

api_key 来自 .env(settings.<api_key_env>),不落库。
缺失 api_key 时 resolve_builtin_profile 返回 api_key="" 的 profile,
上层据此判定"未配置"(灰显不可选)。
"""
from __future__ import annotations

from dataclasses import dataclass

from core.config import settings
from core.llm.profiles import (
    LLMProfile,
    PROVIDER_OPENAI,
    PROVIDER_OPENAI_COMPATIBLE,
)


@dataclass(frozen=True)
class BuiltInModelSpec:
    spec_id: str
    display_name: str
    provider: str
    base_url: str
    model: str
    api_key_env: str  # settings 上的字段名(对应 .env 的 LLM_*_API_KEY)
    is_new: bool = False


# 单一可改点: 内置模型清单。新增/调整内置模型只改这里。
BUILTIN_MODELS: list[BuiltInModelSpec] = [
    BuiltInModelSpec(
        spec_id="deepseek-v4-flash",
        display_name="DeepSeek-V4-Flash",
        provider=PROVIDER_OPENAI_COMPATIBLE,
        base_url="https://api.deepseek.com/v1",
        model="deepseek-v4-flash",
        api_key_env="llm_deepseek_api_key",
        is_new=False,
    ),
    BuiltInModelSpec(
        spec_id="glm-5.2",
        display_name="GLM-5.2",
        provider=PROVIDER_OPENAI_COMPATIBLE,
        base_url="https://open.bigmodel.cn/api/paas/v4",
        model="glm-5.2",
        api_key_env="llm_glm_api_key",
    ),
    BuiltInModelSpec(
        spec_id="hy3",
        display_name="Hy3",
        provider=PROVIDER_OPENAI_COMPATIBLE,
        base_url="https://api.hy3.example/v1",
        model="hy3",
        api_key_env="llm_hy3_api_key",
        is_new=True,
    ),
]

_BY_SPEC_ID: dict[str, BuiltInModelSpec] = {m.spec_id: m for m in BUILTIN_MODELS}


def get_builtin_spec(spec_id: str) -> BuiltInModelSpec | None:
    """按 spec_id 取内置模型规格;不存在返回 None。"""
    return _BY_SPEC_ID.get(spec_id)


def resolve_builtin_profile(spec: BuiltInModelSpec) -> LLMProfile:
    """从 .env(settings)读取 api_key,装配 LLMProfile(纯函数,无 IO)。

    api_key 为空字符串表示未配置(上层应判定该内置模型不可用)。
    """
    api_key = getattr(settings, spec.api_key_env, "") or ""
    # 与 factory / client 一致: openai_compatible 归一为 openai, 保证缓存 key 与默认链路一致。
    provider = PROVIDER_OPENAI if spec.provider == PROVIDER_OPENAI_COMPATIBLE else spec.provider
    return LLMProfile(
        purpose="chat",
        provider=provider,
        api_key=api_key,
        base_url=spec.base_url,
        model=spec.model,
        timeout=float(settings.llm_chat_timeout or settings.llm_default_timeout),
    )
