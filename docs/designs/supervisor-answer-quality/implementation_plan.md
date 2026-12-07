# Plan/Supervisor 回答质量实施方案

本方案承接[已评审的技术方向](design_draft.md)。目标是让用户的对象、问题和表达要求从路由进入答复，并用实际可见正文衡量是否完成。先复用已有主控、问题清单和逐题核验。整轮检查先离线运行，线上触发和补答策略以留出集结果为依据。

2026-12-07 已依下列顺序实施。后文“五题专项实测”记录修复前的 v3 基线。本次新增的合成会话先冻结再回放；同一组会话的首次盲评、调试失败、修复后复测和调用代价均可分别复核。全量离线检查找到了 6 项未披露遗漏中的 2 项，两次补答均未取得足以补齐原问的依据，整轮检查继续用于离线诊断。[本次验收及可复核原答](../../../eval/reports/2026-12-07-supervisor-acceptance/README.md)

本页保留下述基线和当时的实施顺序。同题后续复测及仍未交付的场景见[复查记录（本地报告）](../../../eval/reports/2026-12-07-supervisor-acceptance/followup/README.md)，当前状态见[项目进度](../../../PROGRESS.md)。

## 已有基础与本次完成

| 环节 | 当前事实与实施落点 | 状态 |
| --- | --- | --- |
| 对象和续答 | 路由审批与 `assignment_route.go` 保留候选对象，`PendingRequest` 保存原问、首次提问时间和待答项，`prepareAssignedTurn` 恢复。 | 已有固定回包和聊天入口回归；新措辞的准确率待测。 |
| 背景和表达 | `sharedReadingContext` 原先只给同一对象、同一问题的多方法综合分发背景。单个阅读任务现也能获得已确认属于本人、且与原摘要逐字对应的近邻背景；表达要求继续从该项的 `Style` 传递。 | 已完成固定回包的执行器与聊天入口测试；真实模型结果见本次对照报告。 |
| 逐题核验 | `assignment_wave.go` 的 `candidateItem` 把单题问题、背景、风格、候选和已绑定的来源送入 `assessParts`；`supported` 复核逐字引用。 | 已覆盖单项只有表达不合格时的有据改写。改写复核纳入原有两次核验预算。原问中未拆出的要求仍需离线核对。 |
| 整轮检查 | `run_answer_quality_judge.py --mode completion` 对照相关前文、当轮原问与完整可见正文，输出逐项状态和原文依据。 | 主判沿用现有 `evidence`。逐项完整性只辅助定位漏答，尚待独立留出集校准。 |
| 前置回放 | `run_langfuse_eval.py` 在保存正文时记录前置答复，可按题目配置前置结果检查，前置不满足时停止该题。 | 已实现并测试；资产是否就绪仍需核对 trace 和会话。 |

背景只在原问中存在且能与该轮摘要对应时传递。补资料恢复时没有可靠的原始摘要，继续保留原问和待答项，背景归属不清时不拼接其他人的经历。单题的旧资料及人物归属保持现有解析逻辑。

### 五题专项实测

同一轮真实回放中，三个需要先排盘的用例都得到四柱，五题均通过技术检查。“她”先触发选人，“豆豆”续答只问所选对象，本人日主查为辛金。单专家将背景里的“最近”带进预测时期，回答仍用了多段术语。双专家题的实际会话记录显示，八字和紫微均被逐题核验标为 `partial / missing`，依赖两份解读的建议因 `dependency` 被阻止。用户看到了缺口说明，没有收到明日建议。下一轮应分别验证背景时间在路由中如何绑定，以及两份专家候选在哪一步失去可用依据。[逐题正文](../../../eval/reports/2026-12-07-conversation-quality/conversation-quality-v3-final-replay.json)

评阅“豆豆”时，初版评分条款没有写清排盘性别须单独填写，模型把询问性别算作重复。另一次评阅只凭局部白话接受了单专家整篇答复。专项现要求主要判断和理由都能读懂，并区分用户描述背景的“最近”和主动询问运势。复评只改这两题的评分条款，按快照核实输入相同，沿用同一份回放。现有资料解析和回归用例均要求单独填写性别。[资料归属测试](../../../backend/internal/supervisor/live_route_regression_test.go) · [评分时对照的原题集](../../../eval/reports/2026-12-07-conversation-quality/conversation-quality-v3-dataset-at-replay.json)

