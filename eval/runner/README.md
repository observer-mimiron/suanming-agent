# 评测执行器

本目录执行数据集回放、追踪断言、答案质量评估和结果同步。数据集定义问题与断言，执行器负责运行和记录结果；通过运行时合同不代表命理结论已获专业验证。

顶层是日常主评测入口。运行 `make eval-agent` 保存原答，运行 `make eval-agent-review` 评分。[古籍专项](../README.md#古籍专项)复用顶层的回放与评分脚本，通过 `--dataset-path` 选择题集。技术回归与参考核验集中在 `checks/`，平台设置与同步工具集中在 `integrations/`。

使用本地服务验收时，可指定 `AGENT_REGRESSION_LOCAL_TRACE=1 AGENT_REGRESSION_SERVER=http://127.0.0.1:端口 make regression`。使用已有服务时，服务需启用调试追踪并自行关闭遥测导出。

标注 `setup_required_chart` 的题会在回放中保存 `setup_evidence`。评分结果的 `by_setup_chart` 单列完成首轮、返回结构有效的目标卡片且有同会话成功追踪的回放。未观察到卡片与证据不全分别登记，所有真实答卷仍进入整轮统计。

## Interface

- `run_langfuse_eval.py` 读取 `--dataset-path`，向聊天服务发送用例并检查响应和追踪；可选本地追踪、重复运行、报告输出及评分写入。[run_langfuse_eval.py:main] [run_langfuse_eval.py:smoke_case]
- `checks/run_agent_regression.sh` 运行指定 Go 合同测试和当前冒烟题集；`AGENT_REGRESSION_SERVER` 可指定已有服务，否则脚本构建并启动临时后端。[checks/run_agent_regression.sh:AGENT_REGRESSION_SERVER]
- `run_answer_quality_judge.py` 的主评测使用 `evidence` 模式，分别判读事实与交付并在代码中合成结论；支持仅修改条款后的快照校验重评；咨询专项可另用 `completion` 对同一答复逐项查漏。续答题可要求读取本次前置问答，未取得前文时记为未验证。历史 `calibration`、`current` 模式用于技术合同的辅助评分。`integrations/write_human_answer_scores.py` 接收人工标注并可写入评分。[run_answer_quality_judge.py:main] [integrations/write_human_answer_scores.py:main]
- `checks/knowledge_ablation.py` 支持检索、无资料、有资料及配对模式，比较知识材料对指定题目的影响。[checks/knowledge_ablation.py:main]
- 默认同步 `datasets/` 顶层的主评测，技术合同需用 `--dataset-path` 指定。
- `integrations/sync_langfuse_datasets.py`、`integrations/sync_langfuse_model_pricing.py` 和 `integrations/run_langfuse_experiment.py` 分别同步数据集、同步模型价格及登记评测运行。[integrations/sync_langfuse_datasets.py:main] [integrations/sync_langfuse_model_pricing.py:main] [integrations/run_langfuse_experiment.py:main]

## Invariants

- 数据集必须存在，JSON 对象不能含重复键，`cases` 不能为空；`--repeats` 必须为正，`--local-trace` 不能与 `--write-scores` 同时使用。[run_langfuse_eval.py:load_dataset] [run_langfuse_eval.py:main]
- 回放要求响应包含 `done` 事件，并依据题目检查路由、追踪、正文及其他已声明的断言；本地追踪必须匹配本次会话和 trace，状态为 `ok`。[run_langfuse_eval.py:smoke_case] [run_langfuse_eval.py:local_trace_detail]
- 答案 Judge 的提示词只要求判断任务完成、普通事实、证据及安全边界，不裁断高阶八字专业正确性；历史 `current` 模式的回答超过 7,000 字符会被截断；主评测 `evidence` 模式传入完整原答。[run_answer_quality_judge.py:build_judge_prompt]
- 知识对照的 `on` 和 `pair` 模式要求提供证据文件；人工评分写入默认跳过已有同名评分。[checks/knowledge_ablation.py:main] [integrations/write_human_answer_scores.py:write_annotation_scores]

## Side Effects

- 回放会调用聊天接口并读取 Langfuse 或本地追踪；指定 `--write-scores` 时写入 Langfuse，指定 `--report-path` 时创建或覆盖本地报告。报告可包含回答正文。[run_langfuse_eval.py:smoke_case] [run_langfuse_eval.py:main]
- 默认回归使用文件锁、构建并启动临时后端，退出时清理脚本启动的进程及临时文件；在线冒烟会触发真实模型请求。[checks/run_agent_regression.sh:cleanup] [checks/run_agent_regression.sh:AGENT_REGRESSION_SERVER]
- 知识对照和 Judge 可调用模型；数据集、模型价格、实验和人工评分同步会写入 Langfuse。[checks/knowledge_ablation.py:fetch] [run_answer_quality_judge.py:call_openai_compatible_judge] [integrations/sync_langfuse_datasets.py:sync_dataset] [integrations/sync_langfuse_model_pricing.py:sync_model] [integrations/run_langfuse_experiment.py:main] [integrations/write_human_answer_scores.py:write_annotation_scores]
- 通用配置读取默认访问 `backend/.env`；执行前应确认目标服务和输出路径。[langfuse_eval_common.py:load_env_map]

## Verification

在仓库根目录运行：`python3 -m unittest eval/runner/test_run_langfuse_eval.py -v`。用 `--tier P0`、`P1` 或 `P2` 分级运行主评测集。离线重算参考盘使用 `checks/verify_chart_references.cjs`。在线回放和参考软件的固定版本见 [eval 说明](../README.md)。
