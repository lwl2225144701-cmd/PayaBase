"""用户 LLM 偏好仓储(SQLAlchemy 异步实现)。

每用户一行: 记录 preferred_model_id。不存在则返回 None(调用方回落系统默认)。
"""
from __future__ import annotations

from uuid import UUID

from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from models.tables import UserLlmPreference


class UserLlmPreferenceRepositoryImpl:
    def __init__(self, session: AsyncSession) -> None:
        self.session = session

    async def get(self, user_id: UUID) -> UserLlmPreference | None:
        result = await self.session.execute(
            select(UserLlmPreference).where(UserLlmPreference.user_id == user_id)
        )
        return result.scalar_one_or_none()

    async def get_preferred_id(self, user_id: UUID) -> str | None:
        row = await self.get(user_id)
        return row.preferred_model_id if row else None

    async def set_preferred(self, user_id: UUID, preferred_model_id: str) -> UserLlmPreference:
        """设/更新首选模型。不存在则插入,存在则更新(upsert)。不 commit。"""
        row = await self.get(user_id)
        if row is None:
            row = UserLlmPreference(user_id=user_id, preferred_model_id=preferred_model_id)
            self.session.add(row)
        else:
            row.preferred_model_id = preferred_model_id
        await self.session.flush()
        return row
