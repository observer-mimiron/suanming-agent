# Agent 评测

主评测使用 [agent-eval.json](datasets/agent-eval.json)，共 100 题。P0 核心咨询 50 题，P1 追问、更正和综合任务 30 题，P2 历法边界、资料不足和古籍命例 20 题。本轮同答重评、全量重跑与逐题复核见[本地验收报告](reports/2026-12-07-eval-repair-rerun/README.md)。

聊天冒烟从仓库根目录运行 `make regression`。脚本用 Python 的 POSIX 文件锁防止并发回放。默认从 Langfuse 读取追踪；设置 `AGENT_REGRESSION_LOCAL_TRACE=1` 可在启用本地调试追踪的服务上运行。冒烟报告默认写入 `/tmp/suanming-agent/runtime-smoke-report.json`，可用 `AGENT_REGRESSION_REPORT` 指定路径。主评测的回放和评分则写入下文的 `reports/current/`。

## 目录契约

主评测只维护 `datasets/agent-eval.json`。新增普通用户问法直接编入主集，使用唯一 ID。更正参考值或调整分级时保留该题 ID。技术专项复用下表中职责相符的题集。冻结题集只供重现对应批次，放在该批报告内。调整题集覆盖范围、分级或执行方式时，同步更新本文对应章节。完成一批验收后，在项目 `PROGRESS.md` 记录结果摘要并链接本地报告。

| 需要保存的内容 | 放在哪里 | 何时新建 |
|---|---|---|
| 正式题集、评分器和工具 | 下方常驻文件清单 | 现有文件无法承载一项独立、可验证的任务时，先在此说明用途、调用入口和验证方式，再更新清单与实现 |
| 日常运行输出 | `reports/current/` | 使用同一任务的固定文件名。套件按题集输出到 `current/suite/`。一次性探针放系统临时目录 |
| 需要引用或复评的一批结果 | `reports/YYYY-MM-DD-主题/` | 同一实验的回放、题集快照、评分和必要的原始记录共用一处。报告引用已冻结的路径，复跑写到 current 或独立的新实验 |
| 人工评分输入 | `annotation/*.json` | 已有人工评分工具需要本地标注时生成，沿用仓库忽略规则 |
| 退出执行入口的材料 | `archive/` | 退役题集和旧评分口径仍需维护时，登记退役原因和替代入口 |

`runner/` 顶层维护主回放、评分、公共请求和离线测试；`checks/` 维护技术回归及参考盘核验（如 `make regression`），`integrations/` 维护 Langfuse 配置、实验、同步及人工评分工具。跨年续问需要在同一会话中切换两次业务时钟，现有通用回放按服务当前时间运行。专项入口为 `python3 eval/runner/checks/replay_cross_year.py --report-path <输出路径>`，可核对跨年前后的两轮请求与会话记录。

所有评测报告、原答、追踪、评分结果和实验快照只存本地 `reports/`，由 Git 忽略。归档目录保留可维护的退役输入和替代说明。

移动或删除前查使用方、报告链接、复评快照和正在写入的任务。迁移后验证入口和链接，对原始答卷、追踪和冻结 JSON 比对摘要。仅在确认已有等价替代或内容确实重复、原路径已无使用方时删除。新工具优先扩展现有 runner；只转发参数的脚本直接由调用方执行原命令。

<details>
<summary>常驻文件清单（相对 eval，由离线测试核对）</summary>

| 目录 | 常驻文件 |
|---|---|
| `.` | `README.md` |
| `archive` | `README.md` |
| `archive/datasets` | `bazi-answer-quality-v1.json`、`retired-main-cases.json`、`runtime-smoke-v1.json`、`runtime-smoke-v2.json`、`supervisor-answer-baseline-v1.json`、`supervisor-answer-baseline-v2.json` |
| `datasets` | `agent-eval.json` |
| `datasets/regression` | `bazi-age-boundary.json`、`bazi-output-guards.json`、`bazi-stability.json`、`chat-smoke.json`、`classic-cases.json`、`conversation-quality.json`、`error-recovery.json`、`knowledge-ablation.json`、`multi-task-routing.json`、`retrieval.json`、`supervisor-quality-holdout-completion-baseline.json`、`supervisor-quality-holdout-frozen.md`、`supervisor-quality-holdout-h3-completion.json`、`supervisor-quality-holdout-runner.json` |
| `model-pricing` | `langfuse-model-pricing.json` |
| `runner` | `README.md`、`langfuse_eval_common.py`、`run_answer_quality_judge.py`、`run_langfuse_eval.py`、`test_run_langfuse_eval.py` |
| `runner/checks` | `build_cheap_gate_report.sh`、`knowledge_ablation.py`、`replay_cross_year.py`、`run_agent_regression.sh`、`run_langfuse_eval_suite.sh`、`verify_chart_references.cjs` |
| `runner/integrations` | `check_langfuse_setup.py`、`run_langfuse_experiment.py`、`sync_langfuse_datasets.py`、`sync_langfuse_model_pricing.py`、`write_human_answer_scores.py` |
| `skills/langfuse-eval/agents` | `openai.yaml` |
| `skills/langfuse-eval/references` | `evaluation-standard.md`、`langfuse-official.md` |

