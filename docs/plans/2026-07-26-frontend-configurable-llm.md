# 前端可配置 LLM 方案（多模型 + 云端 API + 本地 Ollama）

> 日期：2026-07-26
> 状态：后端已实现（2026-07-20）；前端 api.ts 已接真实端点
> 关联：截图侧栏"内置模型（DeepSeek-V4-Flash/GLM-5.2/Hy3）+ 设置首选与自定义模型"
>
> 实现摘要（2026-07-20）：
> - DDL：`migrations/versions/0004_user_llm_models.py` + `models/tables.py` 新增 `user_custom_models` / `user_llm_preferences`。
> - 领域层：`core/domain/llm/{model_id,builtin_registry,profile_resolver}.py`（纯逻辑）。
> - 基础设施：`core/infrastructure/security/fernet.py`（Fernet 加密 api_key）+ `core/infrastructure/db/{custom_models_repo,preferences_repo}.py`。
> - 应用层：`core/application/llm/preference_service.py`（resolve_chat_profile / CRUD / 首选 / 连通性测试）。
> - 工厂：`core/llm/factory.py` 的 `get_llm_client` 接受 `profile_override`。
> - 聊天链路：`ChatRequest` 增 `model_id`/`thinking_mode`；`handle_chat` 注入 override；`RoutingRequest`/`select_task_profile` 透传 thinking_mode。
> - 路由：`api/routers/llm.py` 6 端点（/api/llm/models、/custom-models CRUD、/preferences、/custom-models/{id}/test）。
> - 前端：`web/src/lib/api.ts` 7 个 LLM 函数接真实端点；`chatStream*` 透传 model_id/thinking_mode；占位 UI 已可用。
> - 内置模型 endpoint/model 名见 `builtin_registry.py`（单一改点），`.env` 需设 `LLM_ENCRYPTION_KEY`（脚本生成）+ 各内置 `LLM_*_API_KEY`。

---

## 1. 目标 & 非目标

### 1.1 目标
- 用户在聊天页面**实时切换模型**（点输入框内"DS 快速"chip → 下拉选 DeepSeek/GLM/Hy3/Ollama/自定义）。
- 用户在**设置页管理自己的模型**：内置模型只读展示，自定义模型可增删改。
- 支持三类 provider：**云端 OpenAI 兼容 API**（DeepSeek、GLM、OpenAI、Azure OpenAI、自建网关等）+ **本地 Ollama** + 系统预置的 2~3 个内置模型。
- 现有 `.env` 配置作为**系统默认/兜底**，行为不变（向后兼容）。

### 1.2 非目标（v1 不做）
- 模型智能路由（按 query 自动选最快/最便宜）。
- 成本/配额统计。
- 多模型并行 + 答案对比。
- 团队级/租户级统一模型（v1 仅做 per-user，团队级后续扩展）。

---

## 2. 现状摘要（基于代码核对）

| 模块 | 现状 |
|------|------|
| `core/llm/profiles.py` | `LLMProfile` 数据类已支持 `provider/api_key/base_url/model/timeout` |
| `core/llm/factory.py` | `get_llm_profile(purpose)` 按 `settings.llm_chat_*`/`llm_classify_*`/`llm_vision_*` 装配，**单模型单实例**；client 缓存 key 含全部维度 |
| `core/llm/client.py` | `LLMClient` 三种 provider 已实现（OpenAI / OpenAI 兼容 / Ollama） |
| `chat_pipeline.py:320` | `llm = get_llm_client("chat")` —— 取的是全局单一 chat 模型 |
| `ChatRequest` | 仅 `message/knowledge_base_id/web_search`，**无 model_id 字段** |
| `User` 表 | 无偏好字段 |
| 前端 `lib/api.ts` | 无 `model_id` / `getModels()` 等 API |

**核心改造点**：把"单 LLM 配置"升级为"模型注册表 + 每用户偏好 + 请求级覆盖"，不动 LLMClient 协议层。

---

## 3. 整体架构

