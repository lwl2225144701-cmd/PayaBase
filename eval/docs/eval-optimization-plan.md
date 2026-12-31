# PayaBase 评测平台（`/eval`）优化指导方案

> 状态：**已定稿（待按阶段实施）**
> 适用范围：`eval/bench/`、`eval/trace/`、`eval/web/` 及主工作台轻量接入点
> 原则：保持纯 Go + SQLite 单二进制轻量架构；优先复用现有页面占位与 `docs/eval/eval-ui-demo.html` 已定稿交互，不引入额外外部组件、不做无必要的大改版。

---

## 1. 当前现状与核心缺口

对照 `m1-trace.md` 与 `m2-evaluation.md`，当前 `/eval` 底座已经跑通：
- **M1 调用追踪（已完成）**：真实 Token / TTFT、5 步耗时条、SQLite `traces` 存储、`/eval` Traces 页面均已上线。
- **M2 双层评测（初版已通）**：已支持 `eval_datasets` / `eval_runs` 存储、四张 KPI 卡、单模型 L1+L2 与纯 L1 FTS5 评测、逐题明细展示。

距离在日常迭代和真实业务验收中真正“天天用起来”，核心缺口集中在 4 点：
1. **标准集生产门槛高**：前端 `Import JSON`、`AI Auto-Generate Cases` 仍置灰，目前只能手动调接口写 JSON。
2. **判分过于死板**：`eval/bench/bench.go` 当前仅靠 `strings.Contains` 子串匹配 `required_facts`，同义表达或拆分表述容易被误判 `FAIL`，且不支持仅含「问题 + 标准答案句子」的外部题库。
3. **运行与溯源体验未闭环**：评测跑批仍是同步 HTTP 请求（大题库易超时）；`Open Source →` 尚未接通原文抽屉；`Model B` 双模型对比仍置灰。
4. **缺少日常反哺飞轮**：在主工作台提问踩坑后，无法 1 秒沉淀为回归题库。

---

## 2. 标准答案（Ground Truth）数据契约与三源闭环

### 2.1 标准题结构（复用并轻量扩展 `EvalCase`）

不把标准答案做成难以自动判分的“长篇标准作文”，继续沿用结构化采分点，仅在 `eval/bench/bench.go` 的 `EvalCase` 中新增可选字段 `reference_answer`：

```go
type EvalCase struct {
    ID               string            `json:"id"`
    Code             string            `json:"code"`
    Type             string            `json:"type"`                       // Fact | Cross-Doc | Trap
    Question         string            `json:"question"`
    ExpectedSections []ExpectedSection `json:"expected_sections"`          // 可选：外部题库允许为空
    RequiredFacts    []string          `json:"required_facts"`             // 原子采分点（2~4 个关键数字/术语/结论）
    ReferenceAnswer  string            `json:"reference_answer,omitempty"` // 新增可选：一句话/一段标准参考答案
    ExpectedBehavior string            `json:"expected_behavior"`          // answer | refuse
}
```

同步在 `FactResult` 中增加轻量复核字段，避免改动数据库表结构（直接序列化在现有 `items_json` 中）：

```go
type FactResult struct {
    Text        string `json:"text"`
    Hit         bool   `json:"hit"`
    MatchSource string `json:"match_source,omitempty"` // exact | semantic
    Reason      string `json:"reason,omitempty"`       // 仅语义复核时附一句中文理由
}
```

### 2.2 标准集的三条来源（解决“手里没题库”与“保证客观性”）

1. **外部标准集直接导入（最权威）**：支持 JSON / CSV 导入并提供模板下载；兼容只有「问题 + 参考答案」而没有 `expected_sections` 的业务题库，同时支持在界面上单题增删改。
2. **AI 基于真实章节起草 + 人工审核定稿（冷启动最快）**：从选定知识库的 `doc_sections` 表随机/按文档抽样真实章节原文，让当前默认模型起草 Fact / Cross-Doc / Trap 题目草稿；**`expected_sections`（`doc_title` + `section_no`）由 Go 后端直接填入数据库真实值，严禁 AI 编造章节号**；前端展示草稿勾选列表，人工 2 分钟删改确认后正式入库为标准集。
3. **日常 Traces 错题反哺（长期最值钱）**：平时在主工作台提问遇到好题或翻车题，从 Traces 一键转成 `EvalCase`（自动预填 `question` 与命中的 `expected_sections`），人工补 1～2 个采分点或标为 `refuse` 即可追加进题库。