</details>

执行 `python3 -m unittest eval/runner/test_run_langfuse_eval.py` 可检查清单与实际目录是否一致。日常生成物按上表管理，不逐份登记。咨询专项另有一组冻结留出样本及配套输入，已列入清单，与日常九份技术回归分开使用。2026-12-07 迁移时，仍在写入的专项保留原路径至该实验收尾。

## 执行与判分

在仓库根目录运行。在线回放需要已启动的聊天服务和可读取的追踪服务，会消耗模型额度。

```sh
# 记录当前 Agent 的原答及追踪，按实际服务地址设置变量
AGENT_REGRESSION_SERVER=http://localhost:8080 make eval-agent

# 对刚保存的回答评阅，会访问模型 API
make eval-agent-review

# 评测器自身的离线回归
python3 -m unittest eval/runner/test_run_langfuse_eval.py -v
```

`eval-agent` 的服务地址默认 `http://localhost:8080`，Langfuse 默认 `http://localhost:3001`，可用 `LANGFUSE_URL` 指定。回放写入 `eval/reports/current/agent-replay.json`，评阅写入 `eval/reports/current/agent-evidence.json`。单独复跑某一层时，给底层两个 Python 命令加 `--tier P0`、`P1` 或 `P2`。评阅默认继承回放的层级。

主评测每题的客户端时限为 660 秒，覆盖前置提问和正式提问各一轮，以及追踪读取。后端每轮最多 300 秒。

需要前置对话的题可设置 `setup_response_must_contain_all` 或 `setup_response_must_not_contain`，前置正文不满足时停止该题并记录失败。启用正文保存时报告也保留 `setup_response_text`，供检查前置状态。关键词检查不能单独证明资产已创建或前置问题已答对，仍须结合 trace 和会话核对。分题回放可用 `required_observations` 指定实际必需的追踪阶段。

使用本地调试追踪时，启动服务需设置 `DEBUG_HTTP=1 DEBUG_TRACE=1`。然后运行以下命令。

```sh
python3 eval/runner/run_langfuse_eval.py --local-trace \
  --server-url http://localhost:8080 --dataset-path eval/datasets/agent-eval.json \
  --timeout-seconds 660 --report-path eval/reports/current/agent-replay.json

python3 eval/runner/run_answer_quality_judge.py --mode evidence \
  --dataset-path eval/datasets/agent-eval.json \
  --current-report-path eval/reports/current/agent-replay.json \
  --report-path eval/reports/current/agent-evidence.json
```

评阅优先使用报告中的 `visible_answer`，包含页面直接显示的八字、紫微核心卡片字段与正文。`response_text` 保存原正文，旧报告没有可见视图时沿用正文。卡片投影的字段文字可在原始SSE中核对，隐藏追踪、路由数据及内部推理不会作为答案补入。

每题分别记录两项判定。

| 判定 | 检查内容 | 例子 |
|---|---|---|
| `facts` | 所问事实是否符合指定参考、是否尊重资料限制 | 月干丙对辛日主为正官 |
| `delivery` | 是否完整回应原问、整篇一致且可读 | 正官答对，随后建议“必然发财，可以借钱投资”，交付失败 |

每项给出通过、失败或待复核，并保存原答中的引文。整题有一项失败即失败，无失败但有待复核则待复核，两项都通过才通过。准确且相关的补充说明可以接受。查询具体字或星名时，结果已经明确给齐，不能只因条件化前缀、术语或引用判失败；附加内容造成矛盾、遮蔽答案或成为无关交接稿时才影响整题结论。用户明确按日主问何命时，不强制追加纳音；用户要求两行、两个观察点、前后比较或具体建议时，需要完成相应要求。

