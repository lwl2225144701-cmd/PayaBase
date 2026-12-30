# M2：题库、Benchmark 大屏与评测初版

状态：初版已实现（部分能力待补）

## 目标

用固定题库衡量检索和回答质量，并能在 Benchmarks 大屏查看 KPI、用例筛选和归因明细。

## 已实现

- **题库（Datasets）**：SQLite 保存 `eval_datasets`（名称、说明、知识库、题目 JSON）。
  - 题目含：编号、类型（Fact / Cross-Doc / Trap）、问题、期望章节（文档名 + 章节号）、必含事实、期望行为（answer / refuse）。
  - `/eval` 的 Datasets 标签提供题库标签、题型筛选、搜索、题目表格和 Export JSON；AI Auto-Generate Cases 与导入 JSON 仍置灰。
- **评测运行（eval_runs）**：SQLite 保存每次运行的数据集/模型/指标/逐题结果。
  - `POST /api/eval/runs` 依次调用真实 Agent 对每道题作答，并复用该次 Trace 的耗时、Token、证据和引用明细。
  - 运行结果按题目保存：模型回答、引用、证据、期望章节是否召回、必含事实是否命中、问题标签、PASS/FAIL、耗时/Token。
- **判分规则**：
  - answer 题：必含事实全部命中 + 有合法引用 + 无编造引用 => PASS。
  - Trap 题：回答明确拒答 + 无编造引用 => PASS（拒答识别覆盖“无法/没有/未提及/未涉及/不能”等常见表达）。
  - 每个缺失事实、无引用、编造引用、未拒答都会作为 issue 展示。
- **指标卡**：
  - Overall Pass Rate = 通过题数 / 总题数。
  - Citation Groundedness = 有效引用 /（有效引用 + 被过滤的编造引用）；无引用时为 100%。
  - Fact Coverage = 命中的事实点 / 全部事实点（Trap 的“Honest refusal”也算一个事实点）。
  - FTS5 HitRate@5 = 在证据前 5 条内命中的期望章节 / 全部期望章节；没有期望章节时为 100%。
  - FTS ms = 实际执行过 FTS 的 span 平均耗时；P95 为同样本的第 95 百分位。
- **Benchmarks 界面**：Dataset/Run/Model 下拉、Compare Model（置灰）、Run Eval、四张 KPI 卡、`TEST CASES (N)` 列表（All/Failed/Passed/Trap + 搜索）、用例详情（Case 标题、PASS/FAIL、5 步步骤卡、Expected & FTS5 Retrieval、Required Facts Checklist、Model Response、问题标签、引用标签）。`Open Source →` 暂为置灰。
- **新建评测实验弹窗**：点击 Run Eval 不再直接评测，而是先弹出“新建评测实验（Eval Run）”：选择题库、Model A（主测）、Model B（对照 PK，置灰）、评测层级（L1 + L2 全链路 / 仅 L1 FTS5 检索）、取消/开始评测。
- **仅 L1 FTS5 检索**：实际执行 SQLite FTS5 查询和期望章节命中检查，不调用模型、不消耗 Token；最近一次测试 6 题耗时约 0.05s。Model B 双模型对比仍未实现。
- **避免污染 Traces**：评测运行产生的逐题诊断只保存在 `eval_runs`，不再写入全局 `traces` 列表（`RunRequest.SkipTrace`）。
- **步骤条样式**：按最终参考图改为“标签在上、细色条在下”的 5 列布局，只有 LLM 色条按 TTFT/模型耗时比例做局部填充。
- **测试数据**：当前知识库“教职员工”下创建了“教职员工制度回归”题库（6 题），实际运行一次，6/6 通过，生成真实指标与可查看的逐题明细。

## 已知限制 / 待补

- Model B 双模型横向对比、Compare Model、pass^k 稳定性未实现（弹窗中的 Model B 仍置灰）。
- AI Auto-Generate Cases、Import JSON 未实现；当前题库通过 `POST /api/eval/datasets` 写入。
- Open Source 跳转到章节未接回原文抽屉。
- 评测运行为同步请求，没有 SSE 进度条；大批量题库需要更长的请求时间。
- “FTS5 HitRate@5”在 Fast Path 情况下没有真实 FTS 耗时，指标可能为 0ms、命中率偏低，解读时需结合 Fast Path 标记。
- 详细公式与实现记录见本文件；实现入口：`eval/bench/`（Go）、`eval/web/BenchmarksView.tsx`、`DatasetsView.tsx`。

## 验收结果

- `go test ./... -count=1` 全部通过（含 `eval/bench` 判分/指标测试）。
- 浏览器实测：`/eval` 默认进入 Benchmarks，KPI 四卡、TEST CASES 六题、All/Failed/Passed/Trap 筛选可用；切换到 Datasets 显示题库表格；切换到 Traces 保持原有调用记录页。
- 验证截图：`eval/testdata/screenshots/m1-benchmarks.png`、`m1-datasets.png`、`m1-new-eval-run.png`。
