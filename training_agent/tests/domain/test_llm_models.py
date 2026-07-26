"""多模型可配置: 领域层纯逻辑单测。

覆盖:
- model_id.parse_model_id(builtin / custom / ollama / None / 非法)
- builtin_registry(当前已清空，验证空列表行为)
- profile_resolver.resolve_custom_profile(provider 归一 / Ollama 免密钥)
- strategy.select_task_profile(thinking_mode 追加约束)

本文件可在 sandbox(仅需 pydantic_settings + cryptography + sqlalchemy)直接运行验证。
"""
from __future__ import annotations

import uuid

from core.domain.llm.builtin_registry import (
    BUILTIN_MODELS,
    get_builtin_spec,
    resolve_builtin_profile,
)
from core.domain.llm.model_id import ModelIdError, parse_model_id
from core.domain.llm.profile_resolver import resolve_custom_profile
from core.domain.agent.strategy import select_task_profile
from core.config import settings


def test_parse_model_id_builtin():
    m = parse_model_id("builtin:some-model")
    assert m.kind == "builtin" and m.spec_id == "some-model"
    assert m.raw == "builtin:some-model"


def test_parse_model_id_ollama():
    m = parse_model_id("ollama:qwen2.5:7b")
    assert m.kind == "ollama" and m.spec_id == "qwen2.5:7b"
    assert m.raw == "ollama:qwen2.5:7b"
    assert m.is_ollama() is True
    assert m.is_builtin() is False


def test_parse_model_id_custom_uuid():
    uid = uuid.uuid4()
    m = parse_model_id(f"custom:{uid}")
    assert m.kind == "custom" and m.uuid == uid
    assert m.raw == f"custom:{uid}"


def test_parse_model_id_none_and_empty():
    assert parse_model_id(None) is None
    assert parse_model_id("") is None
    assert parse_model_id("   ") is None


def test_parse_model_id_invalid_raises():
    for bad in ["deepseek", "custom:not-a-uuid", "foo:bar", "builtin:", "ollama:"]:
        try:
            parse_model_id(bad)
            assert False, f"should raise for {bad!r}"
        except ModelIdError:
            pass


def test_builtin_registry_is_empty():
    """BUILTIN_MODELS 已清空，模型列表统一由 Ollama + 自定义模型提供。"""
    assert BUILTIN_MODELS == []
    assert get_builtin_spec("deepseek-v4-flash") is None
    assert get_builtin_spec("glm-5.2") is None
    assert get_builtin_spec("any-model") is None


def test_resolve_custom_profile_normalizes_and_ollama_no_key():
    cp = resolve_custom_profile(
        provider="ollama",
        base_url="http://localhost:11434",
        model_name="qwen2.5",
        api_key=None,
        timeout_sec=30,
    )
    assert cp.provider == "ollama"
    assert cp.api_key == ""
    assert cp.timeout == 30.0

    cp2 = resolve_custom_profile(
        provider="openai_compatible",
        base_url="https://x/v1",
        model_name="gpt-4o",
        api_key="sk-x",
        timeout_sec=None,
    )
    assert cp2.provider == "openai"  # 归一
    assert cp2.timeout == 60.0  # 默认


def test_select_task_profile_thinking_mode_appends_constraint():
    base = select_task_profile(route="rag_qa", query="什么是考勤制度")
    assert not any("思考模式" in c for c in base.constraints)

    deep = select_task_profile(route="rag_qa", query="什么是考勤制度", thinking_mode="deep")
    assert any("深度思考模式" in c for c in deep.constraints)
    assert not any("快速思考模式" in c for c in deep.constraints)

    fast = select_task_profile(route="rag_qa", query="什么是考勤制度", thinking_mode="fast")
    assert any("快速思考模式" in c for c in fast.constraints)
    assert not any("深度思考模式" in c for c in fast.constraints)


if __name__ == "__main__":
    test_parse_model_id_builtin()
    test_parse_model_id_ollama()
    test_parse_model_id_custom_uuid()
    test_parse_model_id_none_and_empty()
    test_parse_model_id_invalid_raises()
    test_builtin_registry_is_empty()
    test_resolve_custom_profile_normalizes_and_ollama_no_key()
    test_select_task_profile_thinking_mode_appends_constraint()
    print("=== test_llm_models all passed ===")
