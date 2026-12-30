# PayaBase 文档索引

按功能模块归类存放设计规划、最终定稿 UI 原型图与交互样式模版。

## 1. 主工作台与产品形态（`docs/product/`）
- [product-redesign.md](./product/product-redesign.md)：PayaBase 轻量化知识工作台最终定稿规范（陶瓷雪白 + 深海宝石蓝釉面视觉令牌、精密原生字体栈、三段式滚动架构与 `[Sn]` 侧翼核查交互）
- [workspace-ui-demo.html](./product/workspace-ui-demo.html)：主工作台最终定稿样式模版（浏览器直接打开即可对照像素级光影、字体、欢迎态/对话态与 `[S1]–[S3]` 浮窗交互）
- `product/assets/`：最终定稿 UI 效果图
  - [payabase-ui-welcome.jpg](./product/assets/payabase-ui-welcome.jpg)（欢迎态 · 居中输入舱与交付物快捷卡）
  - [payabase-ui-chat.jpg](./product/assets/payabase-ui-chat.jpg)（对话态 · 无框正文与右侧 `[S2]` 原文核查浮窗）
  - [payabase-ui-concept.jpg](./product/assets/payabase-ui-concept.jpg)（冲突对比矩阵参考原型）

## 2. 原生追踪与评测平台（`docs/eval/`）
- [eval-and-observability-plan.md](./eval/eval-and-observability-plan.md)：纯 Go + SQLite 原生追踪与评测中心（`/eval`）架构、数据模型、UI 规范与 M1–M3 落地路线
- [eval-ui-demo.html](./eval/eval-ui-demo.html)：`/eval` 三视图单文件交互参考 Demo（浏览器直接打开即可体验）
- `eval/assets/`：最终确认版 UI 概念图
  - [payabase-eval-benchmarks.jpg](./eval/assets/payabase-eval-benchmarks.jpg)（评测大屏 · 默认单模型视图）
  - [payabase-eval-traces.jpg](./eval/assets/payabase-eval-traces.jpg)（调用追踪与 5 步瀑布条）
  - [payabase-eval-datasets.jpg](./eval/assets/payabase-eval-datasets.jpg)（题库管理与一键 AI 出题）
