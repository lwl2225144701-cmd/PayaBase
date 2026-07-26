"""LLM 配置相关请求/响应 Schema。

约定:
- api_key 永不出现在任何响应中(只接受输入, 不回显)。
- 模型用 model_id 标识: "builtin:<spec_id>" | "custom:<uuid>"。
"""
from typing import Literal, Optional

from pydantic import BaseModel, Field

ProviderLiteral = Literal["openai", "openai_compatible", "ollama"]


class CustomModelCreate(BaseModel):
    label: str = Field(min_length=1, max_length=100)
    provider: ProviderLiteral
    base_url: str = Field(min_length=1, max_length=2000)
    api_key: Optional[str] = None  # 仅入参, 不回显
    model_name: str = Field(min_length=1, max_length=200)
    timeout_sec: Optional[float] = Field(default=None, gt=0, le=600)


class CustomModelUpdate(BaseModel):
    label: Optional[str] = Field(default=None, min_length=1, max_length=100)
    provider: Optional[ProviderLiteral] = None
    base_url: Optional[str] = Field(default=None, min_length=1, max_length=2000)
    api_key: Optional[str] = None  # 仅当显式传了新 key 才重加密
    model_name: Optional[str] = Field(default=None, min_length=1, max_length=200)
    timeout_sec: Optional[float] = Field(default=None, gt=0, le=600)


class ModelInfoResponse(BaseModel):
    id: str
    kind: str
    label: str
    provider: str
    base_url: str
    model_name: str
    is_builtin: bool
    is_custom: bool
    is_available: bool
    is_preferred: bool
    is_new: bool = False


class PreferenceGetResponse(BaseModel):
    preferred_model_id: Optional[str] = None


class PreferenceSetRequest(BaseModel):
    preferred_model_id: str = Field(min_length=1)  # builtin:xxx | custom:uuid


class ConnectionTestResponse(BaseModel):
    ok: bool
    message: str