```
┌────────────────────────────────────────────────────────────────────┐
│  Frontend                                                           │
│  ┌─────────────────┐    ┌──────────────────────────┐              │
│  │ Input Model      │    │ /settings Models Page   │              │
│  │ Chip ("DS 快速") │    │ - 内置(只读)            │              │
│  │  ↓ onChange      │    │ - 自定义(增删改)        │              │
│  └────────┬────────┘    │ - 默认首选               │              │
│           │ selected     └──────────┬───────────────┘              │
│           │ model_id               │ PUT /api/llm/preferences       │
│           ▼                         ▼                                │
│  ┌──────────────────────────────────────────┐                      │
│  │ chatStream(convId, msg, kbId, model_id)  │                      │
│  └────────────────┬─────────────────────────┘                      │
└───────────────────┼─────────────────────────────────────────────────┘
                    │ POST /api/conversations/{id}/chat  body={model_id}
                    ▼
┌────────────────────────────────────────────────────────────────────┐
│  API Layer (api/routers/chat.py + api/routers/llm.py)              │
│   - chat_router: 解析 body.model_id → 传给 handle_chat             │
│   - llm_router:  GET/PUT /api/llm/models + preferences              │
└────────────────────────────┬───────────────────────────────────────┘
                             │
┌────────────────────────────▼───────────────────────────────────────┐
│  Application (core/application/llm/)                                │
│   LlmPreferenceService.resolve_chat_profile(user_id, model_id)     │
│   ├─ 1) 解析 model_id ("builtin:deepseek-v4-flash" | "uuid:xxx")  │
│   ├─ 2) 查表: builtin → registry; custom → user_custom_models      │
│   ├─ 3) 解密 api_key (Fernet, .env 配 LLM_ENCRYPTION_KEY)          │
│   └─ 4) 装配 LLMProfile (provider/base_url/model/api_key)          │
└────────────────────────────┬───────────────────────────────────────┘
                             │
┌────────────────────────────▼───────────────────────────────────────┐
│  Domain (core/domain/llm/)                                          │
│   - BuiltInModelRegistry (BUILTIN_MODELS: list[BuiltInModelSpec])  │
│   - ModelId (VO: 标识 builtin vs custom)                            │
│   - resolve_builtin_profile(spec_id, settings) 纯函数               │
└────────────────────────────┬───────────────────────────────────────┘
                             │
┌────────────────────────────▼───────────────────────────────────────┐
│  Infrastructure (core/infrastructure/db/llm_*.py)                   │
│   - UserCustomModelRepo (CRUD)                                     │
│   - UserLlmPreferenceRepo (preferred_model_id)                      │
└────────────────────────────┬───────────────────────────────────────┘
                             │
┌────────────────────────────▼───────────────────────────────────────┐
│  LLMClient (core/llm/client.py) ★ 无改动                            │
│   get_llm_client("chat", profile_override=resolved_profile)        │
│   cache_key 改成 (user_id, model_id, profile_hash)                  │
└────────────────────────────────────────────────────────────────────┘
```

**关键设计：完全向后兼容**
- `chat_pipeline` 取 `model_id is None` 时走当前 `.env` 默认（保持今天的行为）。
- 现有部署不动 .env 也能跑，新功能纯增量。

---

## 4. 数据模型

### 4.1 新增表

```sql
-- 用户自定义模型
CREATE TABLE user_custom_models (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label VARCHAR(100) NOT NULL,           -- 显示名,如 "我的 GPT-4o"
    provider VARCHAR(30) NOT NULL,         -- 'openai' | 'openai_compatible' | 'ollama'
    base_url TEXT NOT NULL,
    api_key_encrypted BYTEA,               -- Fernet 加密; Ollama 可为 NULL
    model_name VARCHAR(200) NOT NULL,
    timeout_sec FLOAT DEFAULT 60.0,
    is_active BOOLEAN DEFAULT TRUE,
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW(),
    UNIQUE(user_id, label)
);
CREATE INDEX idx_user_custom_models_user ON user_custom_models(user_id);

-- 用户 LLM 偏好
CREATE TABLE user_llm_preferences (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    preferred_model_id VARCHAR(200) NOT NULL,   -- 'builtin:<spec_id>' 或 'custom:<uuid>'
    updated_at TIMESTAMP DEFAULT NOW()
);
```

### 4.2 内置模型注册（代码硬编码，非数据库）

