# 技术方案 · Go 后端整体目录重构

**设计编号** 001-backend-architecture　 **适用仓库** suanming-agent　 **状态** 候选模块已从空目录开工，本批范围见任务清单

## 评审摘要

建议保留一个 Go 后端，按 API、应用、领域和基础设施划分职责。一轮咨询从 `application/consultation` 读起。“能否继续用这张盘”在 `domain/consultation` 查归属。“这张盘能读出什么”从八字、奇门、紫微各自目录查。配置加载和启动装配保留现有入口。

以“我女儿的日主是什么”为例。咨询入口识别问的是女儿，咨询领域核对她自己的资料版本。资料不足时主控追问。资料齐全时借助八字模块读出日主。以后改日主取值、改何时追问、改怎样保存会话，分别有明确位置。迁移按批次推进，完成范围覆盖[全部 38 个现有包](migration-map.md)，包含测试和路径消费者。

盘和解读都是“资产”，各自记录依据的人物资料版本或事项。“问事”指具体事情及其发生或提问的时刻，奇门据此校验能否沿用旧局。主专家回答主问题，辅助专家提供获准范围内的补充；最终答复仍由咨询主控交付。[对象与复用规则](data-model.md)

## 技术现状与范围

| 项目 | 设计依据 |
|---|---|
| 运行方式 | Go 模块声明 1.25.0，Gin 提供 HTTP/SSE，Eino 用于路由和专家图，历法与排盘使用现有 Go 库。维持服务、报表 CLI、Web 和知识库现有部署关系。 |
| 现有耦合 | 规划基线的 runtime 顶层有 50 个生产 Go 文件、32 个测试文件。分题入口调用执行图，图的派发与汇总节点又调用分题方法。若只按文件名前缀拆开，容易让两个包相互导入。现有 state 包同时维护资产规则与存储。 |
| 接口与数据 | 保留 HTTP 路由、SSE 名称/负载、先后关系、JSON 会话快照、工具名、引用、调试可见性与知识库协议。[契约清单](contracts/compatibility.md) |
| 规模与性能 | 目录重构沿用当前同步/流式边界、锁、模型/工具预算和缓存行为。用固定回放核对模型/专家调用次数与最终事件数。没有新的延时或吞吐业务指标。 |
| 交付范围 | 两个 cmd、backend/internal 及其关联资源/脚本、测试、架构说明。外部服务与页面只作为兼容验证对象。新部署服务、数据库、数据迁移及产品功能均无需求依据。 |

## 目标目录

目录树以 Go 模块为根。旧文件位于 `backend/`，候选实现位于同级 `agent/`。只在有实现的层次建 Go 包。下列 `domain/` 是按业务能力导航的目录，纯规则在各模块的 rules 或咨询领域本身。

```text
cmd/
  server/                       服务启动、关闭
  cheap_gate_report/            路由命中统计命令
internal/
  api/
    http/                       聊天、会话恢复、健康与调试路由
    sse/                        Gin 事件流写入
  application/
    consultation/               Run 入口、会话生命周期与最终交付责任
      routing/                  supervisor.go 批准路由；adk_engine.go 取得模型决策
      flow/                     manager.go 编排本轮；dispatch.go 派专家；final_guard.go 核验交付
        planning/               execution_plan.go 定义计划；build_plan.go 确定人物、所需盘、主辅步骤
        assignments/            turn.go 绑定与恢复；dispatch.go 派分题；wave.go 逐项核验
        turngraph/              graph.go 连节点；state.go 存本轮进度；decide_next.go 决定下一步
      session/                  对话快照、待续状态、Store/Locker 消费端合同
    agent/
      expert/                   专家输入输出、主辅角色、注册与通用执行器
      tool/                     工具合同、注册与受限执行
      model/                    调用方使用的聊天能力与消息
      knowledge/                查询、资料出处与证据片段的传递
      repair/                   共享补正策略与有限预算
      structured/               已注册 JSON Schema 的校验和解码
    inspection/                 应用执行记录、调试展示投影及记录接口
  domain/
    consultation/               人物、资料版本、问事、资产和复用规则
    calendar/                   共用历法规则及其版本
    bazi/                       rules、application、graph、adapter、presentation
    qimen/                      rules、application、adapter
    ziwei/                      rules、application、adapter
  infrastructure/
    modelclient/                模型和向量客户端
    knowledgeclient/            知识库 REST 客户端
    sessionstore/               会话内存管理、JSON 文件及会话锁
    observability/
      tracing/                  文件追踪、框架回调、OTel 导出
      routingreport/            本地路由规则命中记录与统计
  config/                       现有配置入口
  container/                    具体实现装配、资源生命周期
```

