# PayaBase 文档索引

按功能模块归类存放设计规划、最终定稿 UI 原型图与交互样式模版。

## 1. 主工作台与产品形态（`docs/product/`）
- [product-redesign.md](./product/product-redesign.md)：PayaBase 轻量化知识工作台最终定稿规范（陶瓷雪白 + 深海宝石蓝釉面视觉令牌、精密原生字体栈、三段式滚动架构与 `[Sn]` 侧翼核查交互）
- [workspace-ui-demo.html](./product/workspace-ui-demo.html)：主工作台最终定稿样式模版（浏览器直接打开即可对照像素级光影、字体、欢迎态/对话态与 `[S1]–[S3]` 浮窗交互）
- [feishu-connector.md](./product/feishu-connector.md)：内置连接器中心与飞书知识库导入设计方案（复用本机 `lark-cli`、增量同步数据模型、API 路由与前端交互规范）
- [feishu-connector-ui-demo.html](./product/feishu-connector-ui-demo.html)：连接器中心与飞书导入交互原型（支持浅色/深色双主题、3 种连接态切换、知识空间树导入与知识源抽屉联动）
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

## 3. 核心引擎分阶段验收与技术归档（`docs/stages/`）
按核心能力演进分阶段沉淀架构职责、关键踩坑记录、重构摘要与自动化验收基线，统一采用 `stage<N>-<topic>.md` 命名规范：
- [stage1-pdf-parsing.md](./stages/stage1-pdf-parsing.md)：阶段 1 —— 纯 Go 内嵌 WASM PDFium 解析、矢量图裁剪、中文字体渲染、异步队列与原件/对照阅读器归档
- `stage2-fts5-retrieval.md`（预留）：阶段 2 —— SQLite FTS5 分词策略与 BM25 召回验证
- `stage3-agent-citations.md`（预留）：阶段 3 —— Agent 多轮检索问答与 `[Sn]` 引用核查
