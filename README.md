# PayaBase（Go 极简版）

轻量、单二进制、零外部依赖的个人 AI 知识库助手——告别重型容器与切片黑盒，通过 **SQLite FTS5 中文全文检索 + 无向量 Agentic 原文翻阅** 实现秒级入库与精准可核验问答。

## 核心特点

- **极低资源占用**：单 Go 进程（纯 Go 无 CGO），常驻内存约 30~60 MB，无需 PostgreSQL / Redis / MinIO / Docling / PyTorch 容器
- **上传即搜**：纯 Go 解析 Markdown / TXT / DOCX（含标题与表格）/ PDF，按自然章节建索引，毫秒~秒级完成入库
- **无向量 Agentic 检索**：轻量目录摘要 + SQLite FTS5 中英文 BM25 检索 + 按需读取完整章节 + 小库 Fast Path 全量直注
- **多模型自由切换**：支持任意 OpenAI 兼容接口（DeepSeek / OpenAI / GLM 等）与本地 Ollama 自动发现，自定义 API Key 采用 AES-256-GCM 加密存库

## 快速开始

```bash
# 运行测试
make test

# 启动服务（默认监听 http://127.0.0.1:8080）
make dev

# 编译单二进制（CGO_ENABLED=0）
make build
./bin/payabase
```

健康检查：`curl http://127.0.0.1:8080/health`
