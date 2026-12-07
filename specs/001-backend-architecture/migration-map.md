# 现有 Go 包迁移清单

2026-12-07 从仓库根执行 `go list ./backend/...` 得到 38 个包。下表旧路径相对 `backend/`，目标路径相对同级 `agent/`。每一行包括同包测试、testdata 与内嵌资源。保留的入口也参加构建验证。实施时重新列包，给期间新增或删去的路径补上原因和目标。

| 当前包 | 目标位置 | 拆分依据或验证 |
|---|---|---|
| `cmd/server` | 原位 | 继续装配服务、提供静态及条件调试入口。 |
| `cmd/cheap_gate_report` | 原位 | 只更新报表包引用，保留命令参数及输出。 |
| `internal/calendar` | domain/calendar | 两种本命盘共用的真太阳时规则及版本。 |
| `internal/config` | 原位 | 环境变量、默认值和路径查找。 |
| `internal/container` | 原位 | 唯一根装配位置。以具体实现接入各入口。 |
| `internal/contracts` | domain/consultation、application/consultation/session、application/consultation/routing | 题目、问事时点、归属归领域。路由准入归 routing。已落盘的执行摘要与分题状态归 session。共享类型按使用方逐个转移，持久化键原样对照。 |
| `internal/guidance` | application/consultation/routing | 引导和澄清策略、展示所需简短提问。 |
| `internal/handler` | api/http | HTTP 绑定、会话恢复、调试处理程序及 HTTP 夹具。 |
| `internal/intent` | application/consultation/routing | 意图、指代、主题、相对时间识别和语义路由。向量客户端由装配注入。 |
| `internal/llm` | application/agent/model、infrastructure/modelclient | 消费侧消息与聊天能力归 model，模型创建、SDK 适配、传输级计数和重试归 modelclient。Noop 跟随实现。 |
| `internal/mcp` | infrastructure/knowledgeclient、application/agent/knowledge、domain/bazi/application | HTTP 与原始来源标识解码归客户端。检索结果及读取能力归 knowledge。古籍引用资格归八字。咨询直答沿用自己的题意判断。 |
| `internal/observability` | infrastructure/observability/routingreport | 本地路由样本记录与汇总，消费应用给出的命中信息。 |
| `internal/orchestrator` | application/consultation、application/consultation/session | Run 为单轮入口。保留会话锁、历史摘要、取消和保存。现有 TurnLoop 管理入口保持现有用途。 |
| `internal/policy` | application/consultation/routing | 已批准路由、确定性准入与引导决策。 |
| `internal/prompts` | application/consultation/routing、application/agent/expert、domain/{bazi,qimen,ziwei} | 路由提示随路由、通用专家指令随通用执行器、术数提示随各专家。逐个核对 embed 指令与变体。 |
| `internal/repair` | application/agent/repair | 路由/专家共享的失败类别、补正预算和动作。传输重试由 modelclient 实现。 |
| `internal/runtime` | application/consultation、application/consultation/flow、application/agent/expert、各术数模块 | 见下表的文件族及抽包顺序。 |
| `internal/schemas` | application/consultation/routing、application/agent/expert | SupervisorDecision 和 slots 随路由。现检 Go 源码中的 DomainResult 只有定义，实际交付通过 specialists.Result。清退时再核对工作树及序列化消费者，仍无用途则随旧包移除，保留真实专家结果合同。 |
| `internal/specialists` | application/agent/expert | Runner、Registry、SessionView、主辅角色及结果/失败合同。 |
| `internal/specialists/bazi` | domain/bazi/adapter | 角色选择进 role_runner.go，类型名 RoleRunner；主答的专用 adapter.Runner 保留。两者原先在不同包。依赖方向从 adapter 指向 expert 合同。 |
| `internal/specialists/bazi/adapter` | domain/bazi/adapter | 模型、知识、工具用注入的能力，保留八字 schema 与受限专家入口。 |
| `internal/specialists/bazi/application` | domain/bazi/application | 八字的输入投影、合同失败和恢复。 |
| `internal/specialists/bazi/domain` | domain/bazi/rules | 确定性专业规则、事实与证据合同。 |
| `internal/specialists/bazi/graph` | domain/bazi/graph | graph.go 保留 Eino 拓扑和节点，state.go 持有专业阶段、证据与恢复状态，decide_next.go 选择下一步。 |
| `internal/specialists/bazi/presentation` | domain/bazi/presentation | 已验收结果的正文/事实展示。 |
| `internal/specialists/qimen/adapter` | domain/qimen/adapter | 工具接口、第三方起局库、专家配置与 runner.go 的单张问时盘处理和普通解释器委托。 |
| `internal/specialists/qimen/application` | domain/qimen/application | 问事时刻与事项匹配、提示投影。 |
| `internal/specialists/qimen/domain` | domain/qimen/rules | 盘面与符号规则。 |
| `internal/specialists/ziwei/adapter` | domain/ziwei/adapter | 历法库、排盘和工具注册。 |
| `internal/specialists/ziwei/application` | domain/ziwei/application | 原始或历史 JSON 的本命事实读取。 |
| `internal/specialists/ziwei/domain` | domain/ziwei/rules | 星曜、宫位、排布规则。 |
| `internal/sse` | api/sse | Gin 连接的编码、flush、关闭和写失败处理。 |
| `internal/state` | domain/consultation、application/consultation/session、infrastructure/sessionstore | 人物、资料版本和资产归咨询。会话及待办快照归 session。内存/JSON 保存与锁实现归 sessionstore。 |
| `internal/structured` | application/agent/structured | 结构化解码与校验。schema 内容由领域或路由注册。 |
| `internal/supervisor` | application/consultation/routing | 路由顾问、模型候选、结构化/文本/安全回退及对应提示资产。 |
| `internal/tools` | application/agent/tool、infrastructure/knowledgeclient | 工具注册、统一运行策略及知识工具面向 Agent 的合同归 tool，知识 HTTP 调用实现归客户端。 |
| `internal/tools/bazi` | domain/bazi/rules、domain/bazi/adapter | 干支、十神、格局等计算随规则。外部历法绑定、工具名、参数与旧 payload 投影随适配器。 |
| `internal/tracing` | application/inspection、infrastructure/observability/tracing、api/http | 执行诊断投影与应用需要的记录接口归 inspection，文件采集、Eino 回调、OTel 导出归 tracing，Gin 中间件随 HTTP。 |

## runtime 拆包次序

| 现有文件或文件族 | 决策归属与迁移方法 |
|---|---|
| chart_fact、chart_publication、bazi_calendar_rule、dynamic_facts、followup_artifact、artifact_resolver | 先迁各术数读取盘面的方法，主控保留对象绑定、发布许可与复用决定。共用历法版本只留一处定义。单题与分题的字段查询走同一实现。 |
| execution_plan、manager_plan、manager_context、manager_question、target_year、assignment_binding | flow/planning 持有本轮计划，flow/assignments 绑定每题，domain/consultation 定义人物、事项和时间的业务含义。原问年份绑定之后不随恢复日期漂移。 |
| manager、manager_compose、followup_direct/policy、conversation_reply、ordinary_advice、guidance_gate、local_fact_route | 咨询主控决定直答、澄清、转交或综合。回答内容只使用本轮获准事实。 |
| executor_entry/context/prefill/tools、execution_dispatch、preflight、graph_loop_contracts、orchestration_*、assignment_turn/wave/dispatch | 单轮执行入口和准备能力归 flow，分题归 flow/assignments，外层图归 flow/turngraph。先在原包内以已有接收者收拢调用点，再移整组及白盒测试。图节点依赖显式能力，不回引父包的具体 Executor。 |
| specialist_runner/services/session_view、adapter、agent_route、prompt、structured_output | 通用执行器与输入合同到 application/agent/expert。flow 负责完整会话到只读视图的转换。具体专家由 container 注入。 |
| event*、final_guard、runtime_failure、sanitizer、value_helpers | 最终校验与失败归 flow。抽象事件随咨询流程，投影归 inspection，线协议归 api/sse。值处理跟唯一使用方迁移，跨包导出前核实用途。 |

