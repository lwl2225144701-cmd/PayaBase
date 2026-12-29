# eval — PayaBase 原生追踪与评测模块

> 完整规划方案见：[docs/eval/eval-and-observability-plan.md](../docs/eval/eval-and-observability-plan.md)（交互参考 Demo：[eval-ui-demo.html](../docs/eval/eval-ui-demo.html)）

## 这个模块是干什么的

这是 PayaBase **完全本地化、零外部容器**的追踪与效果评测模块，全部运行在现有的单 Go 二进制 + SQLite 之上，用来解决三个实际问题：

1. **看清慢在哪、花了多少 Token（全链路追踪）**：把每次 `Ask` 问答和成品生成拆解成 `圈定范围 → FTS5 检索 → 读章节 → 模型推理(Token/TTFT) → 引用校验` 5 步可视化瀑布条。
2. **量化测出准不准（双层评测）**：既能毫秒级零费用测 SQLite FTS5 检索召回，也能驱动真实 Agent 横向 PK 不同模型/Prompt 的引用无幻觉率、事实覆盖率与无依据拒答率。
3. **沉淀回归题库（一键出题 + 错题反哺）**：支持基于当前知识库一键自动生成测试题，也支持把日常提问中发现的答错案例 1 秒加入回归评测集。

## 当前状态

- 仅完成规划文档与目录预留，尚未写入实现代码。
- 后续将存放离线示例题库（JSON）及评测导出样本；核心逻辑按规划分阶段（M1 → M2 → M3）落地到 `internal/` 与前端 `/eval` 页面。
