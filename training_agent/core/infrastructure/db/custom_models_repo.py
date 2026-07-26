"""用户自定义模型仓储(SQLAlchemy 异步实现)。

只 add / flush / execute, 不 commit(UoW/路由层负责事务提交)。
所有查询按 user_id 隔离(自定义模型完全 per-user 私有)。
"""
from __future__ import annotations

from uuid import UUID

from sqlalchemy import delete, select, update
from sqlalchemy.ext.asyncio import AsyncSession

from models.tables import UserCustomModel


class UserCustomModelRepositoryImpl:
    def __init__(self, session: AsyncSession) -> None:
        self.session = session

    async def list_by_user(self, user_id: UUID) -> list[UserCustomModel]:
        result = await self.session.execute(
            select(UserCustomModel)
            .where(UserCustomModel.user_id == user_id)
            .order_by(UserCustomModel.created_at.desc())
        )
        return list(result.scalars().all())

    async def get_by_id(self, model_id: UUID, user_id: UUID) -> UserCustomModel | None:
        result = await self.session.execute(
            select(UserCustomModel).where(
                UserCustomModel.id == model_id,
                UserCustomModel.user_id == user_id,
            )
        )
        return result.scalar_one_or_none()

    async def create(self, model: UserCustomModel) -> UserCustomModel:
        self.session.add(model)
        await self.session.flush()
        return model

    async def update(self, model_id: UUID, user_id: UUID, **fields) -> bool:
        """按字段原地更新(仅允许改自己的模型)。无字段变更视为成功。"""
        if not fields:
            return True
        result = await self.session.execute(
            update(UserCustomModel)
            .where(UserCustomModel.id == model_id, UserCustomModel.user_id == user_id)
            .values(**fields)
            .execution_options(synchronize_session=False)
        )
        return (result.rowcount or 0) > 0

    async def delete(self, model_id: UUID, user_id: UUID) -> bool:
        result = await self.session.execute(
            delete(UserCustomModel)
            .where(UserCustomModel.id == model_id, UserCustomModel.user_id == user_id)
            .execution_options(synchronize_session=False)
        )
        return (result.rowcount or 0) > 0
