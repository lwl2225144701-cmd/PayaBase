# 阶段 1：PDF 解析、矢量图裁剪与阅读器归档

- **归档基线**：Commit `64e01de`（功能落地）+ `6ed9d6c`（模块拆分与冗余清理）
- **核心目标**：以零 CGO、单二进制的纯 Go 内嵌 WASM PDFium 引擎实现跨平台 PDF 文本/版面/图文解析、自适应 VLM 兜底、后台异步队列与前端「原件 / 解析 / 对照」阅读闭环。

---

## 1. 模块架构与解析流水线

### 1.1 模块职责表

| 分层 | 文件 | 行数 | 核心职责 |
| --- | --- | ---: | --- |
| **后端解析层** | `internal/parser/pdfium_engine.go` | 1,052 | WASM PDFium 进程级单例子池（`MaxIdle=1, MaxTotal=2`）、内嵌中文字体覆盖层 `pdfiumFontOverlayFS`、逐页字形/基线/等宽字体提取、嵌入位图导出与跨页去重、150 DPI 整页渲染 |
| | `internal/parser/pdf.go` | 438 | PDF 解析入口（`extractPDFMarkdown*`）、跨页页眉页脚与孤立页码去噪（`denoisePDFPages`）、CJK 标点与断行工具、目录引导行判定（`isPDFTOCLine`） |
| | `internal/parser/pdf_layout.go` | 902 | 视觉行最近邻聚类（`clusterGlyphsIntoVisualRows`）、行级双栏判定与宽表防护（`splitTwoColumnRegions*`）、行内单元格聚合（`buildPDFLines`）、自适应段距标注（`annotateParagraphBreaks`）、图文 Y 坐标穿插（`interleavePDFPageImages`） |
| | `internal/parser/pdf_blocks.go` | 617 | 块级扁平分发器（`assemblePDFBlocks*`）与 4 类消费器：代码块/JSON（`tryConsumePDFCodeBlock`）、左侧标签卡片（`tryConsumePDFLeftLabelBlock`）、大字号折行标题（`tryConsumePDFHeading` / `isLargeFontPDFHeading`）、正文段落（`consumePDFParagraph`） |
| | `internal/parser/pdf_table.go` | 390 | 多列 GFM 表格还原（`tryConsumePDFTable`），兼容居中表头、单列折行续接、2~4 行垂直居中单元格归并及 2 行 KPI 指标卡 |
| | `internal/parser/pdf_vector_figure.go` | 882 | 矢量路径与水平横线收集（`collectPDFiumVectorPaths`）、连通聚类与富图表门槛过滤（`filterVectorFigureClusters`）、按 `pdfCell` 吸收外围标签与刻度（`expandVectorClusterWithOuterLabels`）、边框防越界钳制裁剪（`clampVectorCropBox`）、图框内字形过滤与 `FallbackText` 采集 |
| | `internal/parser/pdf_enhanced.go` | 272 | 自适应路由入口（`extractPDFEnhanced`）、配置规范化（`PDFParserConfig`：`auto` / `builtin` / `vlm`）、毫秒级内置质量探针（`AssessPDFBuiltinQuality`）、本地回环免代理 HTTP 客户端（`newPDFHTTPClient`） |
| | `internal/parser/pdf_vlm.go` | 515 | 统一视觉模型请求封装（`callOpenAIVisionCompletion`）、3 并发 VLM 整页解析（`parsePDFViaVLM`）与最多 12 张图示并发语义补全（`enrichMarkdownWithImageDescriptions`）、无视觉模型时的 `> **图内文字**：` 静默降级（`appendFallbackImageTexts`） |
| | `internal/parser/markdown.go` | 698 | Markdown 语义切节（`sectionizeMarkdown`）、存在语义标题时忽略 `## 第 N 页` 切节、防无正文封面空壳节、超长 GFM 表格跨分片自动续表头（`splitOversizedSection`） |
| **后端调度层** | `internal/server/parse_worker.go` | 473 | 纯 Go 2 并发后台解析协程池（`defaultParseWorkers = 2`）、重启未完成任务自动恢复（`RecoverIncomplete`）、删除竞态取消与孤儿目录清理、阶段化单调进度上报（`progressStagePhase`） |
| | `internal/server/pdf_vision_resolver.go` | 155 | 零配置视觉模型自动发现（`isLikelyVisionModel`、`discoverVisionFallback`、`resolveEffectivePDFParserConfig`），自动关联已保存的视觉/默认模型或本机 Ollama 模型 |
| | `internal/server/kb_handler.go` | 816 | 上传与重解析接口（PDF 返回 `202 Accepted` 入队，非 PDF 同步解析）、原件内联接口（`handleGetDocRaw`）、图片资产 `ETag` + `no-cache` 与 SVG 沙箱 CSP 输出（`handleGetDocAsset`） |
| **前端阅读与进度层** | `web/src/components/SectionReaderDrawer.tsx` | 974 | 抽屉阅读器主容器，支持 PDF `原件 \| 解析 \| 对照` 视图切换、Blob URL 鉴权预览与释放、解析期间自动切回原件并锁定解析/对照 tab、图片 `?v=<ts>` 防缓存与 1s 轮询刷新 |
| | `web/src/components/ReaderOutlineSidebar.tsx` | 46 | 左侧文档目录大纲侧栏组件，按最小标题层级自动缩进 |
| | `web/src/components/ParseProgressPill.tsx` | 40 | 顶栏原位中性圆角进度胶囊（浅/深色高对比文字 + 底部 2.5px 进度条与 ARIA 属性） |
| | `web/src/components/SourcesDrawer.tsx` | 562 | 资料库抽屉，按解析状态展示排队/进度百分比/2px 细进度条与失败重试入口 |
| | `web/src/lib/readerToc.ts` | 136 | 目录提取与页码推算工具（`TocHeading`、`inferPageNoAtLine`、`extractTocHeadings`、`buildReaderTocItems`），优先对齐后端 `doc.outline` 并过滤冗余 `第 N 页` |
| | `web/src/lib/parseProgress.ts` | 127 | 阶段文案到平滑百分比映射（`parseProgressPercent` / `formatParseProgress`：排队 5% → 读取 8% → 解析页面 10~65% → 识图/VLM 65~92% → 入库 96%） |