### 基础设施细分

| 包 | 包内按实现职责分文件 | 上层负责的决定 |
|---|---|---|
| modelclient | chat、embedding、retry、transport。保留现有连接超时、结构化输出能力及发送前的实际请求计数 | 咨询或专家决定要问什么、内容漏答后要不要补答。SDK 传输重试不能额外放宽本轮预算。 |
| knowledgeclient | client 负责连接与错误分类，search 访问 retrieve，graph 访问 wiki/graph。来源编码的解析紧邻协议 | 查询主题与证据是否支持结论由消费方决定。跨模块共享来源事实，保留原文和可选引文。 |
| sessionstore | store 管内存实例和并发，jsonfile 负责克隆快照与临时文件原子替换，lock 提供现有逐会话锁 | 资料版本、归属、待办交付和冲突处理有业务含义，由咨询模块管理。 |
| observability/tracing | tracer、file_collector、eino_callback、opentelemetry，以及关停和空实现 | 何时触发事件、可向用户交付什么由应用决定。HTTP 写出及恢复仍使用既有协议。 |
| observability/routingreport | recorder 记录 JSONL，summary 统计样本。报表命令复用该实现 | 一次输入是否命中本地路由规则由 routing 决定。 |

### 依赖方向与切割方法

1. `cmd → container` 装配入口、应用、专家适配器和基础设施。API 调应用，应用通过消费端接口取得模型、知识、会话存储、工具或专家。基础设施实现可导入这些窄合同。应用包禁止直接导入具体基础设施、HTTP 包或容器。
2. 咨询入口按顺序协调 session、routing 与 flow。子包不得回引父目录。flow 使用领域的对象/归属操作、专家和工具合同。领域纯规则仅使用标准库、同域纯规则或共用历法规则。专家适配器可依赖模型/工具/检索合同，八字内部图可使用 Eino。各术数均不得依赖咨询主控、会话存储、Gin 或另一术数的内部实现。
3. 人物、归属和历法兼容性确认后，已知术数的确定性字段查询直接调用该术数的读取函数，例如八字的日主。分题需要按每题方法选择读数器时，由 flow 使用装配好的术数到读取函数的映射，底层仍调用同一函数。字段缺失、盘不适用和执行失败沿用各自的旧分支。需要专业解读时，通过已有 `Runner.Run(Request) → Result/Failure` 交给专家。
4. `flow` 决定是否进入共享执行图，并负责调用它。`planning` 根据已批准的路由和咨询资料构建计划。`turngraph` 只掌管下一动作、轮内预算和终止条件。分题路径的绑定、执行、逐项核验和待答恢复归 `assignments`。两种用法的接线见下表。三个子包均不回引父包；分题工作副本和候选结果的生命周期限于本轮。
5. 会话持久化保持相同外形，业务规则允许抽取为同一数据上的操作。落盘技术及跨版本读写演练见[数据模型](data-model.md)。提示词和 schema 由使用者嵌入与注册，工具仍经一个注册入口绑定。快照和追踪消费相同的已决定结果。

### 从现有调用链到目标包

现有 `Orchestrator.Run` 取得会话锁，加载并克隆状态。没有待答、本人已有可用八字盘，而且只问本人日主或四柱时，`LocalFactRoute` 可以直接给出已批准路由。问女儿、指代不清或一句包含多个问题时，交给 `supervisor.Approve` 解析，再按准入结果执行、澄清或降级。路由报错且没有可执行任务时沿原分支提示并结束。拿到保守路由时沿原分支继续。运行结束且上下文仍有效时，Run 才尝试保存。[现有咨询入口](../../backend/internal/orchestrator/orchestrator.go) · [本地直查条件](../../backend/internal/runtime/local_fact_route.go)

| 场景 | 拆包后的调用与数据归属 | 可观察结果 |
|---|---|---|
| “我的日主是什么？” | `consultation.Run → routing → flow`。flow 取得咨询领域确认的本人及资料版本，校验盘的历法版本，调用八字字段读取函数。 | 命中有效盘时返回一条确定的正文。无待答且命中本地路由时，顾问和解读专家调用数均为零。 |
| “用八字看我的事业，再用奇门看这件事” | Run 持有本轮可提交的会话工作副本。flow 让 assignments 绑定各题的人物、事项和原问时刻。准备成功后由 flow **调用一次** turngraph，将本轮的派发和核验操作传给图。派发节点调用 assignments，专家只得到自己的视图；汇总节点调用 assignments 检查候选结果。普通图执行由 flow 接入原有普通派发和汇总操作。 | 图结束后由 flow 按原题顺序交付。已通过且盘面归属仍有效的项才可提交；若奇门缺资料，可交付已核验的八字项、说明缺口，并按原规则保留待答。依赖缺失结果的综合项不能宣告完成。 |

