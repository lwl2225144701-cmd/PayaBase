"""LLM 领域层: 模型标识解析 + 内置模型注册表(纯逻辑,无 IO)。

业务层不应直接感知 provider / api_key / base_url,统一经由:
- model_id.parse_model_id: 解析 "builtin:<spec_id>" | "custom:<uuid>"
- builtin_registry: 内置模型规格与 profile 装配
- profile_resolver: 自定义模型字段 -> LLMProfile 纯映射
"""
