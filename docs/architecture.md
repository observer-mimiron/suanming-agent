# 架构总览

> 当前架构的唯一事实来源。这里记录运行中的 owner、数据合同与主链；实施历史放在 Git 和专项设计文档。

当前服务运行在 `backend/`。同级 [agent 模块](../agent/README.md) 从空目录建立，已按[目标架构](../specs/001-backend-architecture/plan.md)分层。候选模块已实现模型与知识库客户端、会话锁及 JSON 存储、路由报表、本地追踪和 OTLP 导出。报表 CLI 已接入。新版装配层把知识检索和目录注册到同一工具表，执行器通过应用层记录接口写入当前请求的追踪。聊天和专家入口待接入。下文描述现行服务。

## 架构结论

`RouteAdvisor -> Policy Gate -> Manager -> ExecutionPlan -> orchestration Graph loop -> Prefill/dispatch -> aggregate -> Executor final guard -> SSE`

- `RouteAdvisor` 只做路由审批，`Policy Gate` 只做确定性策略修正。
- `Manager` 是 runtime 内唯一的对话 owner：解析当前对象，生成执行合同，决定 follow-up 的处理方式，并做有限的直接答复或最终综合；它不是开放式 ReAct 主控。
- `orchestration` Graph 是外层领域执行路径中有界循环的 owner：它持有下一动作、Prefill/dispatch 预算、primary/support outcome、降级和终止状态；不持有 Session、Executor 或 SSE sink。
- `specialist runner(s)` 是受限领域 worker，可在 `ExecutionPlan` 边界内使用 ADK 工具调用；程序控制状态、工具、资产校验和输出边界。

没有待答问题时，用户明确点名某人并查询单个本命盘字段，主控按人物和最新出生资料版本读取八字或紫微盘。已有完整出生资料但缺盘时，沿用正常排盘路径计算。首轮给一份本人生辰、只问一个盘面字段时，即使模型把它写成解读任务，审批层也按同一字段识别规则走资料校验和查盘。用户明确停看旧题、给出唯一一份署名本人的资料并改问单字段时，直接切到本人查值。含第二个问题或仍要续原题时保留原有任务处理。

模型按用户要得到的回答提出问题清单。方法只限定用哪位专家，咨询类型只决定需要什么时期的事实与安全边界；时间、方法和主题可以同时属于同一个问题。普通追问沿用当前咨询的方法，多人或多问本身不能引入新的术数。主控按人物、资料版本、年份和方法逐项核准，汇总前检查交付内容。模型省略分题清单时，主控把符合条件的单一专题和单年新解读也交给逐题核验。查盘面事实、改写或续用旧答案仍按各自计划执行。对于新的追问，复用旧解读须核对此前正文是否能回答当前问题，并在旧稿中找到模型引用的原句；核验失败时再按新问题解读。合同及验收依据见[编排设计](designs/supervisor-answer-orchestration.md)。

逐题咨询把同一次执行的盘面、领域判断及限制、实际检索材料交给编辑和核验。检索摘要不作典籍原文。首次生成咨询稿可以读取绑定资料；二次改写保留同任务的方法材料，盘面限于已匹配的引文。核验意见随补答传递，不作为新证据。若解读尚未通过，缺口答复实际引用的本命盘可在复核人物和资料版本后独立保存；解读仍记为部分交付。用户自述只用于解释处境。

逐题的 `reading_scope` 可选，仅用于 reading。它区分完整解读和单一专题，年份仍由 `period_text` 绑定；同轮两人的范围可以不同。旧决策省略时复用已有范围提示及原问题。补资料时该字段随既有待续分题保存，完成后随待续记录清除，无需回填旧会话。

在“老大叫小麦，老二叫豆豆，想看她明年的学业”这样的单题里，审批层保留原问和候选人物，先问用户选哪位。用户只回名字时，主控恢复该题，为选定的人收集缺失资料。

主控从原问提取能确认归属的相邻背景。比如“我最近第一次带新人”可以随本人的带人问题派发，“最近”只说明经历发生的时间。“我表妹最近失眠，问的是我自己”只把本人的问题交给专家。若原文并列说明两位当事人的习惯，主控按已绑定的人物分别取原句。选人或补资料后按首次提问的时间恢复原问。