```python
# core/domain/llm/builtin_registry.py
BUILTIN_MODELS: list[BuiltInModelSpec] = [
    BuiltInModelSpec(
        spec_id="deepseek-v4-flash",
        display_name="DeepSeek-V4-Flash",
        provider="openai_compatible",
        base_url="https://api.deepseek.com/v1",
        model="deepseek-v4-flash",
        api_key_env="LLM_DEEPSEEK_API_KEY",   # 从 .env 读
        is_new=False,
    ),
    BuiltInModelSpec(
        spec_id="glm-5.2",
        display_name="GLM-5.2",
        provider="openai_compatible",
        base_url="https://open.bigmodel.cn/api/paas/v4",
        model="glm-5.2",
        api_key_env="LLM_GLM_API_KEY",
    ),
    BuiltInModelSpec(
        spec_id="hy3",
        display_name="Hy3",
        provider="openai_compatible",
        base_url="https://api.hy3.example/v1",
        model="hy3",
        api_key_env="LLM_HY3_API_KEY",
        is_new=True,
    ),
]
```

> **注意**：内置模型 id 和具体的 cloud endpoint/model 名是**项目特有**的，落地时按你截图实际用哪个调。registry 是单一改点。

### 4.3 不新建表（沿用现有）
- `Conversation.meta` 已存 JSONB，**不动**（per-conversation 模型选择是 v2 再考虑，v1 用全局用户偏好 + 单次请求覆盖）。
- `User` 表**不动**（偏好独立成表，避免污染主表）。

---

## 5. API 设计

### 5.1 新增 `api/routers/llm.py`

| 方法 | 路径 | 鉴权 | 说明 |
|------|------|------|------|
| `GET` | `/api/llm/models` | `CurrentUser` | 列出当前用户可见的所有模型：内置 + 自定义 + 当前首选 |
| `POST` | `/api/llm/custom-models` | `CurrentUser` | 新增自定义模型（label/provider/base_url/api_key/model_name/timeout_sec） |
| `PUT` | `/api/llm/custom-models/{id}` | `CurrentUser` | 改（只能改自己的） |
| `DELETE` | `/api/llm/custom-models/{id}` | `CurrentUser` | 删 |
| `GET` | `/api/llm/preferences` | `CurrentUser` | 取首选模型 |
| `PUT` | `/api/llm/preferences` | `CurrentUser` | 设首选 `{preferred_model_id: "builtin:deepseek-v4-flash"}` |
| `POST` | `/api/llm/custom-models/{id}/test` | `CurrentUser` | 联通性测试（调一次 list/models 或 ping 端点） |

### 5.2 修改 `chat_router`

- `ChatRequest` 加字段 `model_id: str | None = None`。
- `handle_chat(conversation_id, message, kb_id, web_search, files, db, current_user, model_id=None)`。
- 内部走 `LlmPreferenceService.resolve_chat_profile(current_user.id, model_id)`，得到 `LLMProfile` 后用 `get_llm_client("chat", profile_override=profile)`。

### 5.3 SSE 流式响应
- 不变。模型切换对前端透明（chat 只发 content chunk）。

---

## 6. 关键设计决策（请审）

### 6.1 API Key 加密
- **方案**：Fernet 对称加密（`cryptography` 库已常见），密钥从 `.env` 的 `LLM_ENCRYPTION_KEY` 读取（32-byte url-safe base64）。
- **存**：`api_key_encrypted BYTEA`，仅服务端解密。
- **不存明文、不返回前端**：list models 接口**不返回** api_key（前端只看到 label/provider/base_url/model_name 用于展示）。
- **解密时机**：只在构造 `LLMProfile` 时一次性解密，放进 profile 后随 cache 走。

### 6.2 内置 vs 自定义模型的一致性
- 内置模型 api_key 来自 `.env`，**不在 DB 存**；删除 .env 配 → 内置模型显示"未配置"（灰显不可选）。
- 自定义模型**完全 per-user**，别人看不到。

### 6.3 模型选择优先级
```
请求体 model_id  →  用户首选 preferences.preferred_model_id
                  →  系统默认 settings.llm_chat_*  (今天的行为)
```
前端每条消息可临时覆盖首选（适合"这条用 GPT-4o 试一下"），不持久化。

