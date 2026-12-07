# 从基线到最终验收

收到实施指令后按 T001 冻结原项目当时的工作目录。基线命令从与该快照一致的项目根目录执行。迁移开始后，从独立重构目录执行同一套检查。2026-12-07 规划阶段已运行全量 Go 测试、17 个具名用例、两个命令构建和跨年 overlay 构建。本轮另用同一现版服务完成两种生日更正的旧写新读、新写旧读演练，并复用冻结快照重跑；将女儿的盘故意指向本人资料版本时，回放按预期失败。正式的新旧二进制对照在 T039 完成。

从本仓库继续本特性时，先在当前 shell 选择规格目录。

```sh
export SPECIFY_FEATURE_DIRECTORY=specs/001-backend-architecture
export SPECIFY_FEATURE_NO_PERSIST=1
.specify/scripts/bash/check-prerequisites.sh --json --require-spec --require-tasks --include-tasks
```

## 1. 固定迁移前对照

```sh
go list ./backend/...
go test -count=1 ./backend/...
out=$(mktemp -d)
go build -o "$out/server-before" ./backend/cmd/server
go build -o "$out/report-before" ./backend/cmd/cheap_gate_report
```

记录 `out` 的绝对路径，两边的终端都使用该路径。保存两个程序的 SHA-256、原版提交及开工时未提交的项目差异，核对新建重构目录的初始内容与该快照一致。在开始移动文件前，按[独立程序回放](contracts/binary-replay.md)一次性保存驱动和路由夹具，用旧程序自检双人会话的两个更正方向，保留旧程序生成的快照、逐步记录和哈希。二进制、夹具及各批对照结果保留到 E 批结束。迁移后从重构目录执行 `go build -o "$out/server-after" ./backend/cmd/server`，再按附录运行两个服务。每次复跑指定新的输出子目录。

## 2. 每批执行对应的离线场景

| 用例 | 检查点 | 可执行的 Go 用例名（前缀也可用） |
|---|---|---|
| A 本人→女儿→更正→切回 | 归属、版本、是否重排。字段直查不额外派专家 | TestExecuteNatalFactsFromExactChartAcrossTurns、TestSessionAssets_ProfileCorrectionCreatesRevisionWithoutOverwritingChart |
| B 旧会话、姐妹续答、保存失败 | 多种旧盘从同份快照恢复。无归属的旧奇门盘不能激活。重启承接原题原年。失败保留原状态 | TestSessionAssets_MigratesAllLegacyChartsFromOneSnapshot、TestAssignmentHTTPPendingSistersAcrossRestart、TestPendingComparisonResumesOriginalYearAndSource、TestFailedPendingSavePreservesPriorState |
| C 奇门换事/换时 | 错事项、错时刻、错盘式逐一拒绝。已存局可按原事项查回 | TestMatchesStoredCaseChartRequiresExactTurnContract、TestSessionAssets_StartCaseAtBindsEventTimeAndSeparatesDifferentTimes |
| D 专家及分题 | 原始回包从 HTTP 入口回放。缺专家不能宣告成功。已答项与补答保留原限制 | TestLiveReplayCrossExpertThroughChat、TestAssignmentHTTPFirstReadingWithoutExpertDoesNotClaimSuccess、TestDeliveryRephrasePreservesPreviousPartialAnswer |
| E 断连、等待锁、路由错误与恢复展示 | 取消停止写入及等待。路由服务不可用时给出可见提示。正确 ID 的已完成调试记录可恢复 | TestSSEEventSink_CancelsExecutionAfterWriteFailure、TestHandleChat_RequestCancellationStopsSessionLockWait、TestUnavailableRouterEndsWithVisibleServiceError、TestBuildSessionSnapshot_RestoresLatestAssistantSegmentsFromDebugLog |
| F 资源定位 | 程序内嵌提示词、schema、fallback 和 HTTP 测试夹具可用。移动后路径错误必须报错 | TestBaziInstructionContainsAgenticRAG、TestLiveReplaySistersThroughChat，并运行注册及 schema 的原包测试 |

```sh
batch_run=$(mktemp -d "$out/selected.XXXXXX")
go test -count=1 -json ./backend/... -run 'NatalFact|SessionAssets|Pending|MatchesStoredCaseChart|LiveReplay|AssignmentHTTP|DeliveryRephrase|SSEEventSink|RequestCancellation|UnavailableRouter|RestoresLatestAssistantSegments|BaziInstructionContainsAgenticRAG' > "$batch_run/selected-tests.jsonl"
python3 - "$batch_run/selected-tests.jsonl" <<'PY'
import json, re, sys
from pathlib import Path
guide = Path("specs/001-backend-architecture/quickstart.md").read_text()
expected = {name for row in guide.splitlines() if row.startswith("|")
            for name in re.findall(r"\bTest[A-Za-z0-9_]+", row)}
events = [json.loads(line) for line in Path(sys.argv[1]).read_text().splitlines()]
passed = {e.get("Test") for e in events if e["Action"] == "pass"}
failed = [e for e in events if e["Action"] == "fail"]
assert expected and not (expected - passed) and not failed, (sorted(expected - passed), failed)
print(f"验收表中的 {len(expected)} 个具名用例均已通过")
PY
```

保存命中的测试名、通过/跳过状态与业务输出。重点核实 F 行用例确实执行断言，不能用包级绿灯掩盖必要资源被跳过。并发/克隆在新包路径运行同组 `go test -race`，覆盖每会话锁、内存实例和失败保存。迁移前使用 `go test -race ./backend/internal/state ./backend/internal/handler`。

## 3. 验证目录、旧路径与资源

T036 与 T038 分别在清退前、最终树各运行一次。下列命令将实际引用写为三列，依次为来源包、引用类别、目标包。三种字段取自实际源码包；同一目标若被生产和测试分别引用，会分别列出。