通俗改写由主控用专家原稿、核准的盘面原句和原有条件复核。二次编辑继续对照同一原稿，沿用两次批量核验的上限。年度八字题只传递已通过领域核验且与所问年份相符的趋势、限制和对应检索阶段的材料。紫微本命题按宫位投影主辅星及其已有的亮度、四化；个人行为判断仍须有能对应到问题的方法依据。方法结论依据不足时可交付已核实的盘面并点明哪项解释缺依据。若用户另外要求一条可试的行动，且当事人已明确描述处境，主控可据该处境给出行动并说明来源。用户要求综合两盘时须核对两份方法依据。未拆出的要求用离线整轮检查核对。

公开命盘由后端事件出口统一处理。计算缓存无法证明盘已发送，普通会话文字也不保存命盘组件。因此会话单独保存已成功公开的术数和资料版本（`published_natal_charts`），单人切换所需的上次展示对象（`last_published_chart_subject`），以及用户明确拒绝展示的资料版本（`declined_natal_charts`）。明确索要并发送成功后清除该版本的拒绝记录。旧会话缺少这些可选字段时，历史展示状态未知；之后从第一次确认发送起去重。奇门盘按事件区分。

### 本轮问题如何选择执行路径

| 用户当轮要做什么 | 实际执行和依据 |
| --- | --- |
| 闲聊、倾诉、询问能力、学习术语 | 对话意图优先于对象和出生资料。普通回答只接收本轮消息和至多一组普通对话的上下文。点名问某部古籍的说法时，先检索再解释。若问题给出完整四柱且候选章节中有对应的逐行命盘，检索优先返回该盘的评语。单独索要引文时直接展示查到的书、章和原句。用已有盘面举例问排盘规则时，生辰保留在提问里；紫微命宫差异按安命所用的农历月序和时支解释。明确要求重新排个人盘时走排盘流程。 |
| 提交出生资料，或同时追问某年 | 出生年月用于建盘。明确说“八字”并给齐生辰、性别和地点时直接按八字给完整本命解读及大运和流年，等待同一人补资料时承接原问题。同句另问“明年事业”时按明年解读。 |
| 本轮列出两人，随后只问“她明年的学业” | 路由保留候选，主控先让用户选人。选定后，明确属于该人的生日、性别和出生地可在另一句提供。补齐资料时恢复原问题及问事年份。 |
| 只问日主、四柱、命宫或命宫主星 | 从当前对象、当前资料版本的本命盘取值。缺盘只调用相应排盘工具。修改生日后重算，历史解读独立保留并按规则版本校验。 |
| 同盘比较格局、扶抑和调候 | 八字共用一张盘，分别展示三种取法的依据、候选和适用条件。扶抑的根气和受力分来自确定性工具。 |
| 八字和紫微合参 | 两个领域独立解读同一对象及目标年。明确要求比较时，主控核对每项解读，再根据已接受的原句拟写对照。补答后的综合草稿与补答一同核验，每个前提都通过后才可展示。引文或归属核验失败时保留已确认的解读并说明缺少哪一项，用户可分开核对证据、分歧和现实限制。 |
| 具体事件的时机 | 奇门以本次问事时间和事件建盘。普通事件由领域模型解读，值符、值使取自盘卡。只有一张问时盘却要求比较或选择具体时段时，领域执行器直接说明缺少候选盘。八字或紫微咨询另外识别出生时间和目标年。只给年份时使用年中参照，换年重算，未实现的流月明确标记。 |

聊天取得会话锁后，路由、专家排队、执行和交付共用 300 秒；调用方更早取消时随之停止。分题执行为收尾预留最多 10 秒。

并行领域共享一轮追踪记录，读写通过同一把锁保护。模型只返回工具调用也能正常推进。不可重试的路由服务错误向客户端报告失败，可运行的保守路由单独标注降级。[路由审批](../backend/internal/supervisor/approved_route.go) · [确定性盘面追问](../backend/internal/runtime/chart_fact.go) · [跨领域比较](../backend/internal/runtime/manager_compose.go)

