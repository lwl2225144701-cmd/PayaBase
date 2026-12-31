# PayaBase 连接器中心与飞书知识库导入设计方案

> 状态：已定稿（原型已确认，待实现）  
> 交互原型：[feishu-connector-ui-demo.html](./feishu-connector-ui-demo.html)（浏览器直接打开即可体验连接器状态切换、飞书知识库浏览/搜索导入、知识源抽屉与 `[Sn]` 原文核查）

## 1. 目标与核心流程

为 PayaBase 新增克制的 **连接器（Connectors）** 能力，首个内置连接器为 **飞书（Feishu）**，复刻用户最自然的知识整理闭环：

1. **连接飞书**：自动检测并复用本机已登录的官方 `lark-cli`，无需手动填写 App ID / App Secret；未登录时一键拉起飞书官方浏览器授权，未安装时提供一键复制的安装命令。
2. **浏览知识库 & 按需导入**：连上后打开「从飞书导入」，左侧直接列出用户的个人飞书知识库（Wiki Spaces），右侧展示文档列表并支持勾选导入；右上角保留搜索框，输入关键词即时跨空间检索飞书文档，清空即回到当前知识库。
3. **统一索引与增量同步**：导入后的飞书文档复用现有 Markdown 解析与 SQLite FTS5 索引管线，与本地上传资料统一参与问答、`[Sn]` 引用核查、冲突对比与一页综述；知识源抽屉支持按 `revision_id` 单篇增量同步，引用核查卡与阅读器支持直达飞书原文。

## 2. 架构选型与边界

| 维度 | 最终方案 | 不采用的方案及原因 |
| :--- | :--- | :--- |
| 连接器架构 | **Go 内置连接器注册表**（`internal/connector/`），首版包含 `飞书`（可用）与 `Notion`（规划中占位） | 不规划语雀；不在单二进制里引入动态插件市场 |
| 飞书鉴权与读取 | **封装本机官方 `lark-cli` 子进程**（复用终端登录态） | 不做手动填写 App ID/Secret 表单；不依赖第三方 OAuth 中转 |
| 导入交互 | **知识库列表优先 + 顶部即时搜索**（`wiki/v2/spaces` + `lark-cli docs +search`） | 不做手动粘贴文档链接导入，不符合真实使用习惯 |
| 问答检索边界 | **仅检索已导入当前知识库的资料**（保持工作台与 FTS5 检索纯粹） | 不在问答输入框增加“实时搜飞书”开关，避免界面臃肿与检索链路复杂化 |
| 同步策略 | **按需导入 + 单篇增量同步**（比对 `revision_id`） | 首版不做后台定时轮询守护进程 |
| 代码边界 | **严禁触碰 `/eval` 相关任何文件** | `eval/`、`docs/eval/`、`internal/server/eval_handler.go` 及评测前端页面保持零改动 |

## 3. 数据模型变更（`internal/db/`）

在 `documents` 表中增量迁移 3 个字段（通过 `PRAGMA table_info(documents)` 幂等 `ALTER TABLE`）：

```sql
ALTER TABLE documents ADD COLUMN source_type TEXT NOT NULL DEFAULT 'upload';
ALTER TABLE documents ADD COLUMN source_uri TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN source_meta_json TEXT NOT NULL DEFAULT '{}';
```

- `source_type`：`'upload'`（本地上传）或 `'feishu'`（飞书导入），后续可扩展 `'notion'`。
- `source_uri`：外部唯一标识（如 `feishu://wiki/<node_token>` 或 `feishu://docx/<document_id>`），用于去重与重复导入时的增量覆盖。
- `source_meta_json`：保存 `space_id`、`space_name`、`node_token`、`obj_token`、`obj_type`、`web_url`、`revision_id`、`synced_at`。

## 4. 后端模块设计

### 4.1 复用 Markdown 解析流水线（`internal/parser/parser.go`）
暴露纯内存入口 `BuildParsedMarkdownDocument(title, rawMarkdown)`，使飞书导入的 Markdown 与本地 `.md` 上传共用同一套标题层级提取、章节切分与行号定位。

### 4.2 连接器包（`internal/connector/`）
1. **`registry.go`**：统一连接器注册表，注册 `feishu`（已实现）与 `notion`（规划中只读占位）。
2. **`feishu_cli.go`**：封装本机 `lark-cli`：
   - 增强扫描常见路径（`/opt/homebrew/bin`、`/usr/local/bin`、`$HOME/.local/bin`、`~/.nvm`、`PATH`）。
   - 检测安装与登录态（`lark-cli auth status`），支持发起授权登录（`lark-cli auth login --recommend`）与退出登录（`lark-cli auth logout`）。
   - 统一通过 `exec.CommandContext` 绑定超时，缺失只读权限（`wiki:wiki:readonly`、`docx:document:readonly`、`drive:drive:readonly`、`search:docs:read`）时返回明确提示。
