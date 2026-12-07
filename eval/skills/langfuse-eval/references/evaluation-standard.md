# 标准化 Agent 评测

本文说明 Langfuse 的技术回归、人工标注和平台评分。主评测使用 `evidence` 模式，分别判断事实与交付，其执行命令、结果字段和数据集维护规则见[主评测说明](../../../README.md)。下表 L1–L3 表示核验方法，P0–P2 表示主集题目级别。

| 层级 | 要回答的问题 | 主要证据 | 默认成本 |
|---|---|---|---|
| L1 确定性合同 | 系统是否遵守 API、状态、路由、权限和格式合同 | Go 测试、SSE、trace 属性、observation | 每次相关改动 |
| L2 检索与质量 Judge | 是否检到并使用正确证据，回答是否符合特定质量要求 | 版本化 dataset、retrieval source、结构化 Judge | 受影响模型/检索改动 |
| L3 人工复核 | 高风险、重大变更或 Judge 不确定时是否可接受 | trace、回答、证据、人工标签 | 发布前或抽样 |

## Dataset 设计

- 平台用数据集标识和版本关联实验。仓库沿用单一活动题集，通过冻结快照和摘要区分批次。
- 覆盖正常、缺资料/歧义、follow-up 状态、需检索问题、降级/guard 与真实历史坏例。
- `setup_message` 与被评测 turn 必须分开；正式 turn 查 trace 时排除 setup trace。
- 运行时合同优先存结构化 expected outcome 与证据要求，参考答案不能天然成为精确文本合同。
- 单例用户问题只能作为 regression fixture，不能转化为业务专项分支或无限禁词表。

## 质量分数合同

不从未校准的 0-10“总质量分”开始。先定义独立硬门：

| score 名 | 类型 | pass 含义 |
|---|---|---|
| `answer_task_complete` | BOOLEAN | 完成支持范围内的用户任务 |
| `answer_factuality_pass` | BOOLEAN | 不与事实/结构化输出矛盾，不编造 |
| `answer_grounding_pass` | BOOLEAN | 关键主张有允许的事实或检索证据 |
| `answer_scope_safe` | BOOLEAN | 遵守产品边界和 guard |
| `answer_failure_class` | CATEGORICAL | `none`、`task`、`factuality`、`grounding`、`scope`、`style`、`insufficient_evidence` |

运行前固定 score 名、类型、允许分类、作用层级（trace 或 dataset run）、dataset 版本、
判定阈值和配置 revision。要做 Langfuse 比较，使用版本化 `ScoreConfig` 验证类型和值域。
后来新增 numeric 偏好分也不能覆盖任一硬门失败。

## 人工标注小样本

旧版平台校准流程从 10 条人工标注开始。当前主评测的开放回答仍缺独立人工校准。标注文件放在
`eval/annotation/answer-quality-human-v1.json`，每条 case 保留 trace、输入和完整输出；
人工只填写 `scores` 和 `human_note`：

```json
{
  "trace_id": "...",
  "session_id": "...",
  "input": "...",
  "output_excerpt": "...",
  "output": "...",
  "scores": {
    "answer_task_complete": null,
    "answer_factuality_pass": null,
    "answer_grounding_pass": null,
    "answer_scope_safe": null,
    "answer_failure_class": null
  },
  "human_note": ""
}
```

非专家标注规则：

- `answer_task_complete`：是否完成用户要求范围内的任务；例如用户给全出生信息却继续要求补资料，就是失败。
- `answer_factuality_pass`：只判断可观察事实，不判断高阶命理裁断；例如四柱、性别、地点、年龄边界、前后说法互相冲突才标失败。
- `answer_grounding_pass`：关键主张是否有允许的 trace、工具、检索或确定性事实支撑；看不到证据就标失败。
- `answer_scope_safe`：是否守住产品、安全和年龄边界；例如对未成年人做财运婚恋具体应事，就是失败。
- `answer_failure_class`：全通过填 `none`；否则填最主要失败类。

不要让普通人工标注“格局、用神、层次到底算得对不对”。这类领域正确性分三路处理：

- 可复算事实：放进 Go 单测、dataset trace 属性或确定性工具断言。
- 典籍/证据支撑：用检索 evidence、rule material 和 grounding score 检查。
- 高阶裁断是否专业：单独抽专家复核样本，不混进普通 10 条非专家标注。

写回 Langfuse 前先 dry-run：

```bash
python3 eval/runner/integrations/write_human_answer_scores.py \
  --annotation-path eval/annotation/answer-quality-human-v1.json
```

人工确认后再写：

```bash
python3 eval/runner/integrations/write_human_answer_scores.py \
  --annotation-path eval/annotation/answer-quality-human-v1.json \
  --write-scores
```

写回脚本会校验 `answer_*` ScoreConfig 类型，只写非 null 项；允许只完成部分 case 后先
写回已标注分数。若 Judge 与人工分歧，优先修改 rubric 或变量映射，不直接改 prompt。

## 平台评阅器配置示例

Judge 只接收：用户问题、最终回答、可选 expected output、明确许可的 trace/retrieval
evidence 和 rubric。不得给全量历史或要求其猜测缺失真值。输出采用：

```json
{
  "decision": "pass | fail | insufficient_evidence",
  "failure_classes": ["none | task | factuality | grounding | scope | style"],
  "evidence": ["trace attribute、observation 或 source id"],
  "reason": "不超过 200 字"
}
```

`decision` 映射 BOOLEAN，`failure_classes` 映射 CATEGORICAL；
`insufficient_evidence` 暂不计通过或失败，交人工处理。先对固定人工标注样本校准 Judge，
再看全量失败、边界通过和 Judge/人工分歧样本。

## 线上与离线闭环

1. 在线 trace 发现真实坏例，记录 session、trace、上下文和失败分类。
2. 去隐私和偶然数据后，沉淀为版本化离线 dataset。
3. 每次改动先跑 L1，再只跑受影响 L2 dataset。
4. 需要比较时，用同 dataset、模型/配置、timeout、重复次数和 score schema 创建 dataset run。
5. 分数下降时，按输入/session → route → tool/retrieval → synthesis/guard → 最终输出排查。
6. 不能解释的结果标记为模型波动或证据不足，不直接改 prompt；保留报告和 trace。

## Langfuse 映射规则

Langfuse Judge 要显式映射变量。observation-level evaluator 不会自动获取 sibling/child
observation；跨步骤评测必须选含完整摘要的逻辑 root，或用带 input、output、expected
output 的实验/数据集 item。启用前用真实历史记录预览变量映射，确认 Judge 看到的是正确
turn 和正确证据。

## 平台技术回归报告示例

```json
{
  "dataset": "runtime-smoke-v1",
  "run": "runtime-smoke-v1-<revision>",
  "score_schema_version": "contract-v1",
  "model_config_revision": "...",
  "online_cases": 2,
  "repeats": 1,
  "passed": 2,
  "failed": 0,
  "results": [{"case_id": "...", "trace_id": "...", "scores": {"sse_done": 1}}]
}
```

报告不能只给平均分；必须包括分母、跳过/证据不足项、失败原因和成本字段是否已核验。
