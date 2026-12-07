# 设计依据与取舍

核对对象是 2026-12-07 本仓已有改动的工作目录。包关系以 `go list ./backend/...` 和实际源码为准。[现行架构](../../docs/architecture.md) 中带旧批次标记的条目按源码复核。

| 决定 | 依据与具体代价 | 放弃的方案 |
|---|---|---|
| 一个部署单元，外层按职责，术数模块内保留各自流程 | 外层咨询要决定本轮选谁、派哪些专家。八字还独有分析图、证据规划与正文生成。保留两个流程入口，多一次专家接口调用，换取各自可读的修改范围。 | 全仓只按 handler/service/repository 分层会把同一术数的规则与资源继续分散。拆服务会增加部署与调用成本。 |
| 咨询规则与会话持久化分开 | 同人更正生日产生新版本，另一人的盘仍有效。奇门盘随事项与问事时刻走。把 JSON 文件改为另一种存储也不应改变这两条规则。迁移代价是拆开共享的 SessionState 及众多接收者。 | 把整个 state 包搬进基础设施，会让咨询规则的修改仍需进入存储包。 |
| 消费方持有小接口，具体实现由 container 装配 | 当前 runtime 直读 mcp.Passage、直接调八字字段工具，tracing 同时有执行快照和外部导出。先定结果/端口，再转移实现，能够逐批编译。命名引用继续沿项目术语，复用已有 Chat、Runner、Store、Locker 等形状。 | 给每个函数建接口、复制每层 DTO 均会扩大改动。只跨真实依赖边界建立接口。 |
| 完整覆盖，按可回退批次迁移 | 两个命令、历史测试、提示词与脚本也是调用方。迁移阶段允许旧位置短暂转发，退出阶段使用路径清单清零。 | 一次移动所有文件之后再修编译错误，难以定位输入、事件或盘面在哪一批改变。 |

设计参考了 Coze Studio 按职责分层、在业务模块内组织工作流的做法。这里保留现有单进程及三个专家模块。Coze 的跨域平台接口没有对应的本期需求。[Coze Studio 开发规范](https://github.com/coze-dev/coze-studio/wiki/7.-Development-Standards#project-architecture)

## 调用证据

- `backend/internal/runtime/executor_entry.go` 的 Execute 既有分题/待办分支，也有本命字段直答、计划构建和图执行。迁移不能把所有请求强制经过专家。
- `backend/internal/state/assets.go` 的 MergeProfile、StoreChartForOwner、ActiveInterpretation 分别保护版本、盘的拥有方及解读来源。`specialists/qimen/application/turn_contract.go` 还验证盘式、事项和问事时间。
- 八字 primary 专家由专用 adapter 执行，support 可走通用执行器。现有 `specialists.Runner` 只获得本轮输入，领域图有 Eino 依赖。纯规则包和专家适配包适用不同的依赖限制。
- `mcp/client.go` 实际访问知识库 HTTP，兼有古籍名称识别。客户端保留请求、响应及来源标识的解码。通用检索结果提供给调用方，八字上下文中一本书能否作为证据由八字侧判断。
- `tracing/run_inspection.go` 的展示投影有前端消费者，`tracing/otel_export.go` 才是 OTel 导出。两者拆开后，本地调试和无外部追踪的执行仍须可用。
- `eval/runner/checks/replay_cross_year.py` 的 overlay 用旧源码路径与函数内容替换取时逻辑。八字提示词用例含文件缺失后跳过的分支。两者都可能在普通编译成功时失去覆盖。

## 基线与已知局限

本次 `go test -count=1 ./backend/...` 成功，38 包中 32 包报告通过，6 包无测试文件。38 包由 23 个 internal 一级目录下的 36 个包及两个命令组成。本机 Go 1.27.3，模块声明 Go 1.25.0。按验收指南和外部契约点名的 17 个用例再次单独执行，全部报告 pass。服务与报表可执行文件、跨年 overlay 二进制也已分别构建成功。此次未调用在线模型。规划期间观察到工作区路由代码有并行更新，包归属未变。对收尾时的源码重新运行全量 Go 测试，执行前后的源码指纹一致（SHA-256 前缀 `05f9b4ca6f0b`）。开工时仍应留存当时的可执行基线。当前服务的真实模型质量仍有已记录的漏答样例，见 [项目状态](../../PROGRESS.md)。迁移前后的固定回放需保留逐项结果。在线质量指标只能在同组输入、模型及配置下解读。