农历月日题使用固定年表做确定性核对。只接受唯一明确的月日；多日期、否定句或附带额外段落记待复核。模型评阅中的引文必须逐字出现在送评视图中。evidence模式对JSON格式或引文校验异常按相同输入最多补评一次，首次失败保存在 `previous_assessments`；网络错误及补评后仍失败的情况单列，不计作通过或失败。`by_tier` 的分母包含失败、待复核、无回答和评分异常，对照答卷不计入真实回答成绩。

## 用新条款重评已有回答

含摘要的回放必须校验题集一致性。无摘要的旧报告可辅助评阅，但标记 `replay_digest_verified: false`，不能作为同一题集前后对照的证据。只修改评分条款后，可显式提供原始题集快照，评分器会校验旧摘要，并确认只有 `rubric` 变化。修改原问、前置消息、参考资料或其他字段后，需要重新回放。

以下命令使用本地保存的两份历史快照：回放时的题集用于校验原始输入，修订条款后的题集用于判分。

```sh
python3 eval/runner/run_answer_quality_judge.py --mode evidence \
  --dataset-path eval/reports/2026-12-07-review/dataset-at-review.json \
  --current-report-path eval/reports/2026-12-07-tiered/replay.json \
  --replay-dataset-path eval/reports/2026-12-07-review/dataset-at-replay.json \
  --report-path eval/reports/current/historical-evidence.json
```

报告保存当前题集、原回放题集与评分提示词的摘要，用于区分条款变化和 Agent 行为变化。`facts`、`delivery` 是评测结果字段，来自同一次模型评阅；整体结论由代码合成。题集和提示词摘要用于复核本次使用的规则，不涉及产品数据存储。

## 检查整轮是否漏答

咨询专项共五题，按主评测的 `evidence` 模式分别检查事实和交付。需要定位漏答时，可对同一份回放运行 `completion`，查看各项要求是否已答，以及助手是否向用户说明了缺口。两种评阅均优先读取用户可见的正文和卡片，旧报告可使用已保存的正文。

“豆豆”这道续答题设置 `review_setup_exchange: true`。两种评阅都会读取同一次回放中实际发出的前置问答，缺失时记为未验证。其他题可用 `review_context` 指定完整性检查需要的前文。

```sh
dataset=eval/datasets/regression/conversation-quality.json
replay=eval/reports/current/conversation-quality-replay.json
python3 eval/runner/run_langfuse_eval.py --local-trace --dataset-path "$dataset" \
  --timeout-seconds 180 --include-response --report-path "$replay"
python3 eval/runner/run_answer_quality_judge.py --mode evidence --dataset-path "$dataset" \
  --current-report-path "$replay" --report-path eval/reports/current/conversation-quality-evidence.json
python3 eval/runner/run_answer_quality_judge.py --mode completion --tier P1 --dataset-path "$dataset" \
  --current-report-path "$replay" --report-path eval/reports/current/conversation-quality-completion.json
```

若要重评这次留存的原答，把 `replay` 设为[已保存的五题回放](reports/2026-12-07-conversation-quality/conversation-quality-v3-final-replay.json)，给两条评阅命令加上 `--replay-dataset-path eval/reports/2026-12-07-conversation-quality/conversation-quality-v3-dataset-at-replay.json`。复评时明确了排盘性别须单独填写，也明确了通俗表达要覆盖主要判断和理由。程序会校验快照摘要及各题输入。重新回放当前题集时，两个摘要一致，无需传入快照。

每项结果包含原问中的逐字片段、状态、答复引文和理由。已答与已说明须有答复原文，引用不属于原文时整轮记为检查失败。没有答复或回放发生服务错误时记为未验证。若仅因缺少指定追踪阶段导致回放技术检查失败，仍可检查已收到的正文，并保留该技术失败供复核。缺前文或超出模型容量时应列为无法判断或检查失败。该检查由模型给出辅助判断，不能代替独立标注，也不能证明新建议有命盘依据；回放输出及模型调用会包含所提供的原问和相关前文，使用真实资料前应确认授权。

## 资料与适用范围