### 1.2 核心数据流

```text
上传 / 重新解析 (POST /docs | /reparse)
  │  非 PDF：同步解析并直接落库 (201/200)
  │  PDF：原件落盘 + SQLite 写 pending + 入队 (202 Accepted)
  ▼
ParseWorker (2 并发协程池，支持启动恢复与删除取消)
  │  resolveEffectivePDFParserConfig() 自动绑定默认/视觉模型
  ▼
extractPDFEnhanced() -> extractGlyphsWithPDFiumWithProgress()
  │  逐页上报「正在解析第 d/N 页」
  ├─ extractPDFiumTextGlyphs()：基线 Y、字号、isMono 标记
  ├─ extractPDFiumPageImages()：过滤 <48pt/<64px 及扫描全页图，SHA-256 跨页去重
  └─ extractPDFiumVectorFigures()：
       collectPDFiumVectorPaths() -> 聚类/过滤 -> expandVectorClusterWithOuterLabels()
       -> 150 DPI 整页渲染 -> clampVectorCropBox() 裁剪 PNG
  ▼
页面重建与质量评估
  │  filterGlyphsOutsideVectorFigures() 过滤图框字形并留存 FallbackText
  │  -> 视觉行聚类 -> 双栏/宽表判定 -> 块级消费 -> 跨页去噪 -> AssessPDFBuiltinQuality()
  ├─ 电子版清晰：若有图片且已发现视觉模型，3 并发调 VLM 追加「> **图示解析**：」；否则回退「> **图内文字**：」
  └─ 纯扫描/乱码/解码失败：自动升级 parsePDFViaVLM()（最多 MaxPages=12 页，附总页数截断提示）
  ▼
语义切节与原子提交
  │  sectionizeMarkdown()（跨页保持语义章节不断裂、长表续表头）
  │  -> 上报「正在写入索引」-> 先原子替换 _assets 目录（DB 失败自动回滚）-> 提交 ready 与 FTS5 索引
```