领域执行通过统一入口派发。Manager 是唯一会话、跨领域协调和最终答复 owner；八字、奇门、紫微是独立业务领域，不直接调用。`specialists.Runner` 是 runtime 调用领域的唯一入口；其 `Request` 只携带当前领域、只读会话投影和可选工具结果回写，不携带 `ApprovedRoute` 或完整会话。八字只有一个组合 Runner，`primary` 委托 `specialists/bazi/adapter.Runner`，`support` 委托 `runtime.ADKSpecialistRunner`；共享 LLM、工具、RAG、追踪和事件能力由 runtime 的 `SpecialistServices` 投影提供，领域不得导入 runtime。底层工具按 [ToolRunner 合同](../backend/internal/tools/runner.go)执行。

八字的编排、模型、检索、结构校验和展示实现在 `specialists/bazi/`。runtime 负责共享执行能力和跨领域的资产检查。

运行时按领域查找 Runner，八字按主辅角色选择执行方式。

```mermaid
flowchart LR
    M["Manager"] --> D["execution_dispatch"] --> R["Registry.RunnerFor"]
    R --> B["Bazi composite Runner"]
    B -->|primary| G["bazi/adapter.Runner"]
    B -->|support| A["runtime.ADKSpecialistRunner"]
    R --> Q["Qimen Runner"]
    R --> Z["Ziwei Runner"]
    G --> X["runtime adapters"]
    A --> X
    X --> V["domain-scoped SessionView"]
```

## 服务拓扑

```mermaid
flowchart LR
    FE["Vue 3 前端 :5173"] --> API["Gin / Go Runtime :8080"]
    API --> KB["知识库服务 :3100"]
    API --> OBS["TurnTrace / OTel / Langfuse"]
```

| 服务 | 职责 |
|---|---|
| 前端 | 聊天、命盘卡、知识依据、处理过程和调试视图 |
| 后端 | 路由、会话状态、执行编排、SSE 和 trace |
| 知识库 | 返回命理资料证据片段，不生成 runtime 最终答案 |
| 观测 | 本地 trace、dataset run 和 score；不是执行真相源 |

本地密钥配置为 `backend/.env`（模型与 OTel）和 `deploy/langfuse/.env`（Langfuse Docker）。示例文件只能包含占位符。

## Owner 与边界

| 层 | owner | 负责 | 不负责 |
|---|---|---|---|
| 接入 | handler / orchestrator | `/api/chat`、SSE、会话锁、状态读写、trace | 推理和资产选择 |
| 路由 | RouteAdvisor / Policy Gate | 意图、领域、槽位、确定性纠偏 | 最终执行方案和成文 |
| 主控 | Manager | 对话承接、焦点解析、`ExecutionPlan`、follow-up 策略、通用直答、最终 compose | 开放式 ReAct 循环、任意工具选择、自由计算命理确定性事实 |
| 确定性执行 | Prefill / ToolRunner | artifact 准备、所有 registry 工具的统一执行入口、参数校验、超时、重试、错误分类 | 语义路由或最终解释 |
| 领域 | specialist runner(s) | 限域分析、受控检索、领域结果 | 最终答复权和跨对象猜测 |
| 输出 | final guard / SSE bridge | 最终合同校验和事件输出 | 替代 prefill 的缺失资产检查 |

`ApprovedRoute` 不是执行合同，`ExecutionPlan` 才是。`RequiredArtifacts` 是迁移兼容投影；实际校验使用带 owner、subject、历法规则的 `ArtifactRequirement`。

## 后端目录与依赖

### 依赖方向与禁止项

当前主要依赖方向为 `handler/orchestrator -> supervisor -> route contract`，以及 `handler/orchestrator -> runtime -> state / tools / bounded specialists / repair / llm`；输出桥接只消费 runtime 结果和合同，trace 只消费各 owner 的观测事件。跨层调用必须通过窄 DTO 或明确合同，不以共享内部状态代替边界。