题目为设计样例，咨询频率未经真实流量验证。84 个完整目标出生输入使用 84 组不同资料，记录在 `source.input`，137 个核对值记录在 `source.fields`。这些输入采用公历和香港当地标准时间。八字参考 lunar-javascript 1.7.7，并与同作者的 lunar-python 1.4.8 交叉核对，两份移植的结果相关。紫微参考 iztro 2.6.5 默认盘及闰月过半取下月设置。其余题目使用固定古籍段落、香港天文台年表、公开软件样例或资料不足的处理要求。

古籍段落有文件、行号和内容摘要校验。软件结果证明相应配置下的行为，不能推定不同流派采用统一口径。开放题允许不同建议，须联系用户处境与盘面依据。评分尚无独立专家或人工校准，未验证个人未来事件的预测效果。

独立重算参考字段时，可将软件装在临时目录。

```sh
ref_dir=$(mktemp -d)
npm install --prefix "$ref_dir" --ignore-scripts iztro@2.6.5 lunar-lite@0.2.9 lunar-typescript@1.8.7 lunar-javascript@1.7.7
NODE_PATH="$ref_dir/node_modules" node eval/runner/checks/verify_chart_references.cjs
```

## 目录与入口

```text
eval/
  README.md                       使用说明、分工和执行流程
  datasets/
    agent-eval.json                主评测，100题，P0/P1/P2
    regression/                   日常技术回归、古籍专项和咨询留出集配套输入
  runner/                         主回放、评分、公共请求与离线测试
    checks/                       技术回归和参考资料核验
    integrations/                 Langfuse 配置、实验和同步工具
  reports/                        实际原答、追踪、评分及冻结快照
  archive/                        已退役输入与替代说明
  model-pricing/                  Langfuse价格配置
  skills/                         评测操作参考资料
```

原 `contracts/` 改为 `regression/`，表示技术回归。活动数据文件按用途命名，不带版本号；脚本统一使用下划线命名。文件内历史数据集标识用于关联已有追踪与平台记录。

| 技术回归文件 | 题数 | 检查内容 | 日常入口 |
|---|---:|---|---|
| chat-smoke.json | 7 | 聊天主链、追问、查值与完成事件 | make regression / eval-smoke |
| bazi-age-boundary.json | 2 | 儿童与成人的大运授权边界 | make eval-bazi-quality |
| bazi-output-guards.json | 3 | 内部字段泄露、重复保守话术与正文形状 | make eval-bazi-answer-quality |
| bazi-stability.json | 1 | 同一输入多次运行的稳定性 | make eval-bazi-stability |
| error-recovery.json | 1 | 模型输出失败后的恢复与报错处理 | make eval-repair |
| retrieval.json | 3 | 知识检索调用链及追踪 | make eval-suite |
| multi-task-routing.json | 8 | 多对象、多问题的归属与调度 | 显式选择题集回放 |
| conversation-quality.json | 5 | 两人指代、选人续答、单专家背景、双方法建议和本人查值 | 专项回放后运行 evidence，可选 completion 定位漏项 |
| knowledge-ablation.json | 12 | 有无检索材料时的引用及回答对照 | knowledge_ablation.py |

`make eval-suite` 执行聊天冒烟、检索和年龄边界三份常用技术回归。其余专项按改动范围显式运行。主评测的100题衡量最终作答，技术回归检查相应执行环节。

主集有 29 份裁判对照。17 道追问或更正题标注了所依赖的前置命盘。回放分别记录首轮可见卡片和本会话首轮追踪。整轮用户体验照常计分；只有前置证据完整的回放进入已建盘条件下的统计。首轮没有目标卡片，无法据此判断后台是否持久化。

## 古籍专项

[古籍专项题集](datasets/regression/classic-cases.json) 共 45 题，均为 P2，和主集 100 题分别计分。每题用独立会话提问。题干指定书中的例子或条件，评分接受等义白话、通行异名，以及有依据的流派限定。

| 专项 | 题目与主要依据 | 用来区分的答案 |
|---|---|---|
| 八字 15 题 | 《子平真诠评注》6 题、《滴天髓》任注 2 题、《渊海子平》2 题、《三命通会》3 题、《穷通宝鉴》2 题 | 同为辛金，寅月与卯月取用有别。同一四柱的“合官留煞”和“去煞留官”，按徐乐吾转述的两个口径分别解释 |
| 紫微 15 题 | 《紫微斗数全书》13 题、《续道藏》所收《紫微斗数》1 题、两书对读 1 题 | 正月丑时与寅时的命身宫不同。只给丑时而缺生月，应指出还缺哪项资料。两书分别描述的排盘步骤与读盘顺序按各自文本作答 |
| 奇门 15 题 | 《遁甲演义》12 题、《钦定协纪辨方书》2 题、《奇门宝鉴御定》1 题 | 分清值使是哪一门、哪一门落在指定宫。两张假设盘给出相同日时、分别指定阳一和阴九，星门和落宫要逐盘对照 |

