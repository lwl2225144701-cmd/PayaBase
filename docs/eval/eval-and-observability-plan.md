# PayaBase 原生追踪与评测平台规划（纯 Go + SQLite）

> 定位：**完全内嵌于 PayaBase 单二进制的轻量级追踪与评测平台**
> 原则：零 Docker、零 ClickHouse/Redis/MinIO、零 Python、100% 本地 SQLite 持久化，常态内存仍维持 ~15–20 MB。

---

## 1. 为什么改为原生自建

外部自托管追踪平台（如 Langfuse v3）需同时运行 6–7 个容器（含 ClickHouse、PostgreSQL、Redis、MinIO），最低要求 4 核 16 GB 内存，与 PayaBase 的极简单文件定位冲突。

自建原生平台的优势：
- **零额外运维与内存**：复用现有 `data/payabase.db`（SQLite WAL）与前后端单二进制；
- **100% 贴合 PayaBase 语义**：原生理解知识库范围（`Scoped Docs`）、SQLite FTS5 章节命中、`[Sn]` 行号核验与 JSON/Markdown 成品降级；
- **数据完全不出本地**：个人/内部私有文档的完整追踪和错题分析都在本机完成；
- **独有飞轮闭环**：在 `Ask` 里发现一次答错，1 秒点击「转成评测题」，直接沉淀进回归测试集。

---

## 2. 平台四大核心能力

### 2.1 全链路透明追踪（Traces）
每次 `Ask` 问答或 `Deliverable` 成品生成自动记录一条 Trace，包含完整步骤明细：
- **5 步耗时拆分**：`圈定范围 → FTS5 检索 → 读章节 → 模型推理（含 TTFT 首字延迟）→ 引用校验`；
- **真实 Token 统计**：补齐 OpenAI 兼容流式（`stream_options.include_usage`）与 Ollama（`prompt_eval_count` / `eval_count`）的真实 `Input / Output Tokens`；
- **引用健康度**：自动记录有效引用数与被过滤的幻觉 `[Sn]` 编号数。

### 2.2 评测题库管理（Datasets + 一键 AI 出题）
- 支持手动增删改测试题、标准 JSON 导入导出；
- 支持**基于当前知识库一键自动生成测试集**（自动按文档章节生成「单文档事实题 / 跨文档综合题 / 无依据拒答陷阱题」，用户勾选微调即可用，免去手写题库门槛）。

### 2.3 双层评测引擎（Retrieval + Agent E2E）
- **Layer 1 · FTS5 检索评测（零 Token、毫秒级）**：直接测分词与 BM25 排序，产出 `HitRate@K`、`MRR`、`P50 / P95 延迟`；
- **Layer 2 · Agent 端到端评测（支持双模型横向 PK）**：用同一题库对比不同模型或 Prompt（支持多次运行测 `pass^k`），产出 4 项硬指标：
  1. **引用无幻觉率**（是否编造未注册 `[Sn]` + 目标文档/章节命中率）
  2. **关键事实覆盖率**（是否命中必含数字/术语/条款）
  3. **陷阱题拒答率**（针对库中无依据问题是否诚实拒答）
  4. **效率指标**（平均工具轮数、平均延迟、总 Token 消耗）

### 2.4 原生前端可视化（与主工作台统一冷灰蓝极简风格）

视觉严格沿用主工作台的 DeepSeek 冷灰蓝体系（`#F4F6FA` 画布 + `#FFFFFF` 主白卡 + `#4D6BFE` 钴蓝主色 + 珊瑚红/翠绿语义状态，支持深色模式）。

1. **入口设计**：主工作台顶栏右侧（主题切换与设置图标旁）增加 1 个轻量图标入口，点击进入 `/eval` 追踪与评测中心，左上方提供 `← 返回知识工作台` 无缝切回。
2. **嵌入 `Ask` 卡片的「单次链路瀑布条」**：点开回答顶部 `Scoped` 折叠条，横向展示 5 步耗时占比、真实 Token、TTFT 与引用校验结果。
3. **`/eval` 三标签居中胶囊坞**：
   - **Tab 1 · 评测大屏（Benchmarks，默认单模型视图）**：顶栏支持选知识库 + 选题库 + 单模型下拉选择（默认单模型评测，通过 `Compare Model` 开关按需切入双模型横向 PK）+ `+ Run Eval`（SSE 实时进度）；主区域含 4 格核心 KPI 卡（`Overall Pass Rate`、`Citation Groundedness`、`Fact Coverage`、`FTS5 HitRate@5`）、左侧题单（支持 `All / Failed / Passed / Trap` 筛选）与右侧**错因钻取面板**（上方 5 步耗时瀑布条 `Scope → FTS5 → Read § → LLM (TTFT) → Cite Check` + 真实 Token；下方左栏看期望章节召回状态与必含事实点 Checklist，右栏看单模型回答、有效 `[Sn]` 引用与被拦截的幻觉编号，点 `Open Source →` 滑出原文侧览抽屉）。
   - **Tab 2 · 调用追踪（Traces）**：白卡内左右分栏——左侧近期调用流（支持按 `Ask / Deliverable / 👎 Flagged` 过滤），右侧复用 5 步水平瀑布条 + `FTS5 Retrieval` / `Citation Verification` 明细 + 右上角 `+ Convert to Eval Case` 一键转评测题。
   - **Tab 3 · 题库管理（Datasets）**：顶部支持数据集切换、`Import / Export JSON` 与 **`AI Auto-Generate Cases`**（一键生成 Fact / Cross-Doc / Trap 题库）；下方为紧凑可编辑题单（展示题型标签、问题、期望章节、必含事实关键词与期望行为）。

