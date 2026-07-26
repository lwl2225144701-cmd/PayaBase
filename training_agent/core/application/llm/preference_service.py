"""LLM 偏好编排服务(application 层)。

职责:
- 解析当前请求应使用的 LLMProfile(优先级: 请求 model_id -> 用户首选 -> 系统默认)。
- 列出当前用户可见模型(内置只读 + 自定义私有)。
- 自定义模型 CRUD + 首选持久化。
- 模型联通性测试。

不负责: HTTP / 鉴权 / SSE(由 api 层处理)。仓储不 commit, 事务由调用方(路由)提交。

依赖:
- 领域层: model_id / builtin_registry / profile_resolver(纯逻辑)
- 基础设施层: custom_models_repo / preferences_repo / fernet(加解密)
- core.llm.factory.get_llm_profile: 系统默认回落路径
"""
from __future__ import annotations

import logging
from dataclasses import dataclass
from uuid import UUID

from sqlalchemy.ext.asyncio import AsyncSession

from core.domain.llm.builtin_registry import (
    BUILTIN_MODELS,
    get_builtin_spec,
    resolve_builtin_profile,
)
from core.domain.llm.model_id import ModelIdError, parse_model_id
from core.domain.llm.profile_resolver import resolve_custom_profile
from core.domain.llm.repository import ModelProviderPort
from core.infrastructure.db.custom_models_repo import UserCustomModelRepositoryImpl
from core.infrastructure.db.preferences_repo import UserLlmPreferenceRepositoryImpl
from core.infrastructure.security.fernet import (
    EncryptionKeyMissing,
    decrypt_api_key,
    encrypt_api_key,
)
from core.llm.client import LLMClient
from core.llm.profiles import LLMProfile, PROVIDER_OLLAMA
from models.tables import UserCustomModel

logger = logging.getLogger(__name__)


class ModelNotFoundError(Exception):
    """指定的 model_id 既非内置也非该用户的自定义模型。"""


class ModelUnavailableError(Exception):
    """模型不可用(未配置 api_key / 解密失败 / 已禁用)。"""


@dataclass
class ModelInfo:
    """面向前端的模型摘要(不含 api_key 明文/密文)。"""

    id: str
    kind: str  # builtin | custom
    label: str
    provider: str
    base_url: str
    model_name: str
    is_builtin: bool
    is_custom: bool
    is_available: bool  # 是否可真正调用(密钥已配/免密钥)
    is_preferred: bool
    is_new: bool = False


