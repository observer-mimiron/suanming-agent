# suanming-agent 后端目录重构 · EGM 完整评审

2026-12-07 · 评审对象为[项目技术方案](../../plan.md)及其直接引用的七份本地材料。

**建议保留目标架构，补齐迁移方案后再动代码。** 评审支持一个 Go 后端保留一个咨询主控，专家各自维护专业规则和内部流程，模型连接、知识检索、会话落盘和观测分别归入基础设施。现有代码里已经有专家入口、工具注册和会话存储可复用。真正会影响实施的是，旧代码的几项职责仍共用同一套执行器和会话对象，搬到新目录时必须明确谁调用、谁可以改数据、怎么证明行为一致。

## 优先处理

| 优先级 | 决定与时机 | 交付或验收依据 |
|---|---|---|
| 🟡 A1 原版收尾与回退 | 原版开发继续。等旧功能收尾，再从选定版本同步已有的独立重构目录，记录源码版本、二进制哈希和对照样本。把方案第 105 行的“原检出目录”改成两处目录的实际用途。 | 每批可指向一份独立提交或补丁及其起点。在重构目录试退一批后，能复现该批之前的结果。原版继续开发的内容仍可逐项核对。 |
| 🟡 A2 咨询流程的调用方向 | 拆执行器之前，分别画出一次字段直查和一次跨专家分题。标出本地路由、顾问和准入的条件，谁启动共享执行图，谁派发、收集结果，谁有权提交本轮会话。写清直接查询规则与调用专家的适用条件。 | 维护者能从“问我的日主”和“同时问八字与奇门”分别走到结果；能解释分题尚未全部成功时，哪些候选结果允许交付。两条路径沿用各自现有分支。 |
| 🟡 A3 咨询领域与旧会话格式 | 以“给女儿更正生日，切回本人”为例，走一遍人物、资料版本、当前选择及旧盘字段。标出权威数据、临时副本、写回点，以及哪个包负责读写旧格式。 | 演示旧快照在哪一步恢复、女儿的新版本如何生成、本人原有盘如何保留。用同一份合成快照做新写旧读，核对两人的归属。 |
| 🟡 A4 可重复的新旧程序对照 | A 批固定基线时，将独立运行目录、合成会话、固定回包和启动步骤写成可执行说明。明确测试进程内的回放与独立二进制各能证明什么。 | 两个程序从同样的输入起步，记录事件次序、工具和专家调用次数、会话结果。另用一条连续链路完成“旧版写 → 新版读并写 → 旧版再读”。原程序与新程序都只接触演练副本。 |
| 🟡 A5 批次验收判定 | 将 `TestDeliveryRephrasePreservesPreviousPartialAnswer` 纳入分批筛选，逐项核对列出的测试确实运行。将 E 批退出条件写成可判定的要求。 | 指定的离线行为、构建及依赖检查应通过。对随机 ID、时间戳按格式和引用关系比较，在线模型按业务断言判定，另记已知差异及其处置。 |
| 🟡 A6 文件和临时适配的去向 | 现有 38 包清单适合作为总表。旧版收尾后，在各批启动前按实际版本补实涉及的源文件、白盒测试、提示词、schema 和路径消费者。拆分包需明确接口、临时转发的最后使用者和删除条件。 | 在开始该批前，能指出哪些文件创建、修改、移除，以及哪条命令验收这批变更。优先补齐 `runtime` 和 `state` 的一对多迁移。 |
| 🟢 A7 主文档的用语 | 首次出现“资产”“问事”“主辅专家”时加简短定义或就近链接。在“按文件名前缀拆包会产生依赖环”处引用实例，或明确这是风险。 | 新维护者只读主文档就能复述关键场景；架构说明能区分源码已证实的问题和未来拆包的风险。 |

🔴 没有发现需要推翻整体架构的阻断项。🟡 表示应在表中对应批次前解决。关于文件清单，EGM 的完整实施标准要求逐文件列明变更；旧版仍在开发，分批锁定清单是本报告建议的做法。当前方案尚未达到该实施标准。

## 三项证据

