# PayaBase KB 问答慢速定位报告

> 定位时间：2026-08-19 23:40 · 模式：只读分析（未改代码） · 分支：dev
> 结论先行：一次 `rag_qa`（即便 KB 为空、返回 0 条）实测 **24–40 秒**，瓶颈不在 LLM 本身，而在**远程 PG 网络延迟 × HyDE × agentic 空转**三重叠加。

---

## 一、真实耗时拆解（日志证据，rag_qa，总耗时 39277ms）

| 阶段 | 耗时 | 占比 | 说明 |
|------|------|------|------|
| 查询可见 KB 列表 | 907 ms | 2% | 远程 PG 往返 |
| 路由决策 | 2 ms | 0% | 规则命中（快） |
| **首轮检索** | **14271 ms** | **36%** | embedding 1220 + **HyDE 3498** + **vector_sql 7769** + bm25 1781 |
| **agentic 3 轮** | **~21000 ms** | **53%** | 3 次 evaluate/rewrite LLM + 2 次重检索（各含 HyDE 3.6/4.6s + vector_sql 1.6/0.9s） |
| answer LLM 流式 | 2012 ms | 5% | 首 token 937ms + 输出 1s（DeepSeek 正常） |
| 收尾/持久化 | ~1000 ms | 3% | DB 写入 |

> 另一条 `document_summary` 总 27755ms，其中检索 16510ms（embedding 5003 + hyde 5458 + vector_sql 2804 + bm25 3241）。
> 第三条 `rag_qa`（无 active_kb）总 23977ms，agentic 3 轮纯跑 LLM eval/rewrite 约 6s + LLM 2.9s + KB列表 3.4s + 路由 small_llm 1.6s。

---

## 二、六大瓶颈（按严重度排序）

### P0-1 远程 PG 网络延迟（根因之一）
- **证据**：从 WSL 对 `172.16.3.145:5432` 单次 `SELECT 1` 实测 **0.58–1.2s/次**。
- **影响**：`vector_sql_ms` 高达 1.6–7.7s、`bm25_ms` 1.8–3.2s、KB 列表 0.9–3.4s。一个向量检索查询内部有多次网络往返（prepare/bind/exec/fetch），每次 ~1s 累加。
- **放大效应**：agentic 每轮重检索都再付一次这个代价。

### P0-2 HyDE 默认开启，每次检索白跑 1 次 LLM（根因之二）
- **证据**：`hyde_enabled = True`（默认开）；日志 `hyde_ms = 3498 / 3630 / 4650 / 5458 ms`。
- **机制**：HyDE 先让 DeepSeek 生成"假设答案"再做 embedding，目的是提升检索质量。
- **问题**：
  - 对"KB 无结果 / 0 chunk"场景完全无收益（生成的假设答案拿去比对空表）。
  - agentic 每轮重检索又跑一次 HyDE → 3 轮 = **3 次 HyDE LLM ≈ 12s 纯浪费**。
  - DeepSeek 非流式调用，首 token 延迟 + 短输出 3–5s。

### P0-3 agentic_rag 在 0 结果时不短路（根因之三）
- **证据**：日志 `round=0/1/2 sufficient=False`，`chunks=0` 仍跑满 3 轮。
- **机制**：`agentic_retrieval.py` 循环里，`evaluate_retrieval` 看到 0 chunks 必然判 `sufficient=False`，于是改写→重检→再评，直到 max_rounds=3。
- **浪费**：6 次 eval/rewrite LLM + 2 次重检索（含 2 次 HyDE）≈ 20s，对"KB 没文档"纯属空转。

### P1-1 chunks 表向量索引缺失
- **证据**：`chunks` 表只有 3 个 btree 索引，`vector` 列无 HNSW/IVFFlat/GIST 向量索引。
- **当前影响小**：总 chunk 仅 39 条，全表扫描尚可。
- **未来致命**：chunk 上万后，`ORDER BY vector <=> $1 LIMIT 5` 退化成全表排序，检索时间线性恶化。