#### UI 最终定稿参考图与交互 Demo
- **单文件交互参考 Demo**：[eval-ui-demo.html](./eval-ui-demo.html)（浏览器直接打开，默认单模型评测视图并支持 `Compare Model` 开关，完整覆盖三视图与交互细节）

![Benchmarks 评测大屏（最终确认版）](./assets/payabase-eval-benchmarks.jpg)

![Traces 调用追踪（最终确认版）](./assets/payabase-eval-traces.jpg)

![Datasets 题库管理（最终确认版）](./assets/payabase-eval-datasets.jpg)

---

## 3. SQLite 数据模型规划（复用 `payabase.db`）

在现有表之外新增 4 张轻量表（开启外键级联清理，可选按条数自动保留最近 1000 条 Trace 防膨胀）：
- `traces`：单次 `Ask` / `Deliverable` 的总耗时、TTFT、模型、Input/Output Token、步骤明细 JSON（`spans_json`）、引用统计、状态与反馈（`thumbs_up / thumbs_down`）；
- `eval_datasets`：评测题库元信息（归属 `kb_id`、名称、描述）；
- `eval_cases`：单道评测题（题型、问题、期望文档/章节、必含关键词组、是否期望拒答、参考备注）；
- `eval_runs` & `eval_run_items`：每次评测实验的汇总指标与逐题结果快照（支撑历史趋势与双模型对比）。

---

## 4. 模块目录规划（待按阶段创建）

```text
PayaBase/
├── docs/
│   ├── README.md                              # 文档总索引
│   ├── product/                               # 主工作台产品形态与 UI 定稿图
│   └── eval/
│       ├── eval-and-observability-plan.md     # 本规划文档（含最终 UI 定稿图）
│       ├── eval-ui-demo.html                  # /eval 三视图单文件交互参考 Demo
│       └── assets/                            # 评测中心最终确认版 UI 概念图
├── eval/
│   └── README.md                        # 模块说明与后续示例题库存放目录（已预留）
├── internal/
│   ├── llm/                             # [M1] 补齐 OpenAI/Ollama 真实 Token 与 TTFT 解析
│   ├── db/                              # [M1/M2] traces / eval_* 表与仓储
│   ├── agent/                           # [M1] 记录单次执行 5 步 Span 耗时与幻觉拦截数
│   ├── eval/                            # [M2] 双层评测引擎（FTS5 检索 + Agent E2E + AI 自动出题）
│   └── server/                          # [M1/M2] /api/traces、/api/eval/* 接口与 SSE 进度流
└── web/src/
    ├── components/TraceWaterfall.tsx    # [M1] 复用于 Ask 卡片与 Traces 详情的 5 步瀑布条
    └── pages/EvalPage.tsx               # [M2] /eval 评测大屏、调用追踪与题库管理三合一视图
```

---

## 5. 分阶段落地路线

| 阶段 | 交付内容 | 直观验收效果 |
| :--- | :--- | :--- |
| **M1：真实 Token + 追踪底座 + 瀑布条** | 补齐 LLM 真实 Token/TTFT；SQLite `traces` 表；`Ask` 折叠条升级为 5 步瀑布条；`/eval` 先上线「调用追踪（Traces）」列表 | 每次问答点开顶部徽章立刻看见 5 步瀑布耗时与真实 Token；进入 `/eval` 可回溯所有历史调用明细 |
| **M2：题库 + 双层评测 + 对比大屏** | 题库 CRUD + 一键 AI 自动出题；Layer 1 FTS5 评测 + Layer 2 Agent 评测（SSE 实时进度）；`/eval` 上线「评测大屏」与双模型横向对比 | 在前端 3 次点击就能给 AI Agent 6 篇库生成题库、选 2 个模型开跑、可视化看通过率/召回率/拒答率与错题归因 |
| **M3：错题反哺闭环 + 稳定性压测** | `Ask` 回答增加 👍/👎 与「一键转成评测题」；支持 `pass^k` 多次稳定性测试；预留标准 JSON/OTLP 导出 | 日常提问踩坑 1 秒变回归用例，越用越准 |