**分题会重新进入同一张执行图。** 旧实现先准备分题，再运行共享图；图节点又调用分题的派发与核验。父包禁止被子包反向导入只是依赖约束。新设计仍需指明这一圈调用在哪个位置组装、由谁提交结果。现有会话入口先取锁、克隆状态，执行成功且上下文有效时才尝试保存。[分题入口](../../../../backend/internal/runtime/assignment_turn.go#L352) · [图节点](../../../../backend/internal/runtime/orchestration_graph_loop.go#L212) · [咨询入口](../../../../backend/internal/orchestrator/orchestrator.go#L54)

**更新指定人物的资料会同时触及领域数据和旧会话表示。** 现有方法先处理历史格式，再通过会话副本更新指定人物的资料版本，按当前选择决定是否刷新显示。若把同一份人物或盘信息分别留在两处可写对象中，更正、切人和重启后都可能出现不同结果。这里指出的是迁移风险。[资料更新代码](../../../../backend/internal/state/assignment_assets.go#L11) · [现有数据模型](../../data-model.md)

**验收文档的两项缺口可以直接定位。** 现有 HTTP 测试能注入固定回包。独立服务则从工作目录解析项目根，使用该根下的会话目录并创建配置指定的客户端。指南需要交代独立运行时怎样隔离数据、提供可重复的回包。另经静态核对，分批筛选正则漏掉了已列出的“改写上一轮部分答复”用例，这个用例仍然存在。[测试替身](../../../../backend/internal/handler/live_replay_test.go#L29) · [服务装配](../../../../backend/internal/container/container.go#L125) · [验收指南](../../quickstart.md#2-每批执行对应的离线场景) · [改写回归](../../../../backend/internal/runtime/assignment_resume_test.go#L64)

**关于正在开发的旧版本。** 主评审额外核对了 `suanming-agent` 与已有的 `suanming-agent-refactor` 两个目录。核对时两份 `plan.md` 哈希一致，两个目录的 `backend/` 各有 243 个非测试 Go 文件，其中 8 个同路径文件的内容不同，涉及分题绑定、分题派发等。比较只反映当时的内容差异，不判断哪一侧应覆盖另一侧。A1 应在原版收尾后以重新核对的版本为准。

## Traceability matrix

Ten fresh-context reviewer roles covered the five stages in order (2, 1, 3, 1 and 3). Stage 6 used the plan alone. Other stages used the plan and the seven directly linked documents. Source-focused reviewers checked existing code. The source index returned a SQLite memory error, so those checks used targeted source reads. This was a document and source review. It did not run the application, tests or live model calls. Prior test results cited by the design belong to its earlier baseline.

The first column identifies each raw finding. S6 labels follow the order of findings in the unedited comprehension report. No raw finding was dropped.

| Raw finding | What the reviewer observed | Action |
|---|---|---|
| [Stage 5](zoom_out_report.md) | Both strategic reviewers found the overall architecture defensible. Existing core mechanisms were confirmed by sampling local source. | Retain the architecture. |
| [S6-1](comprehension_report.md) | A new reader could not separate the current execution path from the proposed one. | A2 |
| S6-2 | Routing advisor, local route and admission handoff were unclear. | A2 |
| S6-3 | Graph callback ownership and writable turn state were unclear. | A2, A3 |
| S6-4 | Project-specific terms lacked nearby definitions. | A7 |
| [Stage 7 design and structure](critic_report.md) | Both accepted the architecture and document structure with the full context available. | Retain the architecture. |
| S7-1 | The prefix-based splitting claim was stronger than its evidence. | A7 |
| S7-2 | The condition for direct domain queries was ambiguous. | A2 |
| S7-3 | The callback sentence left the caller and return destination implicit. | A2 |
| [S8-1](intermediate_zoom_out_report.md) | Source confirms that assignments and the shared graph call into one another through the executor. | A2 |
| S8-2 | Moving methods currently attached to session state needs an explicit ownership and compatibility path. | A3 |
| [S9-R1](implementation_readiness_report.md) | Exact batch destinations and the contracts crossing package boundaries were incomplete. | A2, A3, A6 |
| S9-R2 | The saved-binary equivalence and snapshot round-trip gates lacked a runnable procedure. | A4 |
| S9-R3 | Batch rollback assumed a recoverable source artifact. | A1 |
| S9-C1 | Test-process injection and the real server's working-root behavior leave a gap at the binary boundary. | A4 |
| S9-C2 | File-level change ownership was incomplete. | A6 |
| S9-C3 | A named partial-answer rephrasing test was absent from the batch filter. | A5 |
| S9-T1 | The final exit condition accepted recorded results without specifying which checks must pass. | A5 |
| S9-T2 | The pause condition omitted the allowed normalization and live-model comparison rules. | A5 |
| Additional checkout comparison by the lead | The plan still refers to implementing in the original checkout. The two source trees already differ. | A1 |

**Reviewed baseline.** [Feature specification](../../spec.md) · [Migration map](../../migration-map.md) · [Design evidence](../../research.md) · [Implementation tasks](../../tasks.md) · [Acceptance guide](../../quickstart.md) · [Data model](../../data-model.md) · [Compatibility contracts](../../contracts/compatibility.md)