分题的准备副本、并行专家视图和交付前的候选副本均沿用旧隔离边界。分题层可以在本轮副本中记录已绑定的题目；候选盘及正文还要经过逐项核验和交付检查。只有咨询入口调用 Store.Save。客户端取消、发送失败或保存失败时，沿相应旧分支结束，已发送的事件与成功落盘分别核对。[现有分题交付](../../backend/internal/runtime/assignment_turn.go) · [共享图节点](../../backend/internal/runtime/orchestration_graph_loop.go)

```text
HTTP 输入 → 咨询 Run（锁、加载状态）→ 本地事实路由或路由顾问/准入
  → 定位对象、资料版本或问事 → 主控选择本轮动作
      ├─ 指代含糊或资料不足 → 澄清，保留待续问题
      ├─ 查已确认事实 → 校验/准备正确的盘 → 领域读取字段
      └─ 解读或多题 → 绑定每题人物/时点/方法 → 受限专家 → 核验/补答/综合
  → 按已有分支交付事件与状态。断开、保存失败及降级沿用原有分支时序
```

### Supervisor、Manager 和专家分别在哪里改

下表给出**迁移后的文件位置**。目标路径相对 `agent/internal/`，`flow/` 是 `application/consultation/flow/`。Manager 是本轮计划和最终交付的负责人；`consultation.Run` 在它外面管理请求、会话锁和保存。阶段间沿用已有 Go 类型和 Eino 节点名，便于用现有回放和 trace 顺着源码读。

| 要改的行为 | 目标文件 | 输入、决定与交接 |
|---|---|---|
| 判断用户问谁、准许哪些术数 | `application/consultation/routing/supervisor.go`、`adk_engine.go`、`local_fact_route.go` | Supervisor 的模型候选是 `SupervisorDecision`。本地判断、策略准入和会话修正产生 `ApprovedRoute`，保留直查、澄清及服务降级各自的出口。普通执行和分题都从批准结果取允许范围。[现有路由入口](../../backend/internal/supervisor/approved_route.go) |
| 生成本轮计划 | `flow/manager.go`、`flow/planning/build_plan.go`、`flow/planning/execution_plan.go` | 普通咨询按焦点与资料版本构造 `ExecutionPlan`，写明原问时刻、缺哪张盘、哪个领域主答、哪些领域补充。已批准的分题或待答恢复走 `flow/assignments/turn.go`，逐题绑定。单一专题需逐项核验时也可转入同一分题路径。[现有执行分流](../../backend/internal/runtime/executor_entry.go) |
| 判断执行到哪一步、还有什么能做 | `flow/turngraph/graph.go` 连边，`state.go` 保存轮内状态，`decide_next.go` 选下一动作，`nodes.go` 调用 flow 提供的操作 | 预检、准备资产、派发、汇总和终止用下图导航。普通路径在引导改变路由时同步替换有效计划及待执行步骤；分题路径依据可运行项及本轮预算继续或结束。[现有图](../../backend/internal/runtime/orchestration_graph.go) · [转移条件](../../backend/internal/runtime/orchestration_graph_loop.go) |
| 选专家、收结果、决定能否交付 | `flow/dispatch.go`、`flow/assignments/{dispatch,wave}.go`、`flow/manager_compose.go`、`flow/final_guard.go` | 普通派发按计划的 `primary/support` 选择 runner，保留每个领域的结果与失败；辅助失败允许有据的主答降级交付。分题可各以主专家身份处理自己的题，每题单独核对人物、证据与依赖，再按原题顺序交付。分题沿用自己的交付校验，普通图结束后才进普通最终校验。[普通主辅派发](../../backend/internal/runtime/execution_dispatch.go) · [分题派发](../../backend/internal/runtime/assignment_dispatch.go) |

**Manager 外层执行图。** 例如“我的日主是什么”命中本地路由后，仍可经过 Manager 计划、预检与 `prefill`。该节点验证已有盘的归属和历法版本，读到字段后经 `decide_next` 进入 `terminal`，整轮专家派发次数为零。需要专业解读时才进入 `dispatch_batch`。派发结果先汇总，再回到 `decide_next` 决定是否继续。

```mermaid
flowchart LR
    A[preflight] --> B{decide_next}
    B -->|先澄清或已有短答| C[short_circuit]
    C --> T[terminal]
    B -->|准备或有限重试| D[prefill]
    D --> B
    B -->|有可运行工作| E[dispatch_batch]
    E --> F[aggregate]
    F --> B
    B -->|完成或可降级| T
    B -->|无法交付| X[terminal_error]
```

**“执行状态”应从四处查。**

| 维护者的问题 | 状态所有者和寿命 | 代表字段或检查 |
|---|---|---|
| 这次循环执行到哪、为什么停？ | `flow/turngraph/state.go`，本轮图调用期间 | `NextAction`、`LoopStep`、`PendingDomainSteps`、`DomainOutcomes`、`Failure`、`TerminationReason`。服务对象、事件发送器及完整会话随请求提供。[现有图状态](../../backend/internal/runtime/orchestration_graph_state.go) |
| 第几题在跑、在等待，哪一项已核验？ | `flow/assignments/` 持有本轮工作及私有候选；允许交付的结果与状态投影到会话 | 例如 `ready → running → checking`，核验后可成功、补答或标出缺口。跨轮恢复使用 `PendingRequest` 中的原题、时点与已交付引用。[当前分题核验](../../backend/internal/runtime/assignment_wave.go) |
| 下次继续问，主控记得什么？ | `flow/manager_context.go` 更新，`application/consultation/session/` 组合并按原格式保存 | `ManagerContext` 记录当前主题、领域、等待内容、上次答复方。已执行内容的摘要在 `ExecutionSnapshot`。例如关服后继续补妹妹的资料，从会话恢复原题；图的循环计数只属于产生它的那一轮。[当前写入点](../../backend/internal/runtime/manager_context.go) |
| 排查某一次为什么派了两位专家？ | `application/inspection` 构造调试投影，`infrastructure/observability/tracing` 记录和导出 | 用本轮 trace 对照批准路由、执行计划与派发。普通图记录的 `orchestration.next_action`、`orchestration.loop_step` 可解释步骤选择；八字内图另有 `bazi.next_action`、`bazi.loop_step`。保留原分支的记录条件。路由、图和会话仍各自负责作决定。 |

**专家内部编排。** `application/agent/expert/runner.go` 定义通用请求、受限会话视图、结果与失败。装配层按术数注册 runner。各专家返回本题候选结果，最终展示由外层主控决定。

- **八字。** `domain/bazi/adapter/role_runner.go` 的 `RoleRunner` 按角色委托：主答进入专用 `adapter.Runner`，辅助走通用 ADK 执行器。旧源码在两个包中各有一个 `Runner`，归入同包时保留这两个不同类型。专用图在 `domain/bazi/graph/graph.go` 读节点和边，`state.go` 读专业阶段、核验、补正次数，`decide_next.go` 读分支。例：`analysis_plan` 后按需要取证并验证，静态、大运或动态判断后做 `contract_check`；按结果补正、回到已有事实、渲染或报错。该计划只解释这张盘。[现有角色分派](../../backend/internal/specialists/bazi/runner.go) · [专家内图](../../backend/internal/specialists/bazi/graph/graph.go)
- **奇门。** `domain/qimen/adapter/runner.go` 处理已绑定的问时盘。单张问时盘的择时请求由领域规则说明证据范围；普通解读委托已注册的解释器，对适用的结果再核对摘要。[现有奇门入口](../../backend/internal/specialists/qimen/adapter/runner.go)
- **紫微。** 注册通用专家执行器，配置和工具归 `domain/ziwei/adapter/`，确定性命盘字段由紫微用例读取。保留当前三种专家各自实际用到的流程。[现有装配](../../backend/internal/container/container.go)

开工时用[迁移清单](migration-map.md)把上述文件与当时源码逐一对应；验收时从“改派发策略”“查为什么停止”“改八字取证顺序”三个问题反向定位。并行实施的人员分工及共享文件写入权见[任务清单](tasks.md)。

## 迁移、验证与回退

