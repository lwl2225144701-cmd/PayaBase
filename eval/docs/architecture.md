# eval 目录边界与接入设计

## 定位

`eval/` 是后续评测、追踪和质量完善功能的唯一落点，功能主体不再新建到 `internal/eval` 或 `web/src/pages` 等位置；前端只允许一行的路由薄入口。

## 目录规划

```text
eval/
├── trace/                  # M1：Trace 定义、采集、SQLite 存取、查询
├── web/                    # eval 调用记录页与细条式 5 步耗时条
├── bench/                  # M2：检索评测、Agent 评测、题库
├── testdata/               # 示例题库、评测样本、导出结果
└── docs/                   # 设计、接口、验收、测试记录
```

具体文件在开工前补充到各自阶段文档；不要为占位建立大而空的代码目录。

## 主程序接入原则

功能主体（表结构、存取、评测逻辑、接口处理器）放在 `eval/` 下。主程序只保留最小接入：

| 接入位置 | 允许的最小改动 | 说明 |
|---|---|---|
| 数据库初始化 | 调用 `eval` 提供的建表函数或加载其 schema | 不在主 schema 里堆评测业务表 |
| 启动/路由注册 | 调用 `eval` 提供的一个注册入口 | 评测接口不散落注册在旧 handler 中 |
| LLM 调用结果 | 暴露或回传 Token/TTFT/耗时 | 统计口径由 `eval/trace` 统一定义 |
| Agent/成品流程 | 在开始、结束处发必要事件 | 不让主业务依赖评测模块才能运行 |
| 前端入口 | 仅挂 `/eval` 页面与现有工作台的一个入口 | 新页面代码放 `eval/` 下对应前端目录 |

## 硬约束

- 不引入 Python、Docker、Redis、ClickHouse、MinIO 等新依赖。
- 复用现有 SQLite 数据库、单 Go 二进制和前端构建流程。
- 评测数据仍走现有 `PAYABASE_ACCESS_TOKEN` 认证（启用时）。
- 新增依赖前先在阶段文档里写清原因和替代方案。

## 已确定的 M1 接入方式

- 前端：页面和组件放在 `eval/web/`；`web/src/pages/EvalPage.tsx` 只做一行薄入口；Vite/Tailwind/TypeScript 配置允许读取 `eval/web`。
- 后端：Trace 类型、表结构、仓储和 HTTP 处理器放 `eval/trace/`；`internal/db` 在启动时调用 `trace.EnsureSchema` 并暴露 `RawDB()`，`internal/server` 注册两个查询路由，`internal/llm`/`internal/agent` 返回并记录统计指标。
- Trace 保留最近 1000 条，插入后清理更老记录；不新增配置项。
