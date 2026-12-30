# M1：真实 Token、首字延迟与调用记录

状态：已完成（已通过自动测试与页面验收）

## 目标

每次问问题和生成成品都自动留一条“调用记录”，能看见每一步花了多久、真实 Token、首字延迟和引用校验结果。

## 界面（参考截图版）

- 顶栏：PayaBase 标志、`← Workspace`、知识库筛选下拉、居中 `Benchmarks / Traces / Datasets` 标签、右侧 `+ Run Eval`。Traces 标签用于调用记录；Benchmarks/Datasets 已由 M2 初版实现，见 [m2-evaluation.md](m2-evaluation.md)。
- 筛选行：`All / Ask / Deliverable` 实际可用；`仅看踩过的回答` 置灰并提示 M3；右侧 `Filter traces...` 搜索框实际按标题/模型过滤。
- 左侧 `Recent Calls (N)` / `SQLite WAL`：最近调用列表，含类型徽标、标题、模型、总耗时和 Token；当前选中项高亮。
- 右侧详情：`Trace #短ID`、类型徽标、模型、`In / Out tok`、`Convert to Eval Case`（置灰）；标题与状态；`5-Step Trace Waterfall`；证据卡；`Citation Verification` 卡；错误信息（如有）。
- 5 步耗时按最终参考截图做成“标签在上、细色条在下”的 5 列结构：Scope（灰）、FTS5（淡蓝）、Read §（淡紫）、LLM（蓝色且占更宽位置，标签含首字延迟）、Cite Check（绿色）。Fast Path 的 FTS5 显示“跳过”。
- **只有 LLM 色条按首字延迟占模型耗时的比例做局部填充；没有进度条、占比图或耗时百分比图。**
- 证据卡：走了 FTS5 时标题是 `FTS5 Retrieval (N hits)`，Fast Path 时是 `Fast Path 证据 (N 段)`；显示 `[S1] 文档名 §章节 + 原文片段`。
- 引用核验卡：显示每条合法引用的 `✓ [S1] Matched 文档 §章节 (L起–止): 片段`、校验耗时和 `100% Grounded` 样式徽标；有编造引用时用警示样式显示被过滤数量。
- 聊天页 `Scoped ...` 折叠条继续显示总耗时和 Token；展开后使用同一套 5 步细条耗时条，并提供“查看全部调用记录 →”链接。
- 空数据、加载中、读取失败、搜索无结果、旧 Trace 缺少明细都有明确状态。

相对最初规划，界面用细条式 5 步耗时条替代了整块瀑布条形图；追踪数据、5 步耗时口径和可核验能力不变。

## 5 个步骤（固定顺序）

| key | 显示名 | 含义 |
|---|---|---|
| `scope` | Scope | 请求开始到知识库/文档范围和读取路径确定 |
| `fts` | FTS5 | `search_kb` 等全文检索耗时；Fast Path 显示“跳过” |
| `read` | Read § | Fast Path 加载全文，或工具读取章节/文档；成品证据整理中非检索部分 |
| `llm` | LLM | 所有模型调用耗时之和；标签写首字延迟，多轮时写调用次数 |
| `cite_check` | Cite Check | 取合法引用、统计编造引用的耗时 |

- 总耗时单独计时，不把重叠步骤硬相加。
- 多轮模型/工具调用合并到同一条记录里。
- Fast Path 没用 FTS5 记 `status=skipped, duration_ms=0`，不伪造数据。
- 失败和取消也尽量留一条记录，状态为 `error` / `canceled`。

## 数据（SQLite `traces`，由 `eval/trace` 负责）

表字段：`id`、`kind`（ask/deliverable）、`kb_id`、`conversation_id`、`message_id`、`label`、`model_label`、`status`、`error_message`、`total_ms`、`ttft_ms`、`llm_calls`、`input_tokens`、`output_tokens`、`total_tokens`、`usage_reported`、`citation_count`、`hallucinated_citation_count`、`tool_rounds`、`fast_path`、`spans_json`、`citations_json`、`evidence_json`、`created_at`。

- `evidence_json`：本次注册过的全部证据明细（marker、doc_id、doc_title、section_no、heading、start_line、end_line、snippet）。
- `citations_json`：最终回答实际使用的合法引用，字段同上。
- 默认保留最近 1000 条；插入后清理更老记录。
- 旧数据库启动时自动建表；已有旧版 `traces` 表时，`EnsureSchema` 会检测并自动 `ALTER TABLE` 补上 `citations_json` 和 `evidence_json` 列，不改原有业务表。
- Ask 成功保存回答后写入 `message_id`；失败/取消的记录可以没有消息关联。
- `usage_reported=true` 要求所有模型调用都返回了真实用量；否则界面显示“未上报”。

## 接口

- `GET /api/traces?kind=&kb_id=&conversation_id=&limit=&offset=`
  - `kind`：空 / `ask` / `deliverable`
  - `limit` 默认 50，范围 1–200；`offset` ≥ 0
  - 返回 `{"data":{"traces":[],"total":0,"limit":50,"offset":0}}`
- `GET /api/traces/{trace_id}`：返回单条记录；不存在 404。
- Trace JSON 新增 `evidence`、`citations` 两个数组，原有字段不变。
- 两个接口都在现有认证中间件后面；开启访问口令后未授权返回 401。
- 问答 `done` SSE 事件新增 `trace_id`、`trace` 两个字段；原有字段不变。
- 加载会话时前端用 `GET /api/traces?conversation_id=...&limit=200` 把 Trace 映射到消息。