### 6.4 缓存键改造
- 当前：`(purpose, provider, base_url, model, api_key, header_name, prefix, timeout)`
- 改后：`(user_id, model_id, profile_hash)` —— 避免用户 A 的 client 被用户 B 复用（即使配同一个模型，user_id 不同也不串）。
- 测试场景：`clear_llm_client_cache()` 仍然支持。

### 6.5 DDD 分层落地（按你定的规范）
```
core/domain/llm/
   builtin_registry.py     # BUILTIN_MODELS + 解析函数(纯逻辑)
   model_id.py             # ModelId VO + parse("builtin:xxx" | "custom:uuid")
   profile_resolver.py     # resolve_profile(spec_id, settings) -> LLMProfile(纯函数)
core/infrastructure/db/
   custom_models_repo.py   # SQLAlchemy 仓储实现
   preferences_repo.py
core/application/llm/
   preference_service.py   # 编排:user_id + model_id → LLMProfile
api/routers/llm.py         # FastAPI 路由
```
旧 `core/llm/factory.py` 改造为接受 `profile_override` 参数（签名加默认 None），向后兼容。

### 6.6 思考模式（顺手做掉）
- 截图右下"思考模式（快速/深度）"——后端 `strategy.py:43 select_task_profile` 已区分。
- 在 `ChatRequest` 加 `thinking_mode: Literal["fast","deep"] | None = None`，传给 `select_task_profile`。
- 范围小，**纳入 Phase 1 一起做**。

---

## 7. 阶段拆分与工作量

### Phase 1（MVP，目标 ~5 天）
| # | 工作 | 文件 | 估算 |
|---|------|------|------|
| 1.1 | 数据库 migration + ORM 模型 | `migrations/versions/0004_user_llm.py`、`models/tables.py` 加 2 表 | 0.5d |
| 1.2 | 内置模型注册表（领域层） | `core/domain/llm/builtin_registry.py`、`model_id.py`、`profile_resolver.py` | 0.5d |
| 1.3 | 仓储 + 服务 | `core/infrastructure/db/custom_models_repo.py`、`preferences_repo.py`、`core/application/llm/preference_service.py` | 1d |
| 1.4 | `factory.py` 改造接受 profile_override；`get_llm_client` cache_key 改 | `core/llm/factory.py` | 0.5d |
| 1.5 | `handle_chat` + `ChatRequest` + chat_router 加 `model_id` | `core/chat/chat_pipeline.py`、`api/routers/chat.py`、`api/schemas/chat.py` | 0.5d |
| 1.6 | `llm_router` 6 个端点 | `api/routers/llm.py` | 1d |
| 1.7 | Fernet 加密工具 + `.env` 示例 | `core/infrastructure/security/fernet.py`、`scripts/init_llm_encryption_key.py` | 0.5d |
| 1.8 | 思考模式 + 单测 | `strategy.py` 暴露、`ChatRequest` 加字段、单测 10 条 | 0.5d |
| 1.9 | 前端：input model chip 下拉 + 设置页骨架 | `web/src/components/chat/model-selector.tsx`、新增 `app/settings/models/page.tsx` | 1d |
| 1.10 | 前端：自定义模型 CRUD + 首选保存 | 同上 | 0.5d |

**Phase 1 总计 ~5~6 天**

### Phase 2（增强，可选）
- 模型**测试连通性**端点（调 `/v1/models` 或 ping）。
- 内置模型 `.env` 缺失时前端灰显 + 友好提示。
- per-conversation 模型选择（`Conversation.meta` 加 `model_id`）。
- 模型调用日志/统计（按 model 聚合 latency、tokens）。

### Phase 3（远期）
- 智能路由（按 query 类型自动选 model）。
- 成本/配额统计。
- 团队级默认模型（admin 可强制）。

---

## 8. 兼容性 & 风险