---

## 3. 分阶段优化路线（按性价比排序）

### Phase 1：点亮 M2 核心闭环（零新 UI 定制，最高优先级）

> 目标：让标准集能轻松建起来、跑大题库不卡死、判分不误杀、看错题能直接跳原文。

1. **导入标准集与在线编辑**
   - 后端复用 `POST /api/eval/datasets`，补齐 `DELETE /api/eval/datasets/{dataset_id}`。
   - 前端 `eval/web/DatasetsView.tsx` 点亮 `Import JSON`（兼容 JSON / CSV 上传 + 提供标准模板下载），并支持新建/编辑/删除单条 `EvalCase`。
2. **AI 自动起草标准集（人工审核后保存）**
   - 后端 `eval/bench/http.go` 新增 `POST /api/eval/datasets/generate`：
     - 入参：`{ kb_id, count (默认 10), include_trap (默认 true), model_id (可选，默认当前模型) }`；
     - 逻辑：读取 `doc_sections` 真实章节切片 → 生成草稿 `[]EvalCase`（后端强制绑定真实 `doc_title`/`section_no`）→ **仅返回预览草稿不直接落库**；
   - 前端 `DatasetsView.tsx` 点亮 `AI Auto-Generate Cases`，弹窗展示草稿供勾选/微调后调用 `POST /api/eval/datasets` 正式保存。
3. **两级判分引擎（规则快判 + 失败题轻量语义复核）**
   - 改造 `eval/bench/bench.go` 的 `EvaluateCase`：
     - **第一级（0 Token 快判）**：Trap 题走拒答校验 + 无编造引用；Answer 题先用现有 `strings.Contains` 匹配 `required_facts` + 引用校验。
     - **第二级（语义复核兜底）**：仅在 `full` 模式且第一级存在未命中 `fact`（或仅有 `reference_answer` 且 `required_facts` 为空）时，调用一次轻量裁判 Prompt 判断语义是否覆盖，返回 `{ hit, reason }` 并写入 `FactResult`。
     - 失败降级：若裁判调用异常，回退第一级规则结果，不中断整批评测。
4. **后台异步跑批 + 实时进度**
   - `POST /api/eval/runs` 改为立即创建 `status = "running"` 记录并推入后台 goroutine 顺序执行，立即返回 `202 Accepted`（含 `run_id`、`total_n`、`completed_n`）。
   - 前端 `BenchmarksView.tsx` 在存在 `running` 记录时每 1.5 秒轮询 `GET /api/eval/runs/{run_id}` 刷新进度条与已完成用例，结束后自动停止轮询。
5. **接通 `Open Source →` 原文溯源**
   - 在 `BenchmarksView.tsx` 中点亮 `Open Source →`，直接复用主工作台现成的 `SectionReaderDrawer`，点击后滑出对应文档与章节高亮原文。

### Phase 2：上线「双模型 / 双版本横向 PK」

> 目标：支撑模型选型（如 DeepSeek vs Qwen vs Ollama）与改代码/改 Prompt 后的回归对比。

1. **后端对比支持**
   - `POST /api/eval/runs` 兼容接收可选 `compare_model_id`（或在 `BenchmarksView` 中直接选取同一 `dataset_id` 下的任意两次历史 `Run` 进行横向对比——后者零重复算力，既能比不同模型，也能比同一模型的改版前后）。
2. **前端双栏对比视图（复用既有 Demo）**
   - 点亮 `NewEvalRunModal.tsx` 中的 `Model B` 与顶栏 `Compare Model` 开关；
   - 样式直接复用 `docs/eval/eval-ui-demo.html` 已定稿的双模型对比布局，并在题单增加筛选标签：**新增通过（Fixed）** 与 **退化失败（Regressed）**，一眼看清改版净收益。

