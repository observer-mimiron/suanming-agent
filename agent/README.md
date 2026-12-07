# 新版 Go 后端

本模块从空目录建立。仓库根目录的 `go.work` 默认选择现行服务 `backend/`。在仓库根运行以下命令，可测试新版并用报表 CLI 处理一份现有的路由命中记录。

```sh
GOWORK=off go -C agent test -count=1 -race ./...
GOWORK=off go -C agent build -o /tmp/cheap_gate_report ./cmd/cheap_gate_report
/tmp/cheap_gate_report -input /path/to/hits.jsonl -output /tmp/cheap-gate-summary.json -preview 5
```

| 目录 | 职责与当前进度 |
|---|---|
| `cmd/` | `cheap_gate_report` 已接入 JSONL 汇总。服务入口 `server/` 预留。 |
| `internal/api/` | 已有聊天 HTTP/SSE 适配草稿，随检查点保留。业务执行器与独立 server 待定。 |
| `internal/application/` | 咨询路由、执行与会话，专家、工具及执行记录。已定义聊天模型、知识查询、会话快照与存储、执行追踪的消费端合同。工具执行器已接入知识检索和目录查询，负责校验参数、重试并记录调用。 |
| `internal/domain/` | 预留咨询归属、公共历法，以及八字、奇门、紫微各自的规则和适配目录。 |
| `internal/infrastructure/` | `modelclient` 提供聊天、向量、请求计数与重试。 `knowledgeclient` 访问知识库。 `sessionstore` 管理会话锁、内存实例和 JSON 文件。 `observability/` 提供路由报表与本地、OTLP 追踪。 |
| `internal/container/` | `RegisterKnowledgeTools` 将两个知识工具注册到同一个工具表，共享知识库 HTTP 客户端。 |
| `internal/config/` | 预留服务配置。 |

空目录用 `.gitkeep` 保留，接入实现时移除对应占位。每批的调用方、验证和剩余依赖见[任务清单](../specs/001-backend-architecture/tasks.md#基础设施实现与验收)。
