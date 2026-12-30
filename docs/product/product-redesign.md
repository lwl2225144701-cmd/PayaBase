# PayaBase 产品形态与视觉重构规范（最终定稿）

> 定位：**按库隔离、以可核验成品与原文溯源为中心的轻量级 AI 知识工作台**
> 底层引擎保持不变：单 Go 二进制（15–40 MB 内存、零外部向量依赖）+ SQLite FTS5 中英文自然章节检索 + Agentic 按行号原文直读（`[Sn]` 精确引用）。
> 交互样式参考模版：[`workspace-ui-demo.html`](./workspace-ui-demo.html)（浏览器直接打开即可对照像素级光影、字体与滚动行为）。

![PayaBase 欢迎态 · 陶瓷雪白与深海宝石蓝](./assets/payabase-ui-welcome.jpg)

![PayaBase 对话态与原文核查浮窗 · 精密原生无衬线](./assets/payabase-ui-chat.jpg)

## 1. 产品形态定位与去同质化原则

市面上多数自托管知识库（Open WebUI、AnythingLLM、Dify、RAGFlow）已高度同质化，几乎都是「常驻左侧边栏 + 文件管理后台 + 空白聊天室 + 挤压视线的右侧抽屉」。PayaBase 保留**按知识库隔离**（`knowledge_bases` / `/api/kbs`）以适配个人专题与企业部门隔离，但彻底重构交互外壳：

| 维度 | 传统知识库后台 | PayaBase 最终定稿形态 |
| :--- | :--- | :--- |
| 页面骨架 | 多页面跳转 / 常驻左树右栏 | 单页 `WorkspacePage` + 三段式锁定视口 |
| 顶栏收纳 | 独立资料管理页 + 满屏边框按钮 | 去边框幽灵顶栏（库切换 + `N 篇资料` 抽屉 + `+ 导入`） |
| 欢迎态心智 | 6 个截断 `.md` 文件框 / 空白聊天框 | **无外框套娃**：标题 + 居中悬浮输入舱 + 2 张就绪交付物卡 + 3 条自然语言提问 |
| 模式切换 | 左对齐全宽下划线后台 Tab | 居中 macOS 内凹轨道 + 陶瓷浮起 5 模式胶囊（`问答 / 一页综述 / 规则速查 / 冲突对比 / 核查闪卡`） |
| 溯源方式 | 弹出挤占正文的右侧固定抽屉 | 点击 `[Sn]` 后在右侧留白区浮出**玻璃陶瓷原文核查卡**（不挤压中间阅读列） |

## 2. 视觉与材质规范（Apple / Stripe 陶瓷雪白 + 深海宝石釉面）

> **核心避坑（严禁回退）**：禁止使用高饱和电光蓝（如 `#4D6BFE`）、禁止使用大面积浅绿/浅蓝马卡龙色块卡片、禁止在欢迎页做“白框套白框”的嵌套容器、禁止给顶栏次级按钮加矩形边框。

### 2.1 色彩令牌（CSS Custom Properties）

| 用途 | Token / 色值 | 说明 |
| :--- | :--- | :--- |
| 陶瓷微渐变画布 | `radial-gradient(ellipse 85% 55% at 50% 0%, #F1F5FC 0%, #F7F9FC 38%, #FFFFFF 100%)` | 边缘极轻珠光冷白向阅读核心纯白过渡，自然托起浮层卡片 |
| 纯白陶瓷浮层 | `rgba(255, 255, 255, 0.96)` + `backdrop-filter: blur(20px)` | 用于输入舱、原文核查浮窗、交付物快捷卡 |
| 原文卡顶栏分区 | `#F7F9FD` | 区分文件名/行号与正文摘录 |
| 用户提问气泡 | `#F1F5FA` + `1px solid rgba(15, 23, 42, 0.06)` | 轻灰右对齐气泡，避免高饱和蓝气泡抢戏 |
| 内凹切换轨道 | `rgba(235, 240, 247, 0.85)` + `inset 0 1px 2px rgba(15, 23, 42, 0.065)` | macOS Sequoia 原生内凹槽质感 |
| 主文字 / 正文 / 辅助 | `#0F172A` / `#1E293B` / `#64748B` / `#94A3B8` | 正文避免纯黑 `#000000`，降低长文阅读疲劳 |
| 精细描边 | 卡片 `#DCE3EE` · 输入舱 `#D8E1EE` · 分割线 `rgba(15, 23, 42, 0.06)` | 极细冷银描边 |
| 深海宝石蓝釉面（主强调） | `linear-gradient(180deg, #284CB0 0%, #162B66 100%)` | 仅用于 Logo、发送圆钮、激活态 `[Sn]` 徽章 |
| 宝石蓝文字/左竖线 | `#1E3A8A` | `查看完整章节 →` 与原文高亮句左侧 `2.5px` 竖线 |
| 原文摘录高亮底 | `linear-gradient(90deg, rgba(235,243,255,0.92), rgba(241,246,255,0.55))` | 极淡冰蓝洗色，配合左侧 `2.5px solid #1E3A8A` |
| 就绪状态点 | `#10B981`（`6px` 圆点） | 仅用于 `冲突对比` 就绪提示与模型在线指示，严禁铺成大色块 |

### 2.2 物理微光影细节（质感来源）
- **宝石釉面按钮（`.sapphire-enamel`）**：纵向微渐变 `#284CB0 → #162B66`，叠加顶部内高光 `inset 0 1px 0 rgba(255,255,255,0.28)` 与柔和宝石蓝阴影 `0 3px 10px rgba(22,43,102,0.24)`。
- **陶瓷卡片三层阴影（`.ceramic-card`）**：`inset 0 1px 0 rgba(255,255,255,0.95), 0 1px 2px rgba(15,23,42,0.03), 0 8px 24px rgba(15,23,42,0.05), 0 20px 44px rgba(30,58,138,0.035)`。
- **悬浮输入舱光环（`.input-capsule`）**：外围叠加极淡 `0 0 0 4px rgba(30,58,138,0.028)` 环圈，聚焦时平滑过渡到 `rgba(30,58,138,0.06)`。

### 2.3 字体排版规范（方案 1 · 精密原生流）
兼顾 Go 单二进制极小体积与 Retina 屏精密阅读质感，采用「轻量英数/等宽 + 系统原生中文」字体栈：

- **UI 与正文无衬线（`--font-sans`）**：
  `"Inter", -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif`
  - 启用 OpenType 精密特性：`font-feature-settings: "cv02", "cv03", "cv04", "cv11"; font-variant-numeric: tabular-nums;`
  - 仅按需内嵌轻量化英数 `Inter` `.woff2`（或不打包直接走系统 `SF Pro`），绝不打包 10MB+ 全量中文字体。
- **技术等宽字体（`--font-mono`）**：
  `"JetBrains Mono", "SF Mono", ui-monospace, SFMono-Regular, Menlo, monospace`
  - 专用于 `[S1]`/`[S2]` 引用角标、`L48–L62` 行号、`14ms` 检索耗时、模型标识 `opengo` 与 FTS5 追踪明细。
- **字号与字重层级**：
  - 欢迎态大标题：`26px–30px`，`font-weight: 600`（禁用 700 粗黑），`letter-spacing: -0.022em`
  - 正文阅读区：`14.5px`，`line-height: 1.78`，`color: #1E293B`
  - 顶栏 / 模式胶囊：`13px`，`font-weight: 500`
  - 原文浮窗摘录：`13.5px`，`line-height: 1.75`

## 3. 布局骨架、交互状态与滚动架构

### 3.1 三段式锁定视口（严禁整页 `window` 滚动）
最外层容器锁死 `h-screen flex flex-col overflow-hidden`，按三段职责独立控制滚动：

1. **顶部固定栏（`52px`，`shrink-0`）**：磨砂玻璃 `rgba(248,250,253,0.82)` + `1px` 极细底线。所有次级入口（知识库下拉、`6 篇资料`、`+ 导入`、`opengo`）均为无边框幽灵按钮（Hover 时仅现 `rgba(15,23,42,0.045)` 淡灰底）。
2. **居中模式胶囊栏（`52px`，`shrink-0` 吸顶）**：居中放置 5 模式内凹轨道，右侧对齐无边框 `历史 (3) ⌄` 与 `+ 新对话`（单行 `whitespace-nowrap`，禁止换行）。默认无底边线；当中间内容区 `scrollTop > 8` 时，动态叠加 `bg-[#F8FAFD]/85 backdrop-blur-md border-b border-slate-200/70`。
3. **中间主视口（`flex-1 overflow-y-auto`）**：全页唯一可滚动层。
   - **问答欢迎态**：`max-w-[680px]` 垂直居中于视觉中心；窗口较矮时可在中间层独立滚动，不挤出输入框。
   - **问答对话态**：三列留白栅格 `lg:grid-cols-[1fr_minmax(0,660px)_1fr]`，正文区底部预留 `pb-36` 安全留白；底部输入舱使用 `absolute bottom-0` 悬浮贴底，上方覆盖 `28px` 高 `linear-gradient(to top, rgba(255,255,255,0.98) 55%, transparent)` 渐隐遮罩，滚动内容自然淡出。
   - **交付物态（一页综述 / 规则速查 / 冲突对比 / 核查闪卡）**：收起底部大输入框以释放 `110px+` 纵向阅读空间，长表头 `thead` 设 `sticky top-0` 吸顶。

### 3.2 欢迎态 → 对话态状态流转
- **欢迎态（无框中枢）**：
  1. 顶部极简等宽状态行：`SQLite FTS5 · 6 篇资料 · 40 章节 · 1.4 万字就绪`
  2. 知识库主标题：`AI Agent 架构与工程专题 (2026)`
  3. 视觉重心：**悬浮输入舱**（内置 `@ 全部 6 篇 ⌄` 范围选择 + 右下角宝石蓝釉面发送圆钮）
  4. 两张并排纯白陶瓷交付物卡：`冲突对比`（含 6px 绿点提示已发现差异）与 `一页综述`
  5. 三条极细分割线分隔的自然语言引导问（禁止把原始 `.md` 文件名直接拼进提问）
- **对话态（无框正文 + 右侧留白浮窗）**：
  1. AI 回答直接渲染在陶瓷画布上（不套白卡片），顶部一行可折叠 FTS5 检索追踪条（如 `已完成 FTS5 检索 · 精读 2 篇文档 3 个章节 · 14ms ⌄`）。
  2. 点击任意内联 `[Sn]` 标签后，该标签切换为宝石蓝釉面实心高亮，右侧留白区就地浮出（`lg:sticky lg:top-2`）**玻璃陶瓷原文核查卡**，展示文件名、等宽行号标签（`L48–L62`）、章节标题、左侧 2.5px 宝石蓝竖线高亮原句，以及 `查看完整章节 →` 入口。

## 4. 与现有 PayaBase 代码的落地映射

| 模块 | 对应代码位置 | 落地改动要点 |
| :--- | :--- | :--- |
| 视觉令牌与字体栈 | `web/src/index.css`、`web/src/lib/theme.tsx` | 落地陶瓷画布渐变、宝石蓝釉面 `.sapphire-enamel`、内凹轨道 `.recessed-track`、三层卡片阴影与精密原生字体栈 |
| 主工作台骨架与滚动 | `web/src/pages/WorkspacePage.tsx` | 外层锁定 `h-screen flex flex-col overflow-hidden`，去边框顶栏 + 吸顶胶囊栏 + 唯一滚动视口 + 底部渐隐悬浮输入舱 |
| 欢迎态与对话态切换 | `web/src/pages/WorkspacePage.tsx` | 移除 6 个截断文件卡片与外框套娃，改为输入舱居中欢迎态；首条消息发出后平滑切至无框对话流 + 右侧留白 `[Sn]` 浮窗 |
| 5 模式实用成品 | `internal/agent/`、`internal/server/`、`internal/db/schema.sql` | 保留 `问答 / 一页综述 / 规则速查 / 冲突对比 / 核查闪卡` 切换与交付物快照持久化，响应透出 `scoped_docs` 与 FTS5 耗时 |

> 附：冲突矩阵交互参考图保留于 [`./assets/payabase-ui-concept.jpg`](./assets/payabase-ui-concept.jpg)，主工作台最新像素级交互模版以 [`./workspace-ui-demo.html`](./workspace-ui-demo.html) 为准。