- `supervisor` 不得反向依赖 `runtime`，尤其不得依赖 runtime 的模型调用、模型 transport 或 retry 决策。
- 模型 client、能力归一、transport timeout/retry 和相关错误合同已收敛到 `backend/internal/llm/`。
- `specialist` 不得依赖 `Manager`、路由策略、Session owner、SSE bridge 或 final compose；`runtime` 只能通过 bounded runner 消费领域结果。
- `final guard`、SSE bridge、trace 和 repair 不得反向决定路由、资产选择或领域语义；`ExecutionPlan` 不得依赖具体模型实现。
- `backend/internal/specialists/bazi/graph` 继续保持不依赖 `internal/runtime`；domain DTO 不依赖 runtime。任何新反向 import 都是迁移阻塞，不通过增加 adapter 绕过。
- `backend/internal/specialists/qimen/domain` 只允许保留 typed 盘面和纯符号合同；工具参数、`qimen-go`、Session、trace、SSE 和 map payload 适配留在外层。
- `backend/internal/specialists/qimen/application` 可承载不接触 runtime/SessionState 的问事合同和 prompt projection；它只能接收窄 DTO/旧 payload，不得拥有模型、工具、Session 写回或传输副作用。
- `backend/internal/specialists/qimen/adapter` 负责 `qimen-go` 排盘、工具参数校验、旧 map payload 恢复和 specialist 静态配置；工具实现不得直接依赖 runtime/state/Session/trace/SSE/LLM/MCP。
- `backend/internal/specialists/ziwei/application` 可承载不接触 runtime/SessionState 的 prompt projection；它只能接收窄 map payload，不得拥有模型、工具、Session 写回或传输副作用。
- `backend/internal/specialists/ziwei/domain` 只承载不依赖历法库的星曜值对象、常量、五行局/宫名/起紫微、年时定位和十二神排布规则、索引结果、索引辅助和主星排布；不得依赖 `lunar-go`、工具参数、旧 map payload、runtime/state/Session、模型、MCP、trace 或 SSE。
- `backend/internal/specialists/ziwei/adapter` 负责 specialist 静态配置、`lunar-go` 绑定的历法/宫位/月日定位、完整紫微排盘/流年工具和旧 map payload 恢复；算法工具不得直接依赖 runtime/state/Session/trace/SSE/LLM/MCP。真太阳时偏移和版本由中性 `internal/calendar` 提供，不依赖八字工具包。

### 按问题查代码

| 想核对什么 | 入口 |
| --- | --- |
| 何时直接查盘、何时需要路由审批 | [会话入口](../backend/internal/orchestrator/orchestrator.go) · [本地查值条件](../backend/internal/runtime/local_fact_route.go) |
| 这轮走普通对话、分题，还是领域执行图 | [执行分支](../backend/internal/runtime/executor_entry.go) · [执行计划](../backend/internal/runtime/manager_plan.go) |
| 两个人的资料如何分开，补资料后怎样接回原问 | [分题绑定](../backend/internal/runtime/assignment_binding.go) · [待答记录](../backend/internal/state/pending_request.go) · [续答与交付](../backend/internal/runtime/assignment_turn.go) |
| 谁排盘、谁选专家、谁核验输出 | [资产准备](../backend/internal/runtime/executor_prefill.go) · [领域注册](../backend/internal/container/container.go) · [逐题核验](../backend/internal/runtime/assignment_wave.go) · [最终保护](../backend/internal/runtime/final_guard.go) |
| 改模型重试或修复次数 | [模型调用重试](../backend/internal/llm/model_retry.go) · [候选修复策略](../backend/internal/repair/policy.go) · [修复预算](../backend/internal/repair/budget.go) |

## Manager 自主性边界

- 当前 Manager 是 L2 工作流主控 + 定向 L3 编排器，不是 L4 autonomous agent，也不持有完整 ReAct 工具循环。
- Manager 的推理边界是：会话焦点、资产选择、追问策略、执行计划、通用术语直答，以及基于 specialist 输出的最终综合。
- 领域推理留在受限 worker 或八字 authority-first graph 内：specialist 可按配置工具调用；纯八字链路用证据规划、条件反思、静态/动态综合和合同审计。
- 综合领域或多工具问题由 Manager 生成多域 `ExecutionPlan` 处理：一个计划可包含多个 `ArtifactRequirement` 和多个领域 runner，Prefill/ToolRunner 先准备可复算资产，领域 runner 返回结构化结果，Manager 只做跨结果选择、冲突解释和最终成文。
- 多工具执行不是开放式 ReAct：Manager 不在运行中自由发现和调用任意工具；如需根据中间结果追加步骤，必须建成显式图节点或受控的 plan-review 节点，并把新增 requirement、工具来源、终止条件和 eval 覆盖写入合同。
- 若未来提升 Manager 能力，优先增加“计划审查/结果选择/缺口追问”这类有合同的节点；不得直接让 Manager 绕过 `ExecutionPlan` 自由调用领域工具或改写领域事实。