| 批次 | 边界与交付 | 退出条件 |
|---|---|---|
| A · 建基线与共享接口 | 记录源码/资源/用例和旧版可执行文件。将真正跨边界的专家、模型、知识、事件及工具类型先放在消费端。 | 原执行路径仍通过基线。新包可独立编译，嵌入资源可读。 |
| B · 咨询流程与会话 | 分离资产归属、会话快照与存储。按[迁移清单](migration-map.md)拆主控与路由。保留逐批迁移期间的临时适配。 | 多人/改生日、锁冲突、待办恢复、旧版快照与异常回放通过。 |
| C · 专家领域 | 八字、奇门、紫微及共用历法归位，迁移工具、提示词、schema、专家图和用例。接回原注册表。 | 盘面事实、问事换时、主辅派发和综合回放等价，专用规则有唯一位置。 |
| D · 基础设施与 API | 模型、知识、追踪及报表分包，完成会话存储与装配接线，迁移 HTTP/SSE 与调试入口。 | 新包运行真实入口，固定错误/取消分支可复现，两个命令可构建。 |
| E · 清退与验收 | 扫描旧 import、脚本、embed、覆盖层与文档入口。T036 和 T037 并行处理 Go 清退与脚本。仍被脚本引用或引用情况待核实的路径统一留给 T038，在 T037 从新路径构建成功后删除。最终树重跑跨年构建，核销生产／测试依赖、文件职责与新版过渡转发，分别标出现行和候选入口。 | 两个命令构建成功；全量及指定并发测试、跨版本读写和依赖检查通过；活动旧引用与临时转发清零。在线冒烟逐例保留版本、断言与差异归因，未解释的行为回归须解决。[验收指南](quickstart.md) |

**开工快照与新模块。** 主代理冻结收到实施指令时的 `backend/`，包括有效源码、测试、嵌入资源、构建文件及未提交的新增、修改和删除。新版 `agent/` 从空模块建立目标目录，各批只接入当批实现、合同和测试。私有环境配置、密钥和构建产物排除，示例配置使用占位符。记录原版提交、文件清单和内容摘要，留存可供比较的后端快照。已有新版目录时先核对进度再接续。规格、评测、前端、知识库和部署材料各保留一份。

**同级模块如何运行。** 两个模块沿用同一 Go module path，根 `go.work` 继续只选 `./backend`。新版通过 `GOWORK=off go -C agent …` 单独构建、测试。共享回归脚本默认走原版；选择新版须同时切换编译目标、Go 合同用例和跨年 overlay 的实际源码。新版二进制使用独立端口、临时运行根和独立报告，避免两套服务读写同一批会话和日志。

**按批跟进原版。** 每批收尾和 T041 验收前，主代理比较上次已接入的原版快照和此刻的原版快照，核对源码、测试、资源的增删改及相关共享入口的变动，按迁移清单移植到新版。例如原版修了女儿资料更正，若这段逻辑已迁入咨询领域，就在那里接入修复并复跑双人用例。登记快照标识、移植位置、冲突和结果；行为有意变化时，从新快照重新生成受影响的对照证据，保留原记录。同仓各路只提交或回退本批分配的文件与差异。

**候选交付与切换。** T041 交付已验收的 `agent/` 并标明对应的原版快照。清退统计只覆盖新版模块和选用新版的调用路径。原版并行开发期间，默认构建、启动、部署均指向 `backend/`。正式切换时先接入候选验收后的原版增量并复验。新版保留 `agent/` 作为长期目录，将根 `go.work` 的 `use ./backend` 改为 `use ./agent`，同步切换默认构建、启动、回归和部署入口，在该路径复验两个命令后更新现行架构说明。两个小时是阶段进度检查点，届时报告已跑通的链路、已同步的原版快照和剩余阻塞。

**按批回退。** 每批记录起始版本、[逐文件清单](migration-map.md)及仅含本批变更的提交或可反向应用的补丁。整理临时转发时登记最后使用者。出现违背[比对口径](contracts/compatibility.md)的差异时暂停该批，仅撤销新版模块及共享入口中属于本批的变更，在合成快照副本上用旧程序重放失败场景。若清单中的文件另有未提交改动，先分离两组差异并核对；原版目录不参与这次撤销。

## 章程检查与完成依据

设计前按项目章程核对了主控、事件、资料归属和测试基线。设计后逐项核验：唯一主控见执行链。确定性和旧数据见数据模型。外部行为见契约。依赖与文件职责见迁移清单。验证和失败恢复见验收指南。五项均有实施任务和验收方法。此处是设计评审结论，实施完成由任务结果与回归证据证明。

**评审记录。** 2026-12-07 的 [EGM 汇总报告](reviews/2026-12-07/consolidated_review_report.md) 针对修订前的方案。本版补入执行图的调用关系、旧会话的写回路径、独立程序的对照方法和批次回退条件。[开工前清单](checklists/architecture.md)已逐项复核。两种更正方向与冻结快照的回放已在现版服务自检，正式迁移基线取自用户下达实施指令时的原项目。

**阅读顺序**　[需求及验收](spec.md) · [现有包迁移清单](migration-map.md) · [设计依据](research.md) · [实施任务](tasks.md) · [验收指南](quickstart.md)
