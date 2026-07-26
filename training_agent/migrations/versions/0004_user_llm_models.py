"""create user_custom_models and user_llm_preferences (per-user configurable LLM)

多模型可配置:
- user_custom_models: 用户自定义模型(provider/base_url/api_key_encrypted/model_name),
  api_key 以 Fernet 密文存 BYTEA, 随 users 级联删除。
- user_llm_preferences: 每用户一行, 记录首选模型(preferred_model_id), 随 users 级联删除。

外键策略:
- user_custom_models.user_id -> users.id ON DELETE CASCADE
- user_llm_preferences.user_id -> users.id ON DELETE CASCADE

Revision ID: 0004_user_llm_models
Revises: 0003_chunk_context_blocks
Create Date: 2026-07-20
"""
from alembic import op

revision = "0004_user_llm_models"
down_revision = "0003_chunk_context_blocks"
branch_labels = None
depends_on = None


def upgrade() -> None:
    op.execute(
        "CREATE TABLE IF NOT EXISTS user_custom_models ("
        "    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),"
        "    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,"
        "    label VARCHAR(100) NOT NULL,"
        "    provider VARCHAR(30) NOT NULL,"
        "    base_url TEXT NOT NULL,"
        "    api_key_encrypted BYTEA,"
        "    model_name VARCHAR(200) NOT NULL,"
        "    timeout_sec DOUBLE PRECISION DEFAULT 60.0,"
        "    is_active BOOLEAN DEFAULT TRUE,"
        "    created_at TIMESTAMP NOT NULL DEFAULT now(),"
        "    updated_at TIMESTAMP NOT NULL DEFAULT now(),"
        "    UNIQUE(user_id, label)"
        ")"
    )
    op.execute("CREATE INDEX IF NOT EXISTS ix_user_custom_models_user ON user_custom_models(user_id)")

    op.execute(
        "CREATE TABLE IF NOT EXISTS user_llm_preferences ("
        "    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,"
        "    preferred_model_id VARCHAR(200) NOT NULL,"
        "    updated_at TIMESTAMP NOT NULL DEFAULT now()"
        ")"
    )


def downgrade() -> None:
    op.execute("DROP TABLE IF EXISTS user_llm_preferences")
    op.execute("DROP TABLE IF EXISTS user_custom_models")
