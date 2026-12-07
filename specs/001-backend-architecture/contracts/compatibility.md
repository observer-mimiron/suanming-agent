# 兼容合同与边界

以下是目录迁移时的对照合同，实施前保存固定输入和输出，分别对新旧程序执行。路径相对仓库根目录。

| 消费方与入口 | 保留的行为 | 证据入口 |
|---|---|---|
| 前端聊天 `POST /api/chat` | 接收 `message`、`session_id`。空消息或非法 ID 返回 400，空会话 ID 使用 default。成功响应是 text/event-stream，帧以 event、JSON data 与空行分隔。保留已存在的 thinking、tool_call、component、text、error、done 分支和组件负载。 | `backend/internal/handler/chat.go`、`backend/internal/sse/writer.go`、`web/src/utils/assistantTurn.ts`。 |
| 取消与正常结束 | 写出失败取消本轮上下文，等待会话锁时也响应取消。正常的确定性字段查询按现有用例交付唯一正文与结束事件。模型不可用、执行失败和澄清分别对照原有次序及可见提示。 | TestSSEEventSink_CancelsExecutionAfterWriteFailure、TestHandleChat_RequestCancellationStopsSessionLockWait、TestUnavailableRouterEndsWithVisibleServiceError。 |
| 恢复 `GET /api/session/:sessionID` | 对现有会话返回 session_id、messages 及相应 segments、last_input、execution 投影。缺失会话返回 404，不创建会话。非法 ID 的状态码和格式对照现有测试。调试流水须与会话匹配且已结束，才用于恢复最近一轮展示。 | `backend/internal/handler/session.go`、`session_restore.go`、TestBuildSessionSnapshot_RestoresLatestAssistantSegmentsFromDebugLog。 |
| 健康、静态与调试 | `GET /api/health` 保留状态响应。首页、assets、favicon 与现有 HTTP 中间件配置按原服务行为对照。DebugHTTP 开启才提供 `/api/debug`、`/api/debug/files/:file` 和 `/api/debug/traces/:traceID`。 | `backend/cmd/server/main.go`、`backend/internal/container/container.go`、`backend/internal/handler/debug_trace_test.go`。 |
| 文件与诊断 | 会话、SSE 调试 JSONL、单轮 trace JSON 分别保留既有位置、命名和读写语义。执行与组件投影保留前端使用的 route-decision、run-inspection。OTel 导出失败或关停按已有实现处理。 | `backend/internal/state/store.go`、`backend/internal/tracing/file_collector.go`、`backend/internal/tracing/run_inspection.go`。 |
| 模型、检索与专家 | 保留知识库 GET retrieve/graph 的参数、取消与错误类型，保留模型发送计数/用量、工具名称、参数与结果。保留注册的主辅专家、tool callback、schema 校验、补正次数及题意覆盖检查。 | `backend/internal/mcp/client.go`、`llm/turn_budget.go`、`specialists/runner.go`、`container/container.go`（后三项位于 backend/internal 下）。 |
| 构建与报表 | 服务和 cheap_gate_report 命令路径、启动参数、资源路径、环境变量和默认值保留。报表命令的 input、output、preview 和 JSON 字段对照基线。 | `backend/cmd/cheap_gate_report/main.go`、`Makefile`、`backend/Dockerfile`、`deploy/app/` 与 `eval/runner/checks/`。 |

**比对口径。** 对固定输入核对 HTTP 状态、字段类型与缺省、事件顺序、工具/专家调用次数、资产归属及文件重载结果。随机 ID、时间戳和耗时只比较格式和相互引用。真实模型正文按业务断言评估，记录模型、配置与版本。演练使用脱敏或合成会话。