## 真实指标口径

- OpenAI 兼容：请求带 `stream_options: {include_usage: true}`，读取流末尾 `usage`；若接口因不支持该参数返回 400，则去掉参数重试一次，用量标为“未上报”。
- Ollama：读取 `prompt_eval_count`、`eval_count`。
- 首字延迟：从模型请求发出到收到第一个内容或工具调用增量。
- 多轮模型调用：Token 累计，`llm_calls` 记录调用次数；`tool_rounds` 是实际调用过工具的轮数。
- 编造引用：最终内容里未注册的 `[Sn]` 编号，按不同编号去重计数。
- Grounded 百分比：有效引用数 /（有效引用数 + 编造引用数）；没有引用时显示“无引用”。

## 验收标准

- [x] 问一次后 `/eval` 出现对应记录；生成一次成品后也有一条。
- [x] 页面结构按参考截图：顶栏、知识库下拉、All/Ask/Deliverable 筛选、搜索、Recent Calls 列表、Trace 详情。
- [x] 5 步耗时用细条式步骤条直接显示；Fast Path 的 FTS5 显示“跳过”。
- [x] 页面没有耗时条形图、进度条或占比图；`progress`/`progressbar` 元素数量为 0。
- [x] 证据卡显示文档、章节、原文片段；引用卡显示逐条合法引用和编造引用提示。
- [x] Token 返回时显示真实值，不返回时显示“未上报”。
- [x] 刷新会话和 `/eval` 后记录仍在，历史回答折叠条仍能关联记录。
- [x] 开启访问口令后未授权访问 `/api/traces` 返回 401。
- [x] Go 测试、vet、前端构建通过；原功能不回归。

## 实现记录

- `eval/trace/`：Trace/Span/Citation 类型、`schema.sql`、旧表补列迁移、SQLite 仓储、HTTP 接口、测试。
- `eval/web/`：`EvalPage.tsx`（截图式顶栏/筛选/列表/详情）、`TraceTimeList.tsx`（细条式 5 步耗时条）、`format.ts`。
- `eval/web/BenchmarksView.tsx`、`DatasetsView.tsx`、`NewEvalRunModal.tsx`：M2 初版评测大屏、题库页和新建评测实验弹窗。
- `internal/llm/`：Usage/TTFT/DurationMS 字段，OpenAI 兼容和 Ollama 用量解析，`stream_options` 回退。
- `internal/agent/`：Ask 与成品生成写 Trace、5 步计时、全部证据和合法引用明细、引用统计；`CitationRegistry.All()`。
- `internal/db/sqlite.go`：打开库时调用 `trace.EnsureSchema`，暴露 `RawDB()`。
- `internal/server/`：注册 `/api/traces`、问答 `done` 附带 Trace、消息关联；`internal/server/trace_handler_test.go`。
- 前端接线：`web/src/App.tsx`（`/eval` 路由）、`web/src/pages/EvalPage.tsx`（薄入口）、`WorkspacePage.tsx`（入口和会话映射）、`AskView.tsx` / `ScopedBanner.tsx`（步骤卡和证据链接）、`api.ts` / `types.ts`；`vite.config.ts`、`tailwind.config.ts`、`tsconfig.json` 支持读取 `eval/web`。
- M1 后续占位（仍置灰，不可点）：`Convert to Eval Case`、`仅看踩过的回答`。`Benchmarks`、`Datasets`、`Run Eval` 已在 M2 初版中实现。

## 验证记录

2026-12-29 实际验证：

- `go test ./... -count=1`：全部通过（包含 `eval/trace`、旧表补列迁移、LLM 用量/TTFT、Agent Trace、访问口令接口测试）。
- `go vet ./...`：通过。
- `npm run build`：TypeScript 与 Vite 构建通过。
- 问答端到端：`病假需要什么材料？` 产生 ask Trace：总耗时 811ms、首字 404ms、输入 1959 / 输出 114 / 合计 2073 Token、引用 2 条、编造引用 0 条；证据 7 段、合法引用 2 条；Fast Path 的 FTS5 显示跳过。
- 旧数据：升级前已有的 5 条 Trace 自动补列后仍可读取（`citations`/`evidence` 为空数组），不报错；新问答的 Trace 带完整明细。
- 页面验收（无头 Edge）：`/eval` 的 Traces 标签出现 Workspace、知识库下拉、Benchmarks/Traces/Datasets、Run Eval、All/Ask/Deliverable、搜索、Recent Calls、5-Step Trace Waterfall、Fast Path 证据卡、Citation Verification；搜索“病假需要什么材料”后 Recent Calls 从 6 条变为 1 条；页面 `progress`/`progressbar` 数量为 0。
- 后续 M2 初版验收：`/eval` 默认 Benchmarks 有 KPI 四卡、TEST CASES 六题、All/Failed/Passed/Trap 筛选、Expected & FTS5 Retrieval、Required Facts Checklist、Model Response；Datasets 标签有完整题库表格。详见 [m2-evaluation.md](m2-evaluation.md) 和 `eval/testdata/screenshots/m1-benchmarks.png`、`m1-datasets.png`。
- 截图：`eval/testdata/screenshots/m1-eval-ask.png`、`m1-answer-trace.png`、`m1-benchmarks.png`、`m1-datasets.png`、`m1-new-eval-run.png`。
- 聊天页验收：在工作台 Ask 页展开最新 `Scoped` 折叠条，出现 `5-Step Trace Waterfall`、Fast Path 证据/引用和“查看全部调用记录”链接。