### P1-2 KB 列表查询每次重复查 DB
- **证据**：每次对话开头 `查询知识库列表: 907–3397ms`。
- **问题**：用户可见 KB 列表变动频率极低，却每轮对话都查远程 PG，未做任何缓存。

### P1-3 路由用 DeepSeek 当小模型分类器
- **证据**：规则未命中时走 `small_llm`，`路由决策完成: 1562ms, source=small_llm`。
- **问题**：用 deepseek-chat（大模型）做意图分类，偏慢且费钱。应换更小更快的模型或纯规则兜底。

### P2 chat_request_concurrency = 4
- 并发上限 4，高并发时排队。单用户场景非主因，但多人同时用会放大延迟。

---

## 三、优化方案（按性价比排序，预期收益有依据）

### 第一梯队（立竿见影，预计把 24–40s 压到 5–8s）

**① agentic 首轮 0 结果即短路**（改 `agentic_retrieval.py`，5 行）
- 首轮 `chunks=0` 直接判 sufficient 并退出循环，不再改写/重检。
- 预期：空 KB 场景省 ~20s；有 KB 场景不受影响。
- 风险：极低。

**② HyDE 默认关闭 / 改为"仅首轮且 chunks>0 时才跑"**（改 `.env` + `retriever.py` 守卫）
- `.env` 加 `HYDE_ENABLED=false` 一键关；或代码层 `if 首轮 and 有命中 才跑 HyDE`。
- 预期：每次检索省 3–5s，agentic 3 轮省 9–15s。
- 风险：低（HyDE 是质量增强，关掉只降检索召回质量，不影响可用性）。

**③ PG 连接池 + 查询批量化**（改 `config.py` / `db.py`，启用连接池 + prepared statement）
- 远程 PG 单次往返 ~1s 是物理瓶颈，只能靠"减少往返次数 + 连接复用"。
- 预期：vector_sql 从 1.6–7.7s 压到 0.3–0.8s。
- 风险：中（需调整 asyncpg pool 配置）。

### 第二梯队（治本，为数据量增长兜底）

**④ 给 chunks.vector 建 HNSW 索引**
```sql
CREATE INDEX IF NOT EXISTS ix_chunks_vector_hnsw
  ON chunks USING hnsw (vector vector_cosine_ops)
  WITH (m = 16, ef_construction = 64);
-- 同时确保按 kb_id 过滤的复合索引：
CREATE INDEX IF NOT EXISTS ix_chunks_kb_vector ON chunks USING hnsw (vector) WHERE ...;
```
- 预期：chunk 上万后检索从"全表扫描秒级"回到"毫秒级"。

**⑤ KB 列表缓存**（TTL 60s 的进程内缓存）
- 预期：每轮对话省 0.9–3.4s。

**⑥ 路由小模型换更轻的模型或纯规则扩展**
- 规则覆盖更多关键词，减少 fallback 到 small_llm 的次数。
- 或接本地小模型（Qwen-1.5B / Ollama）做分类。

### 第三梯队（架构级，按需）

**⑦ vectord embedding 冷启动优化**：预热模型 / 常驻；当前偶发 1.2–5s。
**⑧ agentic eval/rewrite 换小模型**：用便宜快速模型做相关性判断，DeepSeek 只做最终回答。
**⑨ 检索结果缓存**：相似 query 的 embedding/rerank 结果短时缓存。

---

## 四、一句话结论

> 不是 LLM 慢，是**远程 PG 每次往返 ~1s × 多次往返 + HyDE 每轮白跑 1 次 LLM + agentic 在 0 结果时还空转 3 轮**三重叠加。

最高性价比的三步：**agentic 首轮 0 结果短路 → 关 HyDE → PG 连接池**，预计把单次 rag_qa 从 24–40s 压到 5–8s。

> ⚠️ 本报告为只读定位，未改任何代码。要落地优化切到 Craft 模式，建议从第一梯队三项做起。
