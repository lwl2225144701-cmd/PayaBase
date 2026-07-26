"""自定义模型字段 -> LLMProfile 纯映射(无 IO、不触碰 ORM / 加解密)。

调用方(application 层)负责:
- 从仓储取 UserCustomModel 行
- 用 Fernet 解密 api_key(基础设施层)
然后再把原始字段传入本函数,得到可直接用于 get_llm_client 的 LLMProfile。
"""
from __future__ import annotations

from core.llm.profiles import LLMProfile, PROVIDER_OPENAI, PROVIDER_OPENAI_COMPATIBLE, PROVIDER_OLLAMA


def _normalize_provider(raw: str) -> str:
    """规范化自定义模型的 provider 字符串。

    与 factory._normalize_provider 保持一致:openai_compatible 在 client 内
    统一走 OpenAI 兼容路径,此处规整为 openai;未知值回落 openai(由 client 兜底校验)。
    """
    p = (raw or "").strip().lower()
    if p == PROVIDER_OPENAI_COMPATIBLE:
        return PROVIDER_OPENAI
    if p in (PROVIDER_OPENAI, PROVIDER_OLLAMA):
        return p
    return PROVIDER_OPENAI


def resolve_custom_profile(
    *,
    provider: str,
    base_url: str,
    model_name: str,
    api_key: str | None,
    timeout_sec: float | None = None,
) -> LLMProfile:
    """从自定义模型的原始字段装配 LLMProfile(纯函数)。

    Args:
        provider: 存储的 provider 字符串(openai/openai_compatible/ollama)。
        base_url: 服务基址。
        model_name: 模型名(对应 LLMProfile.model)。
        api_key: 已解密的明文 key;Ollama 等免密钥场景为 None/""。
        timeout_sec: 超时(秒),None 回落 60。
    """
    return LLMProfile(
        purpose="chat",
        provider=_normalize_provider(provider),
        api_key=api_key or "",
        base_url=base_url,
        model=model_name,
        timeout=float(timeout_sec or 60.0),
    )