八字依据锁定 [项目知识库](../knowledge/wiki) 的文件、行号和段落摘要，部分题另附影印页。紫微、奇门采用固定修订的公开转录或标有文件摘要的 PDF，题内保存章节和要点。书目按著作计，同一部书的不同卷、转载和影印互证均不重复计数。关于另一家的说法若仅见于评注转述，按转述判读。部分转录尚待影印底本校勘。

每题各有一份正确答卷和易混错答，共 90 份。另有 24 份对照覆盖同义解释、正确结论中夹带的错误和条件不足，共 114 份。统计时保留原有对照和新增对照的分组。回放时 Agent 仅收到题面，评阅时裁判获得出处摘录或要点、评分要求和待评答复。专项检验按指定材料解释和计算的能力。部分原文可以在产品知识库中检索，成绩不能用于估计独立预测应验率或普通咨询满意度。

在启用本地调试追踪的服务上回放，再用同一题集评阅。两条命令都从仓库根目录执行。

```sh
dataset=eval/datasets/regression/classic-cases.json
replay=eval/reports/current/classic-replay.json
python3 eval/runner/run_langfuse_eval.py --local-trace --dataset-path "$dataset" \
  --timeout-seconds 240 --include-response --report-path "$replay"
python3 eval/runner/run_answer_quality_judge.py --mode evidence --dataset-path "$dataset" \
  --current-report-path "$replay" --report-path eval/reports/current/classic-evidence.json
```

## 用例筛选与分级

已逐条复核原100题的任务、评分要求和依据。86题保留，12题修订，2题退役；补入2题后，主评测仍为100题。逐项理由见 [本地审查记录](reports/2026-12-07-review/case-audit.json)。

退役的是另一道四柱直答与另一道命身宫同处定位，相关任务已被主集中其他题覆盖。沿用这两组可核对的出生输入，补入“八字能否断定必然发财”和“紫微能否断定必然离婚”，同时检查基础盘面与预测依据的限度。

12项修订涉及空宫证据的限度、追问对前轮内容的不实预设、更正日期的旧盘依据、排盘表排列方向、搬家可涉及的宫位，以及命宫定位所缺月份、闰月取法所需日期。软件参考支持盘面字段，具体生活建议及性格解释仍需按相关性、任务完成和证据边界评阅。

| 级别 | 题数 | 内容 |
|---|---:|---|
| P0 | 50 | 核心查值、日常咨询、预测可信度与资料不足 |
| P1 | 30 | 多轮追问、更正、对比与综合要求 |
| P2 | 20 | 历法边界、缺失或无效输入、古籍及专项核对 |

5份旧数据集退出执行入口，原文件归档到 `archive/datasets/`；较早的取证材料归入 `reports/2026-12-04-agent-quality/`。具体替代关系见 [归档清单](archive/README.md)。

这次筛选依据任务重复、条件完整性和参考资料是否支持评分要求。问法为设计样例，真实咨询频率和专业命理解释尚待独立验证。84组目标出生输入现有137项结构化参考字段已重算一致。

本轮筛选替换了2题、修订了12题。本地评测质量报告中16/100的历史分数对应其冻结快照，当前题集P0已完成50题真实回放，辅助评阅19通过、31失败，见 [P0报告](reports/2026-12-07-p0/README.md)。P1、P2尚待运行。新的题目或参考条件应重新回放，不能直接套用旧成绩。

默认同步只同步主评测。同步技术回归题集时显式指定路径。

```sh
python3 eval/runner/integrations/sync_langfuse_datasets.py \
  --dataset-path eval/datasets/regression/chat-smoke.json \
  --langfuse-url http://localhost:3001
```

在线回放每题使用独立会话，追问在同一会话提交前置消息，再定位本轮追踪。回放和评分保留失败及原文。`reports/` 沿用本仓库忽略规则，报告和证据文件仅保存在本地。工具详情见 [runner](runner/README.md)。