---

## 2. 关键设计决策与踩坑记录

### 2.1 WASM PDFium 中文字体渲染
- **踩坑**：`go-pdfium/webassembly` 仅编译 Linux 路径扫描器（`/usr/share/fonts`、`/usr/local/share/fonts`），且默认仅按 Linux GB2312 兜底字体名（如 `WenQuanYi Micro Hei`、`SimSun`、`AR PL UMing CN Light`）查找字体，忽略 macOS 字体名；同时直接将 `/usr/share/fonts` 设为 WASI preopen 根时，PDFium 遍历目录会先对 `..` 执行 `stat`，触发 WASI 越界 `EPERM` 导致整目录扫描中止，未内嵌 `STSong-Light` / `Adobe-GB1` 的中文全部渲染为空白。
- **决策**：将开源文泉驿微米黑 `internal/parser/fonts/wqy-microhei.ttc`（含 `WenQuanYi Micro Hei` 与 `Mono`）通过 `//go:embed` 打入二进制，在 `buildPDFiumFontFSConfig()` 中构造只读虚拟覆盖层 `pdfiumFontOverlayFS` 挂载到 WASM 的 `/usr` 根下，把内嵌字体暴露在 `/usr/share/fonts/cjk`，并按 OS 补充挂载宿主机字体目录（macOS `macos-sys`/`macos-supp`/`macos-lib`、Windows `win`/`win-user`、Linux `host-sys`/`host-local`）。`stat("/usr/share/fonts/..")` 落在 `/usr` preopen 内部，实测即使零宿主机字体也能稳定渲染中文像素。

### 2.2 版面还原与目录一致性
- **基线 Y 对齐与最近邻归行**：放弃 `FPDFText_GetCharBox` 紧墨迹盒中点，优先采用 `FPDFText_GetCharOrigin.Y` 排版基线，并在 `clusterGlyphsIntoVisualRows` 中选最近邻行归队，彻底消除紧行距下 `"` 等高位置标点上飘打断单词的问题。
- **自适应段距与目录引导行防拼接**：`annotateParagraphBreaks` 基于页面正文行距中位数 `typicalLineGap` 判段，句中折行提高换段门槛，解决 1.6~1.8 倍行距中文断词；`pdf.go` 新增 `pdfTOCLeaderLineRe` 与 `isPDFTOCLine`，在 `consumePDFParagraph` 和 `tryConsumePDFHeading` 中遇到目录引导行（如 `2 总体技术架构 ...... 6`、`附录 A …… 15`）立即断开，同时不误拆以数字开头的普通正文折行。
- **双栏与宽表边界**：`splitTwoColumnRegionsWithImages` 改用行级跨中缝检查（跨中缝行 `> 5%` 或 `> 1` 行即否决），且当候选区间内单行 `>= 3` 单元格的行占比 `>= 35%`（且 `>= 4` 行）时判定为多列宽表并跳过双栏切分。
- **结构化块还原**：在 `pdf_blocks.go` 与 `pdf_table.go` 中以平级消费器依次还原 GFM 表格（支持居中表头、折行/垂直居中单元格归并与 KPI 2 行卡）、等宽/JSON 代码块（依据 `FPDFText_GetFontInfo` 标记 `isMono` 并按 `xStart` 还原缩进）、左侧居中标签卡片（`tryConsumePDFLeftLabelBlock`）与折行大字号标题（拒绝多列行，且 `denoisePDFPages` 跳过已提升的 `#` 标题避免误删同名封面主标题）。
- **跨页章节不断裂与目录对齐**：`sectionizeMarkdown` 在文档存在语义标题时，遇到 `## 第 N 页` 不触发切节也不压入标题栈，仅保留在正文供前端渲染分页胶囊和推算原件页码；连续无正文封面标题合并防空壳节；前端 `buildReaderTocItems` 优先对齐后端 `doc.outline` 并过滤冗余页码项，Agent 侧 `topLevelHeadings` 同步剥离历史 `第 N 页 > ` 前缀。