| 项 | 兼容方案 | 风险等级 |
|----|---------|---------|
| 现有 .env 配置 | `model_id is None` 走原路径，行为零变 | 低 |
| 现有 chat_router 调用方 | `ChatRequest.model_id` 默认 None，旧 JSON 不传也对 | 低 |
| 现有 client 缓存 | key 改了会**自然失效**，下次冷启动重建 | 低 |
| Ollama endpoint 用户自己填的 base_url | 前端表单校验（http(s):// + 非空），后端 schema 校验 | 中（用户可能填错） |
| API key 加密丢失密钥 | 启动时校验 `.env` 有 `LLM_ENCRYPTION_KEY`，缺失则 built-in 提示 + 自定义模型 503 | 中 |
| 用户清空 DB 后再访问 | 用户级 row，CASCADE 清干净 | 低 |
| 跨用户缓存泄漏 | cache_key 含 user_id，从源头隔离 | 低 |

**已识别但可接受的隐藏风险**：
- `cryptography` 库需在 `requirements.txt`（核查一下是否已在）；不在则加一行。
- Fernet 密钥如果换密钥 → 旧加密数据**无法解密**（设计如此，提示管理员）。

---

## 9. 验证策略

### 9.1 单元测试（domain + service）
- `model_id.parse("builtin:deepseek-v4-flash")` → `ModelId(kind="builtin", spec_id="deepseek-v4-flash")`
- `model_id.parse("custom:abc-uuid")` → `ModelId(kind="custom", uuid=...)`
- `model_id.parse("garbage")` → 抛错
- `resolve_builtin_profile("deepseek-v4-flash", mock_settings)` → 正确装配 provider/base_url/model/api_key
- 缺 `LLM_DEEPSEEK_API_KEY` → 返回 profile 但 api_key 为空 → 上层判定不可用

### 9.2 集成测试（PG + 真实路由）
- 增删改自定义模型（CRUD 端到端）
- 设首选 → 模拟聊天请求 → `handle_chat` 内部应使用首选 profile（mock LLMClient 验证构造参数）
- model_id 缺省 → 走 .env 默认（mock get_llm_client 验证调用）

### 9.3 端到端（人工）
1. 后端：起服务 + 起 Ollama（本地）+ 起 OpenAI 兼容 mock。
2. 前端：登录 → 设置页加一个自定义模型（Ollama, base=http://localhost:11434）→ 测试连通性 OK。
3. 聊天页：下拉选自定义 Ollama → 发送"你好" → 应能流式返回。
4. 切回内置 DeepSeek → 同样能跑。
5. 重启服务 → 首选 / 自定义模型仍在（DB 持久化）。
6. 关闭/重启 Ollama → 提示"模型不可用"，不崩。

### 9.4 沙箱可做的（无需实库）
- 纯逻辑单测：`domain/llm/*` 全可跑。
- 加密工具单测：Fernet 加解密 round-trip。
- `factory.profile_override` 单测：mock settings + 传自定义 profile 验证 client 构造参数正确。

---

## 10. 待你拍板的点

| # | 问题 | 我的建议 |
|---|------|---------|
| A | 内置模型 id 与真实 endpoint/model 名（截图 3 个是占位） | 落地前你提供真实 base_url / model / api_key 的 .env key 名 |
| B | `LLM_ENCRYPTION_KEY` 怎么管理 | 部署时一次性生成存 .env；提供 `scripts/init_llm_encryption_key.py` 辅助生成 |
| C | 是否需要"模型测试连通性"端点（Phase 1 vs 2） | 进 Phase 1（成本低、价值高） |
| D | 思考模式是否一起做 | 是（成本极低、截图同时出现） |
| E | Phase 1 一起做还是先做后端再做前端 | 一起做，UI 不上没法验收 |

---

## 11. 执行顺序（一旦你确认 Phase 1）

```
1. migration 0004 + ORM 模型           ← DDL 先到位
2. domain/llm (registry + model_id)    ← 纯逻辑,先单测覆盖
3. infrastructure (Fernet + repo)      ← 加解密 + 仓储
4. application (preference_service)    ← 编排,带 mock 单测
5. llm/factory.py profile_override     ← 核心改造,签名不变
6. chat_pipeline + router 加 model_id  ← 后端对外贯通
7. llm_router 6 端点 + 单测            ← API 完整
8. 前端: model-selector + settings页   ← UI
9. 端到端实测                          ← PG + 真实 Ollama/OpenAI mock
10. 提交推送 + 文档更新
```