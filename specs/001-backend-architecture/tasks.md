# 实施任务 · Go 后端整体目录重构

**实施方式。** 收到实施指令后，从当时的原项目新建 `suanming-agent-refactor`，各个 subagent 在该独立目录内并行实施。主代理调度、整合与验收。A–E 仍是可分别回退的批次。任务按下列“前置”关系派发；`[P]` 表示前置完成后可与其他独立任务同时进行。编号用于追踪。以下 Go 路径除注明外均相对 `backend/internal/`，`flow/` 指 `application/consultation/flow/`。

## Phase 1 · 固定基线（批次 A）

- [ ] T001 主代理记录实施指令下达时原项目的提交和工作目录状态，按当时的源码、测试、资源和规格新建同级独立目录，包括未提交的修改、新增和删除。核对副本与该基线一致。按 [迁移清单](migration-map.md) 登记源码、测试、embed、脚本和旧依赖图，为每个非平凡生产文件标明目标文件头和核对人，记录本批起点并分配文件。FR-001、FR-008
- [ ] T002 [P] 前置 T001。在冻结的原版构建服务和报表，记录源码及程序哈希，跑全量、固定对话和在线基线，保存合成会话、模型回包、调用次数及事件。用旧程序生成一份双人快照并自检两个更正方向；冻结驱动、夹具和程序哈希，按[验收指南](quickstart.md)保留到 E 批。FR-006、FR-008
- [ ] T003 [P] 前置 T001。在重构检出核实 `specialists/bazi/specialist_test.go` 的提示词缺失保护、HTTP testdata、schema/embed 和跨年 overlay；已有保护直接复用，确认必要文件缺失时检查会失败。FR-001、FR-004

## Phase 2 · 消费端接口（批次 A）

T004–T009 各有独立的目标包和包内测试。各路把跨包调用点交给 T010。需要兼容现有类型时使用已有接口或临时转发。

- [ ] T004 [P] 前置 T002、T003。从 `specialists/{runner,types}.go` 整理 `application/agent/expert` 的 Runner、角色、注册表、受限 SessionView、Result/Failure；复验按领域查找与主辅角色。FR-007
- [ ] T005 [P] 前置 T002、T003。从 `llm/types.go` 整理 `application/agent/model` 的消息和聊天接口；固定原输入、取消与用量报告合同。FR-005
- [ ] T006 [P] 前置 T002、T003。从 `mcp/client.go` 抽取 `application/agent/knowledge` 的查询能力、结果和来源类型；保留原来源语义。FR-005
- [ ] T007 [P] 前置 T002、T003。从 `tracing/tracing.go`、`tracing/run_inspection.go` 整理 `application/inspection` 的记录接口和调试展示投影；核对既有前端字段。FR-005、FR-006
- [ ] T008 [P] 前置 T002、T003。整理 `tools/` 中通用工具的合同、注册与受限执行到 `application/agent/tool`；保持工具名、参数、错误和回调。FR-004、FR-007
- [ ] T009 [P] 前置 T002、T003。迁移 `repair/` 和 `structured/` 到 `application/agent/{repair,structured}`；按原响应测试补正预算、类型解码与 schema 注册。FR-004、FR-007
- [ ] T010 前置 T004、T005、T006、T007、T008、T009。主代理统一切换各消费方 import 和 `container/container.go`，用旧实现接入新合同，登记临时转发与最后使用者。全量测试、两个命令构建及嵌入资源检查通过后结束 A 批。FR-001、FR-005、FR-008

## Phase 3 · US1 咨询计划、执行与恢复（批次 B）

**验收。** 查本人日主时复用正确的盘；换人或原题分两项时能追问、续答和恢复。维护者能定位 Manager 计划、外层图下一步、分题进度和跨轮状态的写入点。[流程及状态](plan.md#supervisormanager-和专家分别在哪里改)

- [ ] T011 [US1] 前置 T010。主代理复用 T002 的双人快照与回放驱动，固定双方更正、跨版本读写、分题交付和图拓扑用例。在旧入口仍可运行的前提下，先提取后续任务共同依赖的可编译类型与最小回调签名（批准路由、有效计划、图派发／汇总输入输出、会话读写边界）；标出旧类型临时桥接、混合测试文件和最终写入者。FR-002、FR-003、FR-006、FR-007
- [ ] T012 [P] [US1] 前置 T011。将 `state/{assets,assignment_assets}.go` 的人物、版本、事项、盘及归属操作迁入 `domain/consultation`；把同文件的旧字段导入／投影交给 T013。核对跨人、改生日、旧盘归属。FR-003
- [ ] T013 [P] [US1] 前置 T012。迁移 `state/session.go`、`pending_request.go`、既有执行摘要与分题持久化合同至 `application/consultation/session`。该路独占 `legacy_assets.go`、旧 JSON 转换与克隆测试。按 [数据模型](data-model.md) 核对女儿资料更正、本人旧盘、历史多盘与待答恢复。FR-003、FR-006、FR-007
- [ ] T014 [P] [US1] 前置 T013。保留 session 的 Store/Locker 合同，迁移 `state/{store,locker}.go` 的具体实现及并发测试到 `infrastructure/sessionstore`。覆盖等待锁取消、同会话串行、旧文件重载与失败保存。FR-003、FR-005、FR-006
- [ ] T015 [P] [US1] 前置 T011。迁移 `supervisor/`、`policy/`、`intent/`、`guidance/` 的路由职责到 `application/consultation/routing`。落定 `supervisor.go`、`adk_engine.go` 与本地事实路由入口，接回专用提示词/schema、确定性匹配及安全回退，验证多人澄清与无路由结果。FR-002、FR-006
- [ ] T016 [P] [US1] 前置 T011。以 `runtime/{execution_plan,manager_plan,manager_question}.go` 为来源完成 `flow/planning/{execution_plan,build_plan}.go` 和计划侧测试。冻结原问时刻、人物、盘面要求、主辅步骤与追问模式。普通图得到改写后的计划时，由 T017 的准备节点同步更换待执行步骤。FR-002、FR-003、FR-007
- [ ] T017 [P] [US1] 前置 T011。将 `runtime/orchestration_graph*.go`、`graph_loop_contracts.go` 的外层拓扑、状态、转移判断和节点适配分别归入 `flow/turngraph/{graph,state,decide_next,nodes}.go`。图只调用已约定的能力。复验短路、准备重试、辅助失败、步数终止和分题继续／结束。FR-002、FR-007
- [ ] T018 [P] [US1] 前置 T011。迁移 `runtime/assignment_*.go` 的绑定、工作副本、派发、逐项核验及续办到 `flow/assignments/`。将分题启动图所需的操作交给 T021 接线。复验两题不同人物、失败只影响依赖它的项、补答与跨年续办。FR-002、FR-003、FR-007
- [ ] T019 [P] [US1] 前置 T011。将 `runtime/execution_dispatch.go`、`manager_compose.go` 和 `final_guard.go` 中的普通主辅派发与最终交付迁入 `flow/{dispatch,manager_compose,final_guard}.go`；依赖 T004 的专家接口。验收主答保留、辅答失败降级、主答失败不被外层重复派发。FR-002、FR-007
- [ ] T020 [P] [US1] 前置 T014、T015。迁移 `orchestrator/orchestrator.go` 的 Run 至 `application/consultation`，保持取锁、克隆、取消、历史摘要和既有保存时机；接入新路由和存储，暂沿用可编译的执行入口。FR-002、FR-003、FR-006
- [ ] T021 [US1] 前置 T016、T017、T018、T019、T020。主代理独占 `runtime/executor_entry.go`、旧混合接收者的最终切换、`flow/{manager,manager_context,assignment_flow}.go` 及跨包调用。接回 preflight、prefill、单轮图、分题交付与跨轮投影，分别复验普通图、分题图、直查、旧会话和取消。若本批迁走实际取时函数，由整合者同批切换跨年 overlay 指向并验证固定时刻落在真实咨询入口，再关闭 B 批。FR-002、FR-003、FR-006、FR-007

## Phase 4 · US2 专家编排与领域规则（批次 C）

**验收。** 普通主辅派发和分题派发分别回放。核对八字主答／补充两条路径、奇门问时盘和紫微字段的原有行为，以及专业判断失败后的外层交付。

- [ ] T022 [US2] 前置 T021。冻结 `runtime/chart_fact_test.go`、奇门时刻、紫微空宫、双专家样例。将 `calendar/` 的共用历法归入 `domain/calendar`，核对版本并给三个术数提供可编译的公共入口。FR-003、FR-004
- [ ] T023 [P] [US2] 前置 T022。将 `tools/bazi/` 的算法和工具输入输出分别迁到 `domain/bazi/rules` 和 `domain/bazi/adapter`；独占从该来源搬来的文件，核对原算法、工具名与注册参数。FR-004
- [ ] T024 [P] [US2] 前置 T022。只处理 `specialists/bazi/graph/` 及其测试：在 `domain/bazi/graph/{graph,state,decide_next}.go` 归位拓扑、专业状态及分支。沿用 Deps 边界，验证取证、合同校验、补正、恢复、渲染与终止。FR-004、FR-007
- [ ] T025 [P] [US2] 前置 T022。迁移 `specialists/qimen/`、奇门专用提示词到 `domain/qimen/`；验证固定事项／时点复用、单局择时和一般解读委托。FR-003、FR-004
- [ ] T026 [P] [US2] 前置 T022。迁移 `specialists/ziwei/`、紫微专用提示词到 `domain/ziwei/`；验证历史 JSON、命宫、空宫与缺字段、流年取值。FR-003、FR-004
- [ ] T027 [P] [US2] 前置 T022。将 `runtime/specialist_runner.go`、通用 ADK 适配、通用指令和相关服务移入 `application/agent/expert`。完整会话到受限视图的投影留给 flow。复验角色、工具回调、错误映射与预算。FR-004、FR-007
- [ ] T028 [P] [US2] 前置 T023、T024、T027。迁移八字其余 `specialists/bazi/{application,domain,adapter,presentation}` 及资源。将原角色选择入口放入 `domain/bazi/adapter/role_runner.go`，主答装配专用图和能力，辅助委托通用执行器。验证资源必读、按角色委托与未知角色报错。FR-004、FR-007
- [ ] T029 [US2] 前置 T025、T026、T028。主代理统一切换 `container/container.go` 的三个注册入口，将原 `runtime/chart_fact.go` 及分题查询接到对应术数，复验普通主辅和分题逐项主答、盘面缺失、局部失败、综合与最终事件，关闭 C 批。FR-002、FR-004、FR-007

## Phase 5 · US3 外部实现与服务入口（批次 D）

**验收。** 流式事件、快照恢复、可见的调试记录、工具调用及两个命令的行为与基线一致。

- [ ] T030 [P] [US3] 前置 T029。迁移 `llm/` 具体实现到 `infrastructure/modelclient`，验证聊天、向量、实际请求计数、用量、重试和取消。FR-005、FR-007
- [ ] T031 [P] [US3] 前置 T029。迁移 `mcp/client.go` 的 HTTP 实现到 `infrastructure/knowledgeclient`。验证 retrieve/graph 响应、超时与来源解码；八字的引用资格由相应消费方在集成时接回。FR-004、FR-005
- [ ] T032 [P] [US3] 前置 T029。将文件、Eino 回调、OTel 与空实现移入 `infrastructure/observability/tracing`，复验 tracing 开关、导出与关闭。HTTP 中间件交 T034。FR-005、FR-006
- [ ] T033 [P] [US3] 前置 T029。迁移 `observability/cheap_gate_*.go` 至 `infrastructure/observability/routingreport`，验证 JSONL、汇总及预览输出。FR-005、FR-006
- [ ] T034 [P] [US3] 前置 T029。迁移 `handler/`、`sse/`、HTTP 夹具及 Gin 中间件至 `api/{http,sse}`；核对流式事件、取消、恢复、静态与调试访问。共享启动文件交 T035。FR-002、FR-006
- [ ] T035 [US3] 前置 T030、T031、T032、T033、T034。主代理接回知识消费方和所有适配器，独占 `container/`、`config/` 与 `backend/cmd/{server,cheap_gate_report}/` 的接线。核对路径查找、参数、资源与二进制哈希，复验服务和报表，将仍有或待核实的脚本引用列入 E 批保留清单，关闭 D 批。FR-001、FR-004、FR-005、FR-006

## Phase 6 · US4 退出旧目录（批次 E）

- [ ] T036 [P] [US4] 前置 T035。逐行盘点[迁移清单](migration-map.md)，按[依赖审计](quickstart.md)列出生产、同包测试与外部测试的具体引用。仅清除已确认所有使用者均迁出的旧包、schema 与转发。T035 交接时由两路标记尚有或待核实的脚本引用，这些路径保留并交 T038 删除。FR-001、FR-008
- [ ] T037 [P] [US4] 前置 T035。更新 Makefile、Dockerfile、deploy 和 eval 脚本中的活动路径，保留历史报告，用新路径构建跨年时钟 overlay、验证回归脚本命中原用例；已在前批随实现切换的路径直接复验。将涉及的旧路径、新路径和命令结果交 T038。FR-001、FR-008
- [ ] T038 [US4] 前置 T036、T037。主代理按 T036 清单和 T037 的新路径构建结果删除保留的旧路径。重跑 overlay、核对三类依赖与活动引用，在最终树逐行核销生产文件头，再更新 README、AGENTS、PROGRESS、现行架构及术语表。完成原五项导航，以及 Supervisor、Manager、状态和专家内图的节点定位；关闭清退事项。FR-001、FR-002、FR-004、FR-008

## Phase 7 · 总体验收

- [ ] T039 [P] 前置 T038。按 [验收指南](quickstart.md) 做全量 Go、受影响的并发测试、两个命令构建及 [旧写新读新写旧读](contracts/binary-replay.md)。用同一份旧版双人快照分别更正女儿和本人，核对旧程序重启后的历史、焦点、资料版本和两人盘归属。保留二进制标识、事件、次数和逐步快照。FR-003、FR-006、FR-008
- [ ] T040 [P] 前置 T038。用独立服务、会话目录与输出运行 `make regression` 的在线冒烟，核对运行产物版本，逐例区分既有质量问题、模型波动和回归。与 T039 的运行资源冲突时依次执行。FR-001、FR-002、FR-004、FR-005、FR-006、FR-007
- [ ] T041 前置 T039、T040。主代理核销 SC-001 至 SC-004、线上／离线证据及 A–E 各批回退材料；处理未解释的行为差异后记录最终结果。FR-001、FR-008

## 子代理如何并行实施

主代理维护就绪队列。每次将**前置完成、写入文件已分配**的任务尽量派满可用子代理槽位；槽位用满时，优先派会解锁后续任务的一路。可用槽位少于逻辑路数时分轮派发，例如一个主代理加三个工作槽就让三路持续运行，空出一个便补一个。子代理交回本任务的文件清单、测试命令与结果、临时转发及待接线事项；主代理根据实际 diff 复核，通过本批共用入口回放后整合。在同一重构检出内，各路用已约定的类型和临时转发保持旧调用者可编译。

| 批次 | 可同时推进的工作 | 由谁收口 |
|---|---|---|
| A | 冻结版本后，基线回放和资源检查可并行。两项结束后，专家、模型、知识、检查投影、工具、补正／schema **六路**可独立搬迁。 | T010 切换共享调用者和容器。 |
| B | T011 给出共用类型后，领域资产、路由、计划、执行图、分题、普通派发 **六路**就绪。资产路完成就接快照、存储；对应路由和存储就绪便可接 Run，其余路继续。 | T021 接合 Manager、两种图回调、状态与最终交付。 |
| C | 共用历法就绪后，八字工具、八字图、奇门、紫微、通用专家 **五路**就绪。八字所需的三路先完成即可接专用执行器。 | T029 接注册和盘面查询，复验专家组合。 |
| D | 模型客户端、知识库、追踪、路由报表、HTTP/SSE **五路**可同时准备。 | T035 更新两个命令和容器。 |
| E | Go 清退和脚本改写并行，脚本仍引用的旧路径留给 T038；最终树稳定后，离线兼容和在线冒烟可分别占用一个隔离的运行环境。 | T038 负责最后删除、复验和导航，T041 负责最终验收。 |

**共享文件写入规则。** 每批登记具体源文件、目标文件、测试文件及资源，整文件分给一路。同一旧文件需要拆给多个目标时，由登记的唯一写入者完成拆分，其余路提交接口要求。混合测试、跨路 import、共享注册、容器、任务勾选及最终删除由主代理或其指派的唯一整合者写入。例如 T017 负责图的拓扑测试，原 `orchestration_graph_test.go` 里依赖完整执行器的用例交 T021；T023 和 T028 分时写入八字适配目录。任何一路发现需要改另一任务的文件时，先交主代理协调，仍可继续不冲突部分。按批记录提交或补丁，核对失败时回退该批并保留其他工作。

## 验收追踪

| 规格 | 实施与验证 |
|---|---|
| US1/AC1–AC4 | T011–T021、T039。换人、更正、原题恢复、锁与保存、路由／计划／执行状态的归属。 |
| US2/AC1–AC3 | T018、T019、T022–T029。三个专家、盘面与事项、主辅或逐项派发、内外两张图的终止和交付。 |
| US3/AC1–AC3 | T003–T010、T014、T030–T035、T037、T039–T040。连接、存储、资源、HTTP、调试与命令。 |
| US4/AC1–AC2、SC-001、SC-003 | T001、T010、T036–T038、T041。逐包去向、旧路径清零与流程文件导航。 |
| SC-002、SC-004 | T002、T021、T029、T035、T039–T041。固定回放、双向兼容、构建、离线和在线分开取证。 |

**与上版编号对照。** 当前清单取代上版 32 项，历史评审沿用当时编号。原 T001–T003 对应现 T001–T003，T004–T008 对应 T004–T010，T009–T016 对应 T011–T021，T017–T022 对应 T022–T029，T023–T027 对应 T030–T035，T028–T030 对应 T036–T038，T031–T032 对应 T039–T041。