class LlmPreferenceService:
    def __init__(
        self,
        session: AsyncSession,
        model_provider: ModelProviderPort | None = None,
    ) -> None:
        self.session = session
        self.custom_repo = UserCustomModelRepositoryImpl(session)
        self.pref_repo = UserLlmPreferenceRepositoryImpl(session)
        self.model_provider = model_provider

    # ===================== 解析 chat profile =====================

    async def resolve_chat_profile(
        self, user_id: UUID | str, model_id: str | None
    ) -> LLMProfile:
        """解析当前请求应使用的 LLMProfile。

        优先级: 请求 model_id -> 用户首选 -> 系统默认(.env 今天的路径)。
        返回 LLMProfile 供 get_llm_client(profile_override=...) 使用。

        Raises:
            ModelIdError: model_id 格式非法 -> 上层转 400。
            ModelNotFoundError: 模型不存在/无权限 -> 上层转 404。
            ModelUnavailableError: 显式选择的模型未配置(空 key) -> 上层转 422/503。
        """
        effective = model_id
        if not effective:
            effective = await self.pref_repo.get_preferred_id(UUID(str(user_id)))
        if not effective:
            # 系统默认(.env) —— 沿用今天行为,不额外校验(保持向后兼容)
            from core.llm.factory import get_llm_profile

            return get_llm_profile("chat")

        mid = parse_model_id(effective)  # 抛 ModelIdError
        if mid is None:
            from core.llm.factory import get_llm_profile

            return get_llm_profile("chat")

        if mid.is_builtin():
            spec = get_builtin_spec(mid.spec_id)
            if spec is None:
                # 内置模型注册表已清空，旧偏好记录降级为系统默认
                from core.llm.factory import get_llm_profile

                logger.info("[LLM] 旧内置模型 %r 已不存在，降级为系统默认", mid.spec_id)
                return get_llm_profile("chat")
            profile = resolve_builtin_profile(spec)
            if not profile.api_key and profile.provider != PROVIDER_OLLAMA:
                raise ModelUnavailableError(
                    f"内置模型 {spec.display_name} 未配置 api_key(请在 .env 设置 {spec.api_key_env.upper()})"
                )
            return profile

        if mid.is_ollama():
            # Ollama 本地模型: 直接构建 profile，无需 api_key
            from core.config import settings

            return LLMProfile(
                purpose="chat",
                provider=PROVIDER_OLLAMA,
                api_key="",
                base_url=settings.ollama_base_url,
                model=mid.spec_id,
                timeout=float(settings.llm_chat_timeout or settings.llm_default_timeout),
            )

        # custom
        row = await self.custom_repo.get_by_id(mid.uuid, UUID(str(user_id)))
        if row is None or not row.is_active:
            raise ModelNotFoundError(f"自定义模型不存在或无权限: {mid.uuid}")
        try:
            plain_key = decrypt_api_key(row.api_key_encrypted)
        except EncryptionKeyMissing as exc:
            raise ModelUnavailableError(str(exc)) from exc
        except Exception as exc:  # noqa: BLE001
            raise ModelUnavailableError(f"自定义模型 api_key 解密失败: {exc}") from exc

        profile = resolve_custom_profile(
            provider=row.provider,
            base_url=row.base_url,
            model_name=row.model_name,
            api_key=plain_key,
            timeout_sec=row.timeout_sec,
        )
        if not profile.api_key and profile.provider != PROVIDER_OLLAMA:
            raise ModelUnavailableError(
                f"自定义模型 {row.label} 未配置 api_key 或解密后为空"
            )
        return profile

    # ===================== 列出可见模型 =====================

    async def list_models(self, user_id: UUID | str) -> list[ModelInfo]:
        uid = UUID(str(user_id))
        preferred = await self.pref_repo.get_preferred_id(uid)
        custom_rows = await self.custom_repo.list_by_user(uid)

        infos: list[ModelInfo] = []

        # 1. Ollama 本地模型(通过端口获取，不直接依赖 IO)
        if self.model_provider is not None:
            ollama_models = self.model_provider.list_available_models()
            for m in ollama_models:
                name = m.get("name", "")
                if not name:
                    continue
                model_id = f"ollama:{name}"
                infos.append(
                    ModelInfo(
                        id=model_id,
                        kind="builtin",
                        label=name,
                        provider="ollama",
                        base_url="",
                        model_name=name,
                        is_builtin=True,
                        is_custom=False,
                        is_available=True,
                        is_preferred=(preferred == model_id),
                    )
                )

        # 2. 硬编码内置模型(当前已清空，保留逻辑兼容)
        for spec in BUILTIN_MODELS:
            profile = resolve_builtin_profile(spec)
            available = bool(profile.api_key) or profile.provider == PROVIDER_OLLAMA
            infos.append(
                ModelInfo(
                    id=f"builtin:{spec.spec_id}",
                    kind="builtin",
                    label=spec.display_name,
                    provider=spec.provider,
                    base_url=spec.base_url,
                    model_name=spec.model,
                    is_builtin=True,
                    is_custom=False,
                    is_available=available,
                    is_preferred=(preferred == f"builtin:{spec.spec_id}"),
                    is_new=spec.is_new,
                )
            )

        for row in custom_rows:
            # 解密尝试判断可用性;密钥缺失/不匹配时仍展示,但标记不可用
            try:
                plain = decrypt_api_key(row.api_key_encrypted)
                available = (bool(plain) or row.provider == PROVIDER_OLLAMA) and row.is_active
            except Exception:  # noqa: BLE001
                available = False
            infos.append(
                ModelInfo(
                    id=f"custom:{row.id}",
                    kind="custom",
                    label=row.label,
                    provider=row.provider,
                    base_url=row.base_url,
                    model_name=row.model_name,
                    is_builtin=False,
                    is_custom=True,
                    is_available=available,
                    is_preferred=(preferred == f"custom:{row.id}"),
                )
            )
        return infos

    # ===================== 自定义模型 CRUD =====================

    async def create_custom_model(
        self,
        user_id: UUID | str,
        *,
        label: str,
        provider: str,
        base_url: str,
        api_key: str | None,
        model_name: str,
        timeout_sec: float | None = None,
    ) -> UserCustomModel:
        uid = UUID(str(user_id))
        try:
            encrypted = encrypt_api_key(api_key)  # Ollama(api_key=None) -> None, 不触发密钥要求
        except EncryptionKeyMissing as exc:
            raise ModelUnavailableError(str(exc)) from exc
        row = UserCustomModel(
            user_id=uid,
            label=label,
            provider=provider,
            base_url=base_url,
            api_key_encrypted=encrypted,
            model_name=model_name,
            timeout_sec=timeout_sec if timeout_sec is not None else 60.0,
            is_active=True,
        )
        return await self.custom_repo.create(row)

    async def update_custom_model(
        self,
        user_id: UUID | str,
        model_id: UUID | str,
        *,
        label: str | None = None,
        provider: str | None = None,
        base_url: str | None = None,
        api_key: str | None = None,
        model_name: str | None = None,
        timeout_sec: float | None = None,
    ) -> UserCustomModel:
        uid = UUID(str(user_id))
        mid = UUID(str(model_id))
        row = await self.custom_repo.get_by_id(mid, uid)
        if row is None:
            raise ModelNotFoundError(f"自定义模型不存在或无权限: {mid}")

        fields: dict = {}
        if label is not None:
            fields["label"] = label
        if provider is not None:
            fields["provider"] = provider
        if base_url is not None:
            fields["base_url"] = base_url
        if model_name is not None:
            fields["model_name"] = model_name
        if timeout_sec is not None:
            fields["timeout_sec"] = timeout_sec
        if api_key is not None:  # 仅当显式传了新 key 才重加密
            try:
                fields["api_key_encrypted"] = encrypt_api_key(api_key)
            except EncryptionKeyMissing as exc:
                raise ModelUnavailableError(str(exc)) from exc

        if fields:
            ok = await self.custom_repo.update(mid, uid, **fields)
            if not ok:
                raise ModelNotFoundError(f"自定义模型更新失败: {mid}")
            # 重新取回最新行(简单起见直接 flush 后返回原 row 引用)
            await self.session.refresh(row)
        return row

    async def delete_custom_model(self, user_id: UUID | str, model_id: UUID | str) -> bool:
        uid = UUID(str(user_id))
        mid = UUID(str(model_id))
        row = await self.custom_repo.get_by_id(mid, uid)
        if row is None:
            raise ModelNotFoundError(f"自定义模型不存在或无权限: {mid}")
        # 若该模型是当前首选,顺带清掉偏好(避免悬空引用)
        preferred = await self.pref_repo.get_preferred_id(uid)
        if preferred == f"custom:{mid}":
            await self.pref_repo.set_preferred(uid, "")
        return await self.custom_repo.delete(mid, uid)

    # ===================== 首选 =====================

    async def get_preference(self, user_id: UUID | str) -> str | None:
        return await self.pref_repo.get_preferred_id(UUID(str(user_id)))

    async def set_preference(self, user_id: UUID | str, preferred_model_id: str) -> str:
        """设首选模型,并做基本合法性校验(内置须存在;custom 须属于该用户)。

        Returns: 实际写入的 preferred_model_id。
        Raises:
            ModelIdError / ModelNotFoundError: 非法或不存在的模型。
        """
        mid = parse_model_id(preferred_model_id)
        if mid is None:
            # 允许清空首选(空字符串) -> 回落系统默认
            await self.pref_repo.set_preferred(UUID(str(user_id)), "")
            return ""
        if mid.is_builtin():
            if get_builtin_spec(mid.spec_id) is None:
                raise ModelNotFoundError(f"未知内置模型: {mid.spec_id!r}")
        elif mid.is_ollama():
            # Ollama 本地模型: 不做额外校验(模型可用性由 Ollama 服务自身保证)
            pass
        else:
            row = await self.custom_repo.get_by_id(mid.uuid, UUID(str(user_id)))
            if row is None:
                raise ModelNotFoundError(f"自定义模型不存在或无权限: {mid.uuid}")
        await self.pref_repo.set_preferred(UUID(str(user_id)), preferred_model_id)
        return preferred_model_id

    # ===================== 联通性测试 =====================

    async def test_profile(self, profile: LLMProfile) -> tuple[bool, str]:
        """用给定 profile 构造 LLMClient 做一次最小调用, 验证端点可达 + key 有效。

        Returns: (ok, message)。不抛异常(测试本就允许失败)。
        """
        try:
            client = LLMClient(
                api_key=profile.api_key,
                base_url=profile.base_url,
                model=profile.model,
                provider=profile.provider,
                timeout=min(float(profile.timeout), 20.0) or 15.0,
            )
            # 非流式最小调用, 验证链路
            _ = client.chat(
                messages=[{"role": "user", "content": "ping"}],
                stream=False,
                temperature=0.0,
            )
            return True, "ok"
        except Exception as exc:  # noqa: BLE001
            msg = str(exc)
            logger.warning("[LLM] 联通性测试失败: provider=%s base=%s err=%s",
                           profile.provider, profile.base_url, msg)
            return False, msg[:300]