### 2.3 矢量图裁剪与防串行
- **富图表宽松门槛**：`filterVectorFigureClusters` 对普通纯线条簇保持 `>= 6` 路径且 `>= 180×90pt` 严格门槛；对带曲线（`CurveCount >= 2`）或多色填充（`FilledShapeCount >= 3`）的饼图/环形图/紧凑柱状图放宽至 `>= 3` 路径、`>= 110×80pt`，同时排除 GFM 表格区域与纯线框网格。
- **小字号页刻度与外围标签吸收**：代码/表格页正文基准字号可低至 `7.8pt`，`expandVectorClusterWithOuterLabels` 统一取 `effectiveBodyFS = max(bodyFS, 10.0)`、`maxLabelFS = effectiveBodyFS * 1.25`，按单个 `pdfCell` 吸收左右 `40pt` / 上下 `30pt` 邻域内 `<= 24` 字符的非标题非表格短标签（覆盖折线图 Y 轴 `0~5`、多列 X 轴 `100~1200` 与饼图外圈 `External / Docs / API / Collab / DB`），同时拦截 `16~17pt` 章节标题。
- **边框防越界裁剪与正文去重**：`collectPDFiumVectorPaths` 在过滤薄线前先采集水平横线（`w >= 40pt && h <= 3.0pt`），`clampVectorCropBox` 根据上下相邻文本与水平边框精准钳制 `cropTop`/`cropBottom`（避免饼图顶部 `External` 的 padding 渗入上方表格底边框）；`pdfPageImage` 保留吸收后的边界供 `filterGlyphsOutsideVectorFigures` 剔除图内及已吸收标签字形，并把提取文本写入 `FallbackText`，在未配置 VLM 或单图识图失败时自动输出 `> **图内文字**：...` 保证 FTS5 可检索。

### 2.4 原件预览、缓存一致性与异步进度
- **原件内联与对照预览**：新增 `GET /api/kbs/{kb_id}/docs/{doc_id}/raw`（返回 `application/pdf` + `Content-Disposition: inline` + `nosniff`），前端通过携带鉴权头的 Blob URL 渲染原生 `<iframe>`，支持直开 PDF 默认看「原件」、引用锚点 `[Sn]` 跳「解析」并自动定位 `#page=N`、全屏开启「对照」双栏。
- **资产缓存破除与原子替换**：`handleGetDocAsset` 改用强内容 `ETag` + `Cache-Control: no-cache`（支持 `304`），`ParseWorker` 与 `handleReparseDoc` 改为先原子替换 `_assets` 目录（DB 失败自动回滚）再提交 `ready`，前端 `MarkdownView` 对文档图片追加 `?v=<assetVersion>`，杜绝重解析后浏览器展示旧图。
- **多阶段进度与解析态保护**：`progressStagePhase` 按 `read` → `parse_pages` → `caption_images` / `vlm_pages` → `index` 分阶段重置单调保护；重解析期间前端自动切回「原件」视图并锁定「解析 / 对照 / 源码」入口，顶栏原位展示高对比度 `ParseProgressPill`（中性圆角胶囊 + 底部 `2.5px` 进度条，1s 轮询）。

---

## 3. 重构与冗余清理记录

Commit `6ed9d6c` 在严格保持解析行为 100% 不变的前提下完成结构拆分与死代码清理（共 15 个文件，`+1,672 / -2,370`，净减 698 行）：

