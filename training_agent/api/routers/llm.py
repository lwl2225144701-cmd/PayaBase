"""LLM 配置路由: 模型列表 + 自定义模型 CRUD + 首选 + 联通性测试。

鉴权: 全部依赖 CurrentUser(每用户仅能操作自己的自定义模型)。
事务: 写操作后显式 db.commit()(仓储层不 commit)。
异常映射:
- ModelIdError(格式非法) -> 400
- ModelNotFoundError(不存在/无权限) -> 404
- ModelUnavailableError(未配置/解密失败) -> 422
"""
from __future__ import annotations

import logging
import uuid

from fastapi import APIRouter, HTTPException, status

from api.deps import CurrentUser, DBSession
from api.schemas.common import Response
from api.schemas.llm import (
    ConnectionTestResponse,
    CustomModelCreate,
    CustomModelUpdate,
    ModelInfoResponse,
    PreferenceGetResponse,
    PreferenceSetRequest,
)
from core.config import settings
from core.application.llm.preference_service import (
    LlmPreferenceService,
    ModelNotFoundError,
    ModelUnavailableError,
)
from core.domain.llm.model_id import ModelIdError
from core.infrastructure.ollama.client import OllamaModelProvider

logger = logging.getLogger(__name__)

router = APIRouter()


def _svc(db):
    return LlmPreferenceService(
        db,
        model_provider=OllamaModelProvider(settings.ollama_base_url),
    )


def _to_response(m):
    return ModelInfoResponse(
        id=m.id,
        kind=m.kind,
        label=m.label,
        provider=m.provider,
        base_url=m.base_url,
        model_name=m.model_name,
        is_builtin=m.is_builtin,
        is_custom=m.is_custom,
        is_available=m.is_available,
        is_preferred=m.is_preferred,
        is_new=m.is_new,
    )


def _map_exc(exc: Exception) -> HTTPException:
    if isinstance(exc, ModelIdError):
        return HTTPException(status_code=status.HTTP_400_BAD_REQUEST, detail=str(exc))
    if isinstance(exc, ModelNotFoundError):
        return HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail=str(exc))
    if isinstance(exc, ModelUnavailableError):
        return HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_ENTITY, detail=str(exc))
    return HTTPException(status_code=status.HTTP_500_INTERNAL_SERVER_ERROR, detail=str(exc))


@router.get("/models")
async def list_models(db: DBSession, current_user: CurrentUser):
    """列出当前用户可见的全部模型: 内置(只读) + 自定义(私有) + 首选标记。"""
    svc = _svc(db)
    models = await svc.list_models(current_user.id)
    return Response(data=[_to_response(m) for m in models])


@router.post("/custom-models")
async def create_custom_model(
    payload: CustomModelCreate, db: DBSession, current_user: CurrentUser
):
    svc = _svc(db)
    try:
        await svc.create_custom_model(
            current_user.id,
            label=payload.label,
            provider=payload.provider,
            base_url=payload.base_url,
            api_key=payload.api_key,
            model_name=payload.model_name,
            timeout_sec=payload.timeout_sec,
        )
        await db.commit()
        models = await svc.list_models(current_user.id)
    except Exception as exc:  # noqa: BLE001
        await db.rollback()
        raise _map_exc(exc) from exc
    created = next((m for m in models if m.label == payload.label and m.kind == "custom"), None)
    return Response(data=_to_response(created) if created else None)


@router.put("/custom-models/{model_id}")
async def update_custom_model(
    model_id: str,
    payload: CustomModelUpdate,
    db: DBSession,
    current_user: CurrentUser,
):
    svc = _svc(db)
    try:
        await svc.update_custom_model(
            current_user.id,
            model_id,
            label=payload.label,
            provider=payload.provider,
            base_url=payload.base_url,
            api_key=payload.api_key,
            model_name=payload.model_name,
            timeout_sec=payload.timeout_sec,
        )
        await db.commit()
        models = await svc.list_models(current_user.id)
    except Exception as exc:  # noqa: BLE001
        await db.rollback()
        raise _map_exc(exc) from exc
    updated = next((m for m in models if m.id == f"custom:{model_id}"), None)
    return Response(data=_to_response(updated) if updated else None)


@router.delete("/custom-models/{model_id}")
async def delete_custom_model(
    model_id: str, db: DBSession, current_user: CurrentUser
):
    svc = _svc(db)
    try:
        await svc.delete_custom_model(current_user.id, model_id)
        await db.commit()
    except Exception as exc:  # noqa: BLE001
        await db.rollback()
        raise _map_exc(exc) from exc
    return Response(data={"deleted": model_id})


@router.get("/preferences")
async def get_preference(db: DBSession, current_user: CurrentUser):
    svc = _svc(db)
    preferred = await svc.get_preference(current_user.id)
    return Response(data=PreferenceGetResponse(preferred_model_id=preferred))


@router.put("/preferences")
async def set_preference(
    payload: PreferenceSetRequest, db: DBSession, current_user: CurrentUser
):
    svc = _svc(db)
    try:
        preferred = await svc.set_preference(current_user.id, payload.preferred_model_id)
        await db.commit()
    except Exception as exc:  # noqa: BLE001
        await db.rollback()
        raise _map_exc(exc) from exc
    return Response(data=PreferenceGetResponse(preferred_model_id=preferred))


@router.post("/custom-models/{model_id}/test")
async def test_custom_model(
    model_id: str, db: DBSession, current_user: CurrentUser
):
    """联通性测试: 解析该自定义模型 profile 并做一次最小调用。不抛异常。"""
    svc = _svc(db)
    try:
        profile = await svc.resolve_chat_profile(current_user.id, f"custom:{model_id}")
    except ModelNotFoundError as exc:
        raise HTTPException(status_code=status.HTTP_404_NOT_FOUND, detail=str(exc))
    except ModelUnavailableError as exc:
        raise HTTPException(status_code=status.HTTP_422_UNPROCESSABLE_ENTITY, detail=str(exc))
    except ModelIdError as exc:
        raise HTTPException(status_code=status.HTTP_400_BAD_REQUEST, detail=str(exc))

    ok, msg = await svc.test_profile(profile)
    return Response(data=ConnectionTestResponse(ok=ok, message=msg))