按修订后的条款，同一批原答的交付结果为三题通过、两题失败，三条评分对照均符合预期。双专家题没有给出两份解读和建议，交付缺口可以从正文核实。评分模型还将该题判为事实失败，理由是已有八字字段。四柱只能核实盘面，无法证明这些字段足以支持带人建议，此项事实判定保留人工复核。五题用于回归，整体准确率仍待独立样本验证。[事实与交付评分](../../../eval/reports/2026-12-07-conversation-quality/conversation-quality-v3-evidence.json) · [四道 P1 题的逐项诊断](../../../eval/reports/2026-12-07-conversation-quality/conversation-quality-v3-completion.json)

## 原定实施顺序

1. **冻结基线并补齐样本。** 以 [v1 四题回放](../../../eval/reports/2026-12-07-conversation-quality/2026-12-07-supervisor-quality-implementation.md)和历史记录为调试样本，另按会话建立未参与调试的留出集。[v2 四题快照](../../../eval/archive/datasets/supervisor-answer-baseline-v2.json)供历史报告复核。[当前五题专项](../../../eval/datasets/regression/conversation-quality.json)加入“只回豆豆”，按主体系分级检查事实与交付。带新人和查日主题先用同一份合成资料排盘，前置正文出现指定年柱和日柱后才发送下一问。覆盖两人指代、明确选人、补资料、换题、跨年恢复、单题表达、两方法及建议、查值和已披露缺口。每题记录相关前文、原问、最终答复、对象、年份和要求，按会话分组，避免改写题进入不同集合。留出集的全部轮次先由评阅者标注，再查看模型检查结果。当前五题包含历史问题及其改写，不能作为独立留出集。
2. **检查真实路由是否漏拆。** 使用同一组题的聊天入口回放，核对 `Approve`、`groundAnswerParts` 输出和最终正文。已知昵称历史模型回包已有回归，先复现新输入，再按错误发生的最早环节修复。验收包括“她”只问选哪位、“豆豆”恢复原问题，以及明确换题时不恢复旧问题。不能按已生成的任务数判断原问是否完整。
3. **补齐恢复和单题路径的上下文。** 核对 `PendingRequest.Question`、`AskedAt`、`Parts` 和 `Delivered` 在磁盘重载后的来源。只从能确认归属的原问和已保存任务恢复背景与风格，不能把补资料的本轮摘要当作原问。若现有字段不足以安全识别背景，先补对应可复现测试并明确兼容旧会话的处理，再确定具体修改；当前没有新增持久字段的依据。逐题执行和非 `AnswerPart` 单题直达路径都要通过聊天入口覆盖。
4. **按最终答复验证。** 对分题核验和交付分别检查原问、实际发送正文、对象、年份及证据。单题已可直接交付时避免增加调用；用户要求通俗解释时，使用现有分题的风格字段和有界补答。只有取得可复核的依据才生成综合建议，失败时保留可交付部分并说明缺口。针对未拆出的遗漏先离线试一次有据补答，检查新内容与原本正确内容。
5. **比较整轮检查的收益和代价。** 留出集同时保留基线、按需触发和全量检查的判定，触发条件从原问与必要前文识别，不依赖已拆分项数。分别报告未披露遗漏的检出与漏检、已完成轮次的误拦、实际尝试中的有据补答、原答被改坏、检查失败、调用量和等待时间。把必要澄清计入本轮完成，把已披露缺口单独统计。按同一批原答比较；没有端到端在线实验时，只报告串行等待估计。

## 验证和运行

```sh
go test ./backend/... -count=1
python3 -m unittest eval/runner/test_run_langfuse_eval.py -v
python3 eval/runner/run_langfuse_eval.py --local-trace \
  --server-url http://127.0.0.1:18081 \
  --dataset-path eval/datasets/regression/conversation-quality.json \
  --timeout-seconds 180 --include-response \
  --report-path eval/reports/current/conversation-quality-replay.json
python3 eval/runner/run_answer_quality_judge.py --mode evidence \
  --dataset-path eval/datasets/regression/conversation-quality.json \
  --current-report-path eval/reports/current/conversation-quality-replay.json \
  --report-path eval/reports/current/conversation-quality-evidence.json
python3 eval/runner/run_answer_quality_judge.py --mode completion --tier P1 \
  --dataset-path eval/datasets/regression/conversation-quality.json \
  --current-report-path eval/reports/current/conversation-quality-replay.json \
  --report-path eval/reports/current/conversation-quality-completion.json
```

在线回放须启动当前源码构建的调试后端与知识库，使用合成资料和独立会话。模型评分只作为辅助发现，不代表命理专业正确，也不代表补答成功。评测输出需按项目约定存储和脱敏；真实记录使用前确认授权。各项实测结论以本次报告为准。

现阶段不改变公开接口、会话字段或专家角色。未来如果真实回放证明现有数据无法支撑恢复，先记录字段来源、旧会话兼容和写入时机，再决定是否需要新增。部署和线上触发策略尚待留出集与调用成本证据。
