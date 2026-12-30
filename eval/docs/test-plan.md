# eval 测试与验收计划

## 测试分层

1. **单元测试**：Token/TTFT 解析、Trace/Span 计算、引用统计、Token 未上报兼容
2. **存储测试**：Trace 写入、查询、过滤、保留上限、删除级联
3. **接口测试**：`/api/traces` 接口、访问口令校验、Ask/成品链路关联
4. **流程测试**：Ask、4 种成品生成后都有可用 Trace
5. **页面验收**：`/eval` 截图式列表、详情、证据与引用核验卡、Ask 折叠条；正常/无数据/加载失败状态
6. **真实模型对比（可选/人工）**：OpenAI 兼容服务和 Ollama 各跑一次，确认真实用量上报与未上报提示

## 必测用例

- [ ] 一次 Fast Path 问答生成一条完整 Trace
- [ ] 一次工具路径问答生成一条完整 Trace，5 步耗时合理
- [ ] 生成一次成品生成一条类型为 deliverable 的 Trace
- [ ] 未返回 usage 的模型不会让界面或接口报错，标记为“未上报”
- [ ] 没有编造引用时 hallucinated_count=0
- [ ] 回答中出现未注册标记时被过滤并计数
- [ ] 刷新页面后历史消息仍能关联 Trace
- [ ] 开启 PAYABASE_ACCESS_TOKEN 后 `/api/traces` 需要令牌
- [ ] 不存在的 trace_id 返回 404
- [ ] Trace 达到保留上限后旧记录按策略清理

## 验收前必须运行

```bat
cd /d D:\luoke\payabase-upstream
D:\luoke\.tools\go\bin\go.exe test ./... -count=1
D:\luoke\.tools\go\bin\go.exe vet ./...
```

## M1 执行结果（2026-12-29）

- 自动测试：`eval/trace`（存取/筛选/分页/保留上限/HTTP）、`internal/llm`（真实 Token、TTFT、Ollama、`stream_options` 400 回退）、`internal/agent`（Fast Path Ask、工具路径 5 步、失败记录）、`internal/server`（访问口令）全部通过。
- 全量检查：`go test ./... -count=1` 与 `go vet ./...` 通过；`npm run build` 通过。
- 接口/页面：问答与成品生成均产生记录；无头浏览器验证 `/eval` 的 Workspace/知识库筛选、Recent Calls、细条式 5 步耗时条、证据卡、引用核验卡和 Ask 折叠条；搜索过滤生效；页面没有 progressbar。
- 旧表迁移：已有 traces 表自动补 `citations_json`/`evidence_json` 并通过读写测试。
- 详细结果与截图见 [m1-trace.md](m1-trace.md) 的“验证记录”和 `eval/testdata/screenshots/`。
