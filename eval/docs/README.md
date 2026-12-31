# eval 文档索引

本目录是 `eval/` 功能文档的唯一入口。开始编码前先更新对应设计；完成后更新实现状态和验收记录。

## 阅读顺序

1. [architecture.md](architecture.md)：目录边界、代码布局、接入原则
2. [m1-trace.md](m1-trace.md)：先做 M1，能独立验收
3. [test-plan.md](test-plan.md)：每个阶段怎么测
4. [m2-evaluation.md](m2-evaluation.md)：M1 数据底座完成后再做
5. [m3-feedback.md](m3-feedback.md)：依赖 M2 题库和评测结果
6. [eval-optimization-plan.md](eval-optimization-plan.md)：评测平台演进与优化指导方案（标准答案契约、AI 起草 + 导入、两级判分、异步跑批、双模型 PK 与 M3 闭环）

## 阶段状态

| 阶段 | 文档状态 | 实现状态 |
|---|---|---|
| M1 调用追踪 | 已完成，含实现与验证记录 | 已完成 |
| M2 双层评测 | 初版规格与实现记录 | 初版已实现（部分） |
| M3 错题反哺 | 已列大纲 | 未开始 |

## 文档维护约定

- 每个阶段文档至少包含：目标、范围、不做的事、数据结构、接口、界面、验收标准、未决问题。
- 新代码的目录和接入点先写进 [architecture.md](architecture.md)，避免再散落到主程序各处。
- 每次实现后，在对应阶段文档末尾补“实现记录”和“验证结果”。
- 尚未确认的事项放到“未决问题”，不要写成已经完成的承诺。