### Phase 3：M3 错题反哺飞轮与稳定性测试

> 目标：把真实业务提问沉淀为活题库，逐步替代虚构题。

1. **主工作台极简反馈**：在 `Ask` 回答底部增加极简 `👍 / 👎` 图标，写入 `traces.feedback`（不加任何弹窗打扰）。
2. **Traces 一键转评测题**：在 `eval/web/EvalPage.tsx`（Traces 详情右上角）增加 `+ 转成评测题` 按钮，点击复用 `EvalCase` 编辑表单，自动预填 `question` 与本次有效 `citations` 对应的 `expected_sections`，人工补充 `required_facts` 或切为 `refuse` 后追加到对应 `eval_datasets`。
3. **稳定性压测（`pass^k`）**：在新建评测弹窗的高级选项中支持设置重复次数 `k`（默认 1，可选 3），汇总 `pass@k` 与 `pass^k` 波动指标。

### Phase 4（可选进阶）：纳入 L0 文档解析质量评测

> 目标：在需要持续演进解析器（如新增 PPT/Excel 或复杂 PDF 规则）时，把解析验收也收进统一大屏。

- 在现有评测层级（`full` / `fts_only`）旁增加可选 `parse_only`（L0）；
- 针对固定样本目录输出：字符提取完整度、中文标点异常率、长表表头保留率、`<w:del>` 零残留与单文件解析耗时。

---

## 4. 评测结果归因决策矩阵（跑完之后怎么改项目）

| 指标现象 | 根因定位 | 优先排查与优化方向 |
| :--- | :--- | :--- |
| **`FTS5 HitRate@5` 低** | 检索层 / 解析层未找对章节 | 检查文档解析是否丢字/乱标题、检查 `internal/db/tokenizer.go` 分词与 FTS5 查询构造 |
| **`HitRate@5` 高，但 `Fact Coverage` 低** | 资料已送进上下文，但模型没答全 | 优化 Agent 系统 Prompt、增大章节读取窗口（`window`），或更换推理能力更强的模型 |
| **`Citation Groundedness` 低（拦截数高）** | 模型编造未注册的 `[Sn]` 编号 | 强化引用格式约束，核查 `internal/agent/` 引用映射与后置校验逻辑 |
| **`Trap` 陷阱题失败** | 知识库无依据时模型强行胡编 | 收紧拒答指令，检查是否在无高分检索结果时误触发了宽松回答 |

---

## 5. UI 改动边界约束

- **Phase 1 ～ Phase 3 不重画 `/eval` 页面骨架**：仅点亮现有已占位的置灰按钮（`Import JSON`、`AI Auto-Generate Cases`、`Open Source →`、`Model B`、`Compare Model`），并复用主工作台现成的 `SectionReaderDrawer` 与 `docs/eval/eval-ui-demo.html` 双栏样式。
- **不污染主设置弹窗**：保持「模型与连接设置」弹窗当前的极简状态，评测裁判默认复用当前已选或默认模型，不新增复杂配置项。

---

## 6. 分阶段验收标准

- **Phase 1 验收**：
  - 能在 `/eval` Datasets 页通过「AI 起草 + 勾选微调」在 1 分钟内为任意知识库建出包含 Fact / Cross-Doc / Trap 的标准集，且期望章节号 100% 对应真实文档章节；
  - 能通过 `Import JSON` 导入外部仅含「问题 + `reference_answer`」的题库并成功运行；
  - 20 题评测异步启动后页面不阻塞，能看到实时进度，完成后点击任意用例 `Open Source →` 可滑出对应章节原文；
  - 同义表达的正确答案经第二级语义复核正确判 `PASS`，并在明细区展示简短复核理由；
  - `go test -count=1 ./...` 与 `cd web && npm run build` 全部通过。
- **Phase 2 验收**：可在 Benchmarks 页并排对比任意两个模型或同模型两次历史 Run，准确标出 Fixed / Regressed 用例。
- **Phase 3 验收**：主工作台点 `👎` 后在 Traces 中可筛出，并能在 2 次点击内转存为对应知识库的回归题。