3. **`feishu_wiki.go`**：
   - **知识空间列表与节点**：拉取用户有权限的飞书知识空间（`wiki/v2/spaces`）与空间下文档节点（`wiki/v2/spaces/{space_id}/nodes`）。
   - **跨空间搜索**：调用 `lark-cli docs +search --query "<q>" --format json`（底层 `POST /open-apis/search/v2/doc_wiki/search`），供导入弹窗右上角搜索框实时过滤。
   - **正文拉取与图片本地化**：调用 `lark-cli docs +fetch --api-version v2 --doc "<token>"` 获取 Markdown 与 `revision_id`，将内嵌图片下载至 `data/files/<kb_id>/<doc_id>/assets/` 并改写本地引用路径。

### 4.3 HTTP API 路由（`internal/server/connector_handler.go`）

| 方法与路径 | 说明 |
| :--- | :--- |
| `GET /api/connectors` | 获取内置连接器列表与实时状态 |
| `GET /api/connectors/feishu/status` | 获取本机 `lark-cli` 安装状态、登录账号与 App ID |
| `POST /api/connectors/feishu/login` | 启动飞书官方浏览器授权流程，返回授权链接与轮询会话 ID |
| `POST /api/connectors/feishu/logout` | 退出当前飞书 CLI 登录态 |
| `GET /api/connectors/feishu/spaces` | 列出当前账号有权限的飞书知识空间 |
| `GET /api/connectors/feishu/spaces/{spaceId}/nodes` | 获取指定知识空间下的文档节点（含是否已导入、是否有更新状态） |
| `GET /api/connectors/feishu/search?q=...` | 调用 `lark-cli docs +search` 跨空间搜索飞书文档 |
| `POST /api/kbs/{kbId}/import/feishu` | 批量导入选中的飞书文档到目标知识库并写入 FTS5 索引 |
| `POST /api/kbs/{kbId}/docs/{docId}/sync` | 对已导入的飞书文档执行单篇增量同步（比对 `revision_id`） |

## 5. 前端 UI 与交互规范

界面视觉与信息密度严格遵循 [feishu-connector-ui-demo.html](./feishu-connector-ui-demo.html)，保持 PayaBase 陶瓷雪白 + 深海宝石蓝（浅色）与哑光炭灰（深色）双主题风格：

1. **顶栏与入口（`WorkspacePage.tsx`）**：
   - 右侧工具区新增 `连接器` 图标按钮（带绿/琥珀/灰状态点）。
   - `+ 导入` 下拉菜单提供「本地文件」与「飞书知识库」两个选项。
   - 首页与对话输入框保持现有纯净形态，不增加额外按钮或开关。
2. **连接器弹窗（`ConnectorsModal.tsx`）**：
   - 左侧仅列 `飞书`（使用青蓝双翼 SVG 图标）与 `Notion`（规划中）。
   - 右侧去除多余页签与说明文案，仅呈现：飞书状态胶囊 + 「从飞书导入」主按钮 + 单张精简状态卡（已连接显示账号/重新检测/退出；未登录显示授权登录及授权链接；未装 CLI 显示可复制安装命令与重新检测）。
3. **从飞书导入弹窗（`FeishuImportModal.tsx`）**：
   - 单视图免 Tab：左侧为「我的飞书知识库」列表，右侧为文档勾选列表（类型标签 + 标题 + 更新时间/字数 + `未导入`/`已同步`/`有更新` 状态），右上角为即时搜索框（输入关键词切换跨空间搜索结果，清空回到当前知识库）。
   - 底部显示已选篇数、`取消` 与 `导入` 主按钮，导入时展示细进度条，完成后自动打开知识源抽屉。
4. **知识源抽屉与引用核查（`SourcesDrawer.tsx`、`CitationPopover.tsx`、`SectionReaderDrawer.tsx`）**：
   - 抽屉顶部采用并排双按钮「上传文件 / 飞书导入」；飞书文档行展示 `FEISHU` 标签、同步时间与单篇 `同步最新` 按钮。
   - 对话右侧 `[Sn]` 核查卡与阅读器在命中飞书文档时，提供 `飞书原文 ↗` 外链跳转。
