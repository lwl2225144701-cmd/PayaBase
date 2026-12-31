# eval — PayaBase 追踪、评测与质量完善

从 M1 开始，**后续评测、追踪和质量完善功能统一放在本目录**。这里既是文档入口，也是后续相关 Go 代码、测试和评测数据的落点。

## 工作规则

- 新功能的设计、接口、数据结构、测试方案先写到 `eval/docs/`，确认后再写代码。
- 新功能的代码放在本目录下（如 `eval/trace/`、`eval/bench/`）；主程序只保留必要的接入点，并在 [architecture.md](docs/architecture.md) 登记。
- 示例题库、导出样本和测试数据放 `eval/testdata/`，不混入正式运行数据。
- `docs/eval/` 下已有规划是输入材料；**本目录 `eval/docs/` 是最新执行依据**，有冲突时以这里为准。

## 文档骨架

| 文档 | 用途 |
|---|---|
| [docs/README.md](docs/README.md) | 文档总索引与阶段状态 |
| [docs/architecture.md](docs/architecture.md) | `eval/` 目录边界、代码结构与主程序接入规则 |
| [docs/m1-trace.md](docs/m1-trace.md) | M1 调用追踪的功能范围和验收标准 |
| [docs/m2-evaluation.md](docs/m2-evaluation.md) | M2 题库、双层评测与双模型对比 |
| [docs/m3-feedback.md](docs/m3-feedback.md) | M3 错题反哺与稳定性测试 |
| [docs/eval-optimization-plan.md](docs/eval-optimization-plan.md) | `/eval` 评测平台演进与优化指导方案（Phase 1–4 实施依据） |
| [docs/test-plan.md](docs/test-plan.md) | 评测模块自己的测试与验收清单 |

## 规划输入

- [原生追踪与评测平台规划](../docs/eval/eval-and-observability-plan.md)
- [交互参考 Demo](../docs/eval/eval-ui-demo.html)
- [主工作台产品重构方案](../docs/product/product-redesign.md)

## 当前进度

| 阶段 | 状态 | 说明 |
|---|---|---|
| 规划与演示 | 已完成 | 规划文档、UI 概念图和交互 Demo 已有 |
| M1 调用追踪 | 已完成 | 真实 Token/TTFT、5 步 Trace、SQLite 存储、`/eval` 调用记录页和问答折叠条已上线并通过验收 |
| M2 双层评测 | 初版已实现（部分） | 已落地 Benchmarks/Datasets、评测运行与指标卡；双模型对比、AI 自动出题、导入 JSON 等仍待补 |
| M3 错题反哺 | 待开始 | 依赖 M2 的题库与评测结果 |

## 目录

```text
eval/
├── README.md
├── docs/          # 设计、接口、验收与测试记录
├── trace/         # M1：Trace 类型、SQLite 存取、HTTP 接口
├── web/           # eval 调用记录页、证据/引用卡与细条式 5 步耗时条
├── bench/         # M2：检索评测、Agent 评测、题库（待建）
├── testdata/      # 示例题库、评测样本、验收截图
└── ...
```

> 状态更新、范围变化和验收结果都直接改本目录文档；没有写进文档的“口头计划”不算已完成。