## 资产合同

```mermaid
flowchart LR
    S["Subject"] --> P["ProfileRevision"]
    S --> C["Case"]
    P --> D["DomainAsset"]
    C --> D
    D --> F["ActiveFocus"]
    F --> R["ArtifactRequirement"]
    R --> PF["Prefill"]
```

- `Subject` 是咨询对象；`ProfileRevision` 是出生资料的可追溯修订；`Case` 是一次独立问事。
- 八字、紫微本命盘绑定 `ProfileRevision`；奇门盘绑定 `Case` 与起局时刻。
- `ActiveFocus` 只表示本轮焦点，不替代历史资产。存在多个候选且用户指代不唯一时，Manager 必须澄清。
- `InterpretationAsset` 绑定其输入命盘。follow-up 只能复用当前精确资产的解读，不得跨对象、资料版本或 Case 复用。
- 旧 `SessionState.BaziResult / QimenResult / ZiWeiResult` 仅是活动资产的兼容投影，不是事实存储主源。

## 一轮执行

```mermaid
flowchart TD
    U["用户消息"] --> H["POST /api/chat"]
    H --> L{"已有本人八字盘，且只查日主或四柱？"}
    L -->|是，无待答项| E["Executor"]
    L -->|否| R["路由审批与策略校验"] --> E
    E -->|普通对话| C["直接答复或按需检索"]
    E -->|分题或待答| A["绑定对象、执行并逐项核验"]
    E -->|领域计划| G["预检、按需准备命盘、派发与汇总"]
    G --> F["图返回后校验最终结果"]
    C --> S["SSE 正文与结束事件"]
    A --> S
    F --> S
```