```sh
audit_run=$(mktemp -d "$out/imports.XXXXXX")
go list -deps -test ./backend/... > "$audit_run/test-build-packages.txt"
go list -f '{{$p := .ImportPath}}{{range .Imports}}{{printf "%s\tImports\t%s\n" $p .}}{{end}}{{range .TestImports}}{{printf "%s\tTestImports\t%s\n" $p .}}{{end}}{{range .XTestImports}}{{printf "%s\tXTestImports\t%s\n" $p .}}{{end}}' ./backend/... > "$audit_run/imports.tsv"
```

- 构建依赖图须能解析。按迁移清单逐个核对仍在使用的旧包，并按[依赖方向](plan.md#依赖方向与切割方法)审计生产引用。同包和外部测试按各自的目标核对，列明跨层集成测试覆盖的公开入口。T038 在最终清单逐项登记旧引用和转发的处理结果，以及每个非平凡生产文件的文件头是否准确反映新职责。
- 按旧包名和路径检查 Makefile、Dockerfile、部署描述、评测脚本、go:embed、白盒测试、项目说明与当前架构。历史报告及本特性“迁移前”引用应保留。验收统计针对仍参与构建、执行或指引当前用法的引用。
- 跨年 overlay 替换的是实际捕获咨询时刻的函数体。哪个批次移动该函数，哪个批次的整合者同步改写脚本指向，实际构建后用固定时刻发起咨询，核对执行记录中的 `turn_context.question_time`。仅保留一个同名转发文件无法证明替换生效。T035 收口时列明仍有或待核实的脚本引用，T036 保留对应旧文件。T037 改写脚本后，验证 `eval/runner/checks/replay_cross_year.py` 的 build_clock_overlay 能从新路径在临时目录实际构建，并交回清单与结果。两路交回后，T038 删除这些旧路径并在最终树复跑同一构建。跨年续办仍固定为原问题的年份。用原测试验证 config/container 依靠相对层级定位项目根的代码。检查链接参数中旧的 container.BuildCommit。目前健康响应只有 status，不能把该链接参数当成版本证明。
- 五项导航抽检由维护者从架构入口依次定位咨询 Run、日主、问事盘复用、文件保存、OTel 导出。记录每项的实际文件和覆盖它的测试/检查。最终每项实现有唯一归属。
- 再选一轮多专家咨询。从 Supervisor 的批准结果走到 Manager 计划、图的 `decide_next`、普通或分题派发、专家内图、最后交付。分别指出轮内的终止原因和跨轮的待答记录。按下列具名用例复验阶段分工。迁移前后均可从 Go 模块外的项目根按包扫描。

```sh
go test -count=1 -v ./backend/... -run '^(TestApproveDistinguishesOrdinaryAndConsultationTopics|TestManager_BuildExecutionPlan_UsesMainRuntimePathForMultiDomain|TestManager_BeginTurnSeedsManagerContextFromRoute|TestOrchestrationGraphTopology|TestExecute_DoesNotRetryFailedPrimaryThroughGraph|TestExecutor_RunExecutionPlan_UsesDomainStepRolesAndDegradesSupport|TestDeliveryDirectPartialAndUnsupported|TestAssignmentHTTPPendingSistersAcrossRestart|TestRunner_DelegatesByRole|TestRunCompletesStaticPipeline|TestRunMissingChartReachesHardErrorTerminal|TestRunnerUsesQuestionTimeChartForTimingAndDuty|TestBuildContainer_RegistersBoundedSpecialistRunners)$'
```

逐项核对 13 个用例均报告 PASS，记录当前版本与包路径。拓扑用例证明图的连接；主辅失败、待答恢复与专业图终态由各自的行为用例核对。

单独验证跨年 overlay 能编译，可在仓库根运行以下命令。它只调用临时构建函数。

```sh
python3 - <<'PY'
from pathlib import Path
from runpy import run_path
from tempfile import TemporaryDirectory
root = Path.cwd()
build = run_path(str(root / 'eval/runner/checks/replay_cross_year.py'))['build_clock_overlay']
with TemporaryDirectory() as output:
    assert build(root, Path(output)).is_file()
PY
```

## 4. 完整回归与回退

1. 全量执行 `go test -count=1 ./backend/...`，构建两个命令并试运行报表 CLI。按[独立程序回放](contracts/binary-replay.md)执行“旧写新读、新写旧读”，核对保存结果、事件顺序及恢复后的正文。失败保存、分题的受限专家视图和补答次数由相应的进程内用例核对。把分批测试、依赖审计及两种回放的通过结果分别记录。
2. 在具备项目模型配置、知识库、Langfuse、脚本所需工具（含 flock）的环境运行 `make regression`。脚本默认构建当前后端实例，再执行 Go 合同测试和 `eval/datasets/regression/chat-smoke.json`。可用 `AGENT_REGRESSION_REPORT` 指向本批报告。若指定已有服务，先核对其产物版本。报告留存数据集、模型、配置标识、逐例答案及 trace。
3. 按[兼容合同](contracts/compatibility.md)核对差异。事件顺序、已交付项或资产归属发生未约定的变化时，该批不能通过。随机 ID 比较格式与引用，在线回答比对业务断言并逐例区分既有缺陷、模型波动和迁移回归。
4. 回退演练限定在重构目录。批次开始时记录起始提交、逐文件清单和已有独立改动。结束时关联本批提交，或保存含新增文件且可反向应用的补丁。需要撤回时先停演练实例，检查反向变更涉及的文件；遇到他人同期改动时先分离差异。只撤回本批，在快照副本重跑失败用例，并核对其他改动仍在、旧程序仍能读写。
