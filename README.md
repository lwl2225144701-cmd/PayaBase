# PayaBase（Go 极简重构版）

轻量、单二进制、零外部依赖的个人 AI 知识库助手——告别重型容器与切片黑盒，通过 **SQLite FTS5 中文全文检索 + 无向量 Agentic 原文翻阅** 实现秒级入库与精准可核验问答。

## 核心特点

- **极低资源占用**：单 Go 二进制内嵌前端 UI（零 CGO），启动即用，常驻内存约 **15~40 MB**，无需 PostgreSQL / Redis / MinIO / Docling / PyTorch 容器
- **上传即搜**：纯 Go 解析 Markdown / TXT / DOCX（含标题与 GFM 表格）/ PDF，按自然章节建索引，毫秒级完成入库
- **无向量 Agentic 检索**：轻量目录摘要 + SQLite FTS5 中英文 BM25 检索 + 4 个精准读原文工具 + `< 8000` 字小库 Fast Path 全量直注 + 100% 可核验 `[Sn]` 引用抽屉
- **多模型自由切换**：内置 DeepSeek / OpenAI / GLM / 通义千问 / SiliconFlow / 本地 Ollama 预设与自动发现，API Key 使用 AES-256-GCM 加密保存

## 快速开始

### 一键编译并运行（单二进制含完整前后端）

```bash
cd web && npm install && cd ..
make build
./bin/payabase
```

打开浏览器访问：**http://127.0.0.1:8080**

### 开发态联调

```bash
# 终端 A：Go 后端 (:8080)
make dev-api

# 终端 B：Vite 前端 (:5173，自动代理 /api 到 :8080)
make dev-web
```

### 运行测试

```bash
make test
```

### Docker 单容器部署（~25 MB 镜像）

```bash
docker build -t payabase:v2 .
docker run -d -p 8080:8080 -v payabase_data:/data \
  -e PAYABASE_ACCESS_TOKEN=your-secret-token \
  payabase:v2
```