以下步骤说明需要进入领域执行图的一轮。普通对话、单字段查值和分题的具体条件见[路径对照](#本轮问题如何选择执行路径)。

1. RouteAdvisor 接受含有效工具调用的模型输出，包括正文为空的调用。工具格式不兼容时可以改用文本路由，模型名称、权限等明确的请求错误直接结束本轮。未取得路由时，用户收到服务错误，追踪标记为 `error`；取得保守路由并继续执行时标记为 `degraded`。正常资料澄清仍由 Policy Gate 和 Manager 处理。
2. Manager 解析对象、资料版本、Case 与需满足的 `ArtifactRequirement`，然后生成 `ExecutionPlan` 和 `ExecutionSnapshot`。
3. Preflight 会将出生资料中的常见性别表达归一为“男/女”；无法识别时先短路追问，绝不把无效性别传给排盘工具。Prefill 只按精确 requirement 准备命盘。
4. `orchestration` Graph 先执行 prefill；缺失资产按 bounded budget 回到 prefill，不能让 worker 猜测资产。
5. `dispatch_batch` 对 pending domain 做并行 fan-out/fan-in；成功 domain 不会在 primary 重试时重跑。
6. 纯八字单域在 dispatch 的 bazi step 内进入 `bazi_deterministic` 内部 Graph；混合域保留 primary/support 汇合。
7. Graph 返回 raw result 后，Executor 执行 final guard，再发送唯一最终 `text`；Orchestrator 最后发送 `done`。

Run Inspector 是聊天页内唯一排障入口：后端在每轮结束时发送 `run-inspection` component，由本地 `TurnTrace` 投影出白名单 span、诊断结论和 runtime 摘要。旧 `process-panel / debug-trace / execution-tree` 前端展示链路已下线；原始追踪仍以 `TurnTrace` 和 OTel/Langfuse 为深挖来源。

全量 trace 不进入 SSE 主链。聊天页只在本地 debug 模式下通过 `GET /api/debug/traces/:trace_id` 懒加载持久化的完整 `TurnTrace`；接口仅在 `DEBUG_HTTP=1` 时注册，数据来源依赖 `DEBUG_TRACE=1` 写入 `logs/traces/`。前端 Raw Trace 默认折叠 `user_message`、`input.value`、`output.value`、prompt preview 等敏感字段，需要手动切换才显示。

## 领域执行

### 八字

八字单域采用 `bazi_deterministic` Graph：`bootstrap -> decide_next -> analysis_plan/evidence/static/lifetime_dayun/dynamic/repair/recover/render`。Graph 编译、Pregel 循环、下一动作、预算和终止位于 `backend/internal/specialists/bazi/graph/`，且不依赖 `internal/runtime`；runtime 仅适配既有模型、检索、SSE 和 trace 能力。四柱、大运顺逆、起运时刻、交运边界等确定性事实来自 Go 工具；LLM 只能解释结构化结果。

路由在已有的一次语义判断中，可用 `policy_hints.bazi_topic_only` 标出用户只问本命专题。例如选科和学习习惯都可走同一条专题路径。已有的问题原文仍负责绑定年份，取值为假或缺省时沿用八字规划器的判断。这个提示只随本轮请求传递，无需改会话文件或客户端。检索规划节点单独接收选书、查询及检索预算规则，解读节点继续使用完整的判读规则。模型输入使用紧凑 JSON，同一来源的原句可标注多个主题，片段和冲突仍单列。普通专题展示沿用静态综合的格局定性，定性待决时将格局解释标为条件判断，并可展示同轮已检索的书章原句。引文若只举与本盘日主或月令明确不符的盘例，展示层会将其过滤。

#### 结构化输出合同

八字注册四份模型输出 Schema：`evidence_plan`、`static_synthesis`、`lifetime_dayun_synthesis` 和 `dynamic_synthesis`。代码在 `analysis_plan` 选择执行范围。模型返回的 JSON 先按对应的 Draft-07 Schema 校验，再严格解码并核对领域引用。例如，静态结果的四条判断分别标出主轴、强弱、调候、格局，另有主格、成局路线和子平定性三个字段。[Schema 注册](../backend/internal/specialists/bazi/adapter/structured_schema.go) · [解码与校验](../backend/internal/structured/registry.go)

模型传输重试与候选内容修复分别计数。候选格式、引用或方法不满足合同时，只重做相应节点；同一阶段和整轮默认最多各修复两次。确定性工具或资产本身互相矛盾时停止。路由的文本降级使用独立 Schema。[修复策略](../backend/internal/repair/policy.go) · [路由 Schema](../backend/internal/supervisor/schemas/supervisor-text-fallback-draft-07.json)

八字 V2 是当前唯一确定性内图：`bootstrap -> decide_next -> analysis_plan -> decide_next -> evidence_action -> validate_evidence -> decide_next -> static_judgment -> contract_check -> decide_next -> dynamic_judgment -> contract_check -> decide_next -> render`，repair 和 recover_facts 是显式分支。`analysis_plan` 只由代码选择有限模板，不产生模型调用；`evidence_action` 由独立证据规划模型根据用户问题、命盘事实和本轮范围生成最多两条古籍查询，静态首条查询优先核对子平成格条件；首次检索成功但没有可用原文或材料高冲突时，才允许一条补充查询，一次八字取证最多检索 3 次。空结果、超时、服务故障和低质量材料都归一为空 `EvidenceBundle`，不触发事实降级或主任务失败。`static_judgment` 是唯一静态模型裁断；`dynamic_judgment` 只允许引用 runtime 已绑定的当前大运和流年；`contract_check` 只校验并写 failure，repair 是否可调用由共享 `internal/repair` policy 决定。排盘、藏干层级、透干、受力、官星透藏、调候火状态、大运边界和关系属于可复算事实，由 `specialists/bazi/domain` 的事实胶囊提供给类型化语义策略，runtime 只做状态适配；年龄授权范围也由该 domain 计算。静态 DTO 为四个固定槽位提供受长度约束的短裁断和已声明的 `fact_ref`、`claim_ref`，并以三个格局字段给出主格、成局路线和子平定性；不接收原局 `relation_ref`、自由边界、限制或推理文本。主轴或格局路线若反转确定性强弱，静态阶段按既有 facts-only 恢复合同降级；调候火的有效性未知时，投影仅展示待确认边界。动态 DTO 可额外引用已绑定岁运关系，且只校验模型实际裁断的当前 period。renderer 只转写已验证投影；动态 facts-only 仅呈现已绑定当前大运或未定位边界，不把全量大运目录作为动态解读，并在最终文本出口删除内部引用语法，不重新裁断。

八字内图的节点、状态和转移见[领域图](../backend/internal/specialists/bazi/graph/graph.go)，运行时外图见[单轮编排](../backend/internal/runtime/orchestration_graph.go)。

本命、全程运路与当前阶段是三个只读下游边界。静态层保留主轴、强弱、调候、格局取用及其依据；格局另以“主格、成局路线、子平定性”三个字段展示，不再维护九维或九级层次合同；最终强弱视角下方附“喜神、用神、忌神”确定性状态，缺失时显示待定，不由模型补算。`lifetime_dayun_judgment` 必须覆盖全部已计算大运，并只输出其对本命结构的补、助、损、破；`dynamic_judgment` 继续只裁断当前大运的 `current_period_realization`（修复、助力、维持、扰动、压制）和流年走势。后两层不得改写本命，当前层不得改写全程逐运或总评。最终报告先以本命总览收束主轴、格局定性与限制，再依次展开静态视角、全程运路和当前应期，避免重复同一岁运结论。

大运合同必须保留出生分钟、顺逆和顺逆依据、起运时刻以及每步日期边界。流年判断优先比较真实交运日；缺少时间边界的历史资产才可回退虚岁区间。动态层可解释标准关系触发，但趋势和吉凶只能来自动态 synthesis；Go runtime 不按固定分值自动生成“承托/压力/结构承接”。当前运缺失时可按保留的日期边界回补，仍无法定位则明确标为未识别，不能猜测某一步为当前运。

### 奇门与紫微

奇门和紫微使用同一 Manager/Prefill/ToolRunner 边界。奇门新问事必须新建或选择正确的 `Case`，不能覆盖此前问事盘；紫微本命盘按资料版本隔离。

奇门的盘面类型与符号校验在 `specialists/qimen/domain/`，问事时间和单盘择时说明在 `application/`，排盘工具和普通解读委托在 `adapter/`。紫微的星曜与定位规则在 `specialists/ziwei/domain/`，给专家使用的盘面投影在 `application/`，历法换算与排盘工具在 `adapter/`。[奇门执行入口](../backend/internal/specialists/qimen/adapter/runner.go) · [紫微盘面投影](../backend/internal/specialists/ziwei/application/prompt_projection.go)

近期运势和问事的规范分类由 `ConsultationKind` 固定为四类：

| 分类 | 主线 | 复核 / 安全边界 | 奇门 |
|---|---|---|---|
| `period_fortune` | 本轮采用的出生盘方法 | 复核仅在用户要求跨方法时执行 | 不参与 |
| `event_question` | 奇门 | `ProfileRequirement=none` | 本轮提问时间起新 Case 盘 |
| `health_risk` | 本轮采用的出生盘方法 | 保留 `health_observation` 安全边界 | 不参与 |
| `natal_chart` | 用户明确点名的方法 | 不自动扩域 | 不参与 |

`event_question` 的 `qimen_case_chart` 必须由 Manager 绑定到当前 Case；`Case.EventTime`、`TurnContext.QuestionTime` 和 payload 的 `question_time` 相同，OwnerRef.Kind 必须为 `case`。Prefill/ToolRunner 是唯一的奇门排盘入口，运行时和 Eino 适配器只暴露 `question_time`，Qimen specialist 只接收当前 Case 盘、问题文本和结构化问事事实，不接收 profile、出生历史或完整会话上下文。

阶段运势的 `DynamicFacts` 是本轮 Prefill 的临时能力投影，不是持久化资产；只有目标时点匹配的确定性事实才能标记 `ready`。流月尚未实现时固定为 `unavailable/degraded`，由 Manager 仅在 `ExecutionPlan.Route.Slots.TimeScope` 明确存在时明示缺口，模型不得补算。没有明确时间范围的静态或结构追问，即使动态事实状态不可用，也不得把流年/流月缺口追加到最终文本。健康类免责声明由 final guard 强制追加，不由 prompt 或 renderer 负责。

### 检索

`knowledge_catalog` 用于目录意识，`knowledge_search` 返回供模型参考的证据片段，并可附带一段完整、短小的 `quote` 供最终引用。知识库不承担最终解释或主轴、层次、暗合路线的前置条件；八字在排盘与分析范围就绪后由独立证据规划模型生成最多两条受限查询，初检无可用原文或材料高冲突时才允许一条补充查询，一次八字取证最多检索 3 次。adapter 向综合模型注入至多两段短引文，优先使用 `quote`，旧服务未提供时兼容原证据片段。指定古籍的检索结果只接受章节级原文，目录、书籍首页和元数据摘要在知识库路由与八字 adapter 双重过滤。检索不可用时只记录 trace，正常命盘裁断继续输出。命中且通过短引文过滤的内容在最终报告展示为“古籍参照”，只说明取法，不生成新结论。

## Follow-up 与恢复

- `ExecutionPlan` 明确选择 `direct`、`reuse_artifact` 或 `rerun_specialist`；preflight、renderer 和领域 graph 不再次暗判。
- 通用术语解释可由 Manager 直接答。查日主、四柱或紫微命宫宫支与主星时，Manager 绑定当前对象及资料版本的命盘，缺盘先排，再直接读取请求的字段。需要解释这些事实时才进入相应领域分析。
- 八字普通结构追问的 `直接回答` 按已验证字段回退：优先使用 `TopicDirectAnswer`，缺失时依次使用 `PatternOutcome`、`MainAxis`、`TopicFocusAnswer`；只有这些字段和适用的动态结论都不存在时，才允许输出“未形成直接裁断”。缺少专用 topic 字段本身不等于没有裁断。
- `timing_reason` 属于动态追问，直接回答优先使用当前动态趋势；它与普通结构追问的静态回退规则分开，不能互相覆盖。
- 动态事实缺口提示属于展示边界，不是静态合同失败：只有执行计划带明确 `TimeScope` 时才追加 `unavailable/degraded` 说明；静态追问不得因为缺少流年/流月事实而改变主线结论或追加无关提示。
- cheap gate 只复用窄范围同域普通追问，必须写入 `decision_source`、`gate_reason` 等观测信号，不能成为第二套路由器。
- 会话恢复时加载当前 session 和最近一轮展示态；`ExecutionSnapshot` 是 `RunInspection` 根 span 运行时摘要的来源。
- 共享 repair 分类、策略和预算位于 `backend/internal/repair/`；runtime 直接引用共享类型，旧兼容别名已删除。八字 Graph 控制已拆入 `backend/internal/specialists/bazi/graph/`；事实胶囊、年龄授权和引用目录 DTO 位于 `backend/internal/specialists/bazi/domain/`；`specialists/bazi/presentation` 只消费领域层已核验的 `FinalReplyInput`。catalog allow-list、合同、recovery 和领域结果到 presentation 的映射不能绕过 Manager-owned `ExecutionPlan`、Prefill 或 final guard。

## 适用范围

- 应用面向本地开发和演示，当前部署说明覆盖单机运行。
- Langfuse v3 的 Experiments/Evals UI 不是主评测流程。
- 多对象比较限于已绑定人物和资料版本的分题，有缺失时保留已核实的部分。
- 工具的超时和重试由 ToolRunner 处理；领域如何解释结果由相应的 specialist 负责。

## 核心入口

- 路由：`backend/internal/supervisor/approved_route.go`、`cheap_gate.go`、`adk_engine.go`。
- 主控：`backend/internal/runtime/manager.go`、`execution_plan.go`、`orchestration_graph.go`、`orchestration_graph_loop.go`、`executor_entry.go`、`executor_prefill.go`、`executor_tools.go`。
- 资产：`backend/internal/state/session.go`、`assets.go`、`backend/internal/runtime/artifact_resolver.go`。
- 工具：`backend/internal/tools/contract.go`、`registry.go`、`runner.go`。
- 八字 Graph：`backend/internal/specialists/bazi/graph/graph.go`；domain 事实、年龄授权、引用目录、文本归一和大运事实合同：`backend/internal/specialists/bazi/domain/`；模型、检索、Graph 节点和 schema 适配：`backend/internal/specialists/bazi/adapter/`；用例投影：`backend/internal/specialists/bazi/application/`；最终展示：`backend/internal/specialists/bazi/presentation/`；确定性工具：`backend/internal/tools/bazi/`。runtime 只通过 `SpecialistServices` 注入共享模型、工具和事件能力，不持有八字专用 runner。
- repair：`backend/internal/repair/`。
- 验收：`docs/acceptance-criteria.md`、`eval/README.md`、[当前聊天冒烟集](../eval/datasets/regression/chat-smoke.json)。