| 变更项 | 重构前 | 重构后 | 清理与复用内容 |
| --- | ---: | ---: | --- |
| `pdf_layout.go` → + `pdf_blocks.go` | 1,510 | 902 + 617 | 几何排版层与块级消费器解耦，消除单文件膨胀 |
| `pdf_enhanced.go` → + `pdf_vlm.go` | 1,130 | 272 + 515 | 删除废弃 MinerU / Docling HTTP 桥接（`PDFModeMinerU`、`PDFFallbackMinerU`、`parsePDFViaHTTPService`、`extractMarkdownFromServiceJSON`、`externalizeMarkdownImages`、`dataURIImgRe` 及对应废弃单测）；抽取 `callOpenAIVisionCompletion` 统一页面识图与图示理解请求 |
| `pdf_vector_figure.go` | 870 | 882 | 抽离 `collectPDFiumVectorPaths`，主函数清晰呈现 4 步流水线 |
| `pdf_settings_handler.go` → `pdf_vision_resolver.go` | 544 | 155 | 移除已下线的 3 条 `/api/settings/pdf-parser*` 路由与 Handler/配置读写逻辑，仅保留零配置视觉模型自动发现 |
| `SectionReaderDrawer.tsx` → + 3 个前端模块 | 1,133 | 974 + 222 | 抽离 `ParseProgressPill.tsx`（40）、`ReaderOutlineSidebar.tsx`（46）、`readerToc.ts`（136） |

---

## 4. 验收基线与已知边界

### 4.1 自动化测试基线

已于当前基线执行 `go test -v -count=1 ./internal/parser/... ./internal/server/...`，全部通过：

- `payabase/internal/parser`：**37/37 PASS**（含 5 组 `acceptance-samples/` 深度解析校验、`TestPDFUnembeddedSTSongRendersCJKPixels` 双模式像素验证、5 扇区饼图与折线图坐标刻度吸收、小字号页刻度过滤、表格底边框裁剪钳制、目录引导行断行等）
- `payabase/internal/server`：**14/14 PASS**（含 6 组 `acceptance-samples/` 端到端 HTTP 验收、异步 `202 -> ready` 生命周期、损坏 PDF 失败重试、解析中途删除零残留、重启恢复与 panic 防护、多阶段进度切换、`/raw` 原件内联预览及视觉模型自动发现）

### 4.2 当前已知边界

1. **复杂不规则跨页合并单元格**：纯几何表格还原主要覆盖规则多列、居中表头、单列折行与 2~4 行垂直居中单元格；遇到跨页且存在多层嵌套 `rowspan/colspan` 的复杂财务/工程报表时，仍可能出现列错位，需在必要时依赖 VLM 模式兜底。
2. **纯扫描件与图示语义依赖模型能力**：纯扫描 PDF 的整页识别与电子版图示的 `> **图示解析**：` 均自动复用当前配置的默认/视觉模型；若未配置模型或所选模型不支持多模态识图，纯扫描 PDF 将返回明确的中文配置提示，电子版矢量图则静默降级为 `> **图内文字**：` 保留可检索文本。
3. **VLM 整页解析页数上限与耗时**：为避免超长扫描文档耗时过长，`PDFParserConfig.MaxPages` 默认上限为 `12` 页（最大 `40` 页），超限页会在末尾标注真实总页数提示；图示理解默认最多并发处理前 `12` 张有效图片（`vlmMaxEnrichImages = 12`，`vlmMaxConcurrency = 3`）。
4. **矢量图启发式边界**：极少路径（`< 3` 条）的简单几何示意图或与多列数据表格高度重叠的装饰框默认不触发裁剪，以防止把正文表格误裁为图片。

### 4.3 后续阶段规划

- **阶段 2**：[stage2-fts5-retrieval.md](./stage2-fts5-retrieval.md)（待建）—— SQLite FTS5 分词策略、查询构造与 BM25 召回验证
- **阶段 3**：[stage3-agent-citations.md](./stage3-agent-citations.md)（待建）—— Agent 多轮检索问答与 `[Sn]` 原文引用核查机制