构建和评测关联的非 Go 资源见 [验收指南](quickstart.md)。

## 批次开工时的逐文件清单

开工时按原版后端快照展开上表。每批收尾和候选验收时登记上次与本次原版快照、增量对应的新版文件及复验结果。每行记批次、旧路径、目标路径、动作（移动／拆分／更新／移除）、需要一起更新的调用者或测试。对每个非平凡生产文件登记目标文件头和本批核对人。迁移者按[仓库规范](../../AGENTS.md)核对 2–5 行中文文件头是否说明所属层、职责及边界。已有说明与新落点一致时保留；拆分或职责变化时随代码修订。主代理在 T038 对照最终清单逐行销项，测试文件按仓库例外处理。涉及临时转发时列出最后一个生产、测试或脚本使用者及删除条件。每批把实际提交或补丁和该清单关联。以下是 B 批已能从当前源码定位的拆分点，路径相对 `backend/internal/`。

| 旧文件 | B 批目标文件与动作 | 同批核对 |
|---|---|---|
| `state/assignment_assets.go`、`state/assets.go` | 人物版本与盘归属操作移到 `domain/consultation/assignment_assets.go`、`domain/consultation/assets.go`；旧字段导入、投影和兼容方法归 `application/consultation/session/legacy_assets.go`。 | 拆分 `state/assets_test.go`。归属断言随领域，旧字段读写及多盘恢复随 session。 |
| `state/store.go`、`state/locker.go` | 消费接口分别归 `application/consultation/session/store.go`、`locker.go`；实现分别进入 `infrastructure/sessionstore/store.go`、`locker.go`。 | `state/store_concurrency_test.go`、`state/store_session_id_test.go` 随具体实现；会话等待锁取消由 HTTP 入口复验。 |
| `runtime/assignment_turn.go`、`runtime/assignment_dispatch.go`、`runtime/assignment_wave.go` | 绑定后的本轮工作和逐题核验进入 `application/consultation/flow/assignments/{turn,dispatch,wave}.go`；启动图和组装交付回调进入 `application/consultation/flow/assignment_flow.go`。 | `runtime/assignment_dispatch_test.go` 随分派；`runtime/assignment_resume_test.go` 中跨派发、恢复与最终交付的用例随 flow。 |
| `runtime/orchestration_graph.go`、`orchestration_graph_loop.go`、`orchestration_graph_state.go` 及 `graph_loop_contracts.go` | 在 `application/consultation/flow/turngraph/` 内分成 graph.go（拓扑）、state.go（状态、动作和失败）、decide_next.go（转移条件）、nodes.go（执行节点）。拓扑与状态测试归本包，端到端图测试归 `application/consultation/flow/graph_execution_test.go`。 | T017 独占旧图文件和混合测试的分拆，将依赖完整 Executor 的原测试交给 T021 接入。普通和分题入口都已切换后核销转发。 |
| `runtime/manager_plan.go`、`runtime/execution_plan.go`、`runtime/manager_context.go` | `application/consultation/flow/planning/build_plan.go` 构建计划，execution_plan.go 定义计划；`application/consultation/flow/manager_context.go` 把已决定的主题、等待对象与答复方投影到会话。 | T016 负责计划构建；T021 负责 Manager 投影及该文件中涉及主控接收者的调用切换。 |
| `runtime/execution_dispatch.go`、`runtime/manager_compose.go`、`runtime/final_guard.go` | 普通咨询的主辅派发、汇总和最终校验分别落入 `application/consultation/flow/{dispatch,manager_compose,final_guard}.go`。 | T019 验证辅助失败降级；T021 核对与分题逐项交付的分支。 |

冻结版本时按文件核对 `GOWORK=off go -C backend list -json -test ./...` 中的源码、测试和嵌入资源，另列 testdata、脚本和非 Go 路径消费者。上表中的花括号表示分别列出的文件。旧版仍在开发，最终清单须包含后来新增或改名的文件。
