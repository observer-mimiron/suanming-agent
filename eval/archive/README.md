# 归档材料

本目录中的数据用于复核历史结果，退出日常评测入口。

| 文件 | 退役原因 | 当前替代 |
|---|---|---|
| datasets/runtime-smoke-v1.json | 两个首轮与追问题已被完整覆盖 | ../datasets/regression/chat-smoke.json |
| datasets/runtime-smoke-v2.json | 相同两题的旧断言已被扩展样例覆盖 | ../datasets/regression/chat-smoke.json |
| datasets/bazi-answer-quality-v1.json | 相同三题的旧泄露与形状断言已修订 | ../datasets/regression/bazi-output-guards.json |
| datasets/supervisor-answer-baseline-v1.json | 相同四题缺前置失败检查等要求 | ../datasets/regression/conversation-quality.json |
| datasets/supervisor-answer-baseline-v2.json | 保留四题历史回放使用的题集摘要。活动版增加选人续答、分级和分项评分依据 | ../datasets/regression/conversation-quality.json |
| datasets/retired-main-cases.json | 两个单独查值任务与主集中现有任务重叠 | 主集对应出生资料改用于预测可信度咨询 |

早期规则扫描、检索配对和服务回放结果随[本地报告](../reports/2026-12-04-agent-quality/README.md)保存。归档保留原始内容及历史数据集标识，便于核对旧报告。活动回归文件以用途命名，历史标识用于关联已有追踪记录。
