import pathlib
import json
import io
import os
import re
import signal
import sys
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import run_langfuse_eval as runner
import langfuse_eval_common as common
from integrations import write_human_answer_scores as human_scores
import run_answer_quality_judge as judge


class EvalLayoutTest(unittest.TestCase):
    def test_permanent_files_and_directories_match_contract(self):
        root = pathlib.Path(__file__).resolve().parents[1]
        readme = (root / "README.md").read_text(encoding="utf-8")
        table = readme.split("| 目录 | 常驻文件 |", 1)[1].split("</details>", 1)[0]
        expected = set()
        for line in table.splitlines():
            if line.startswith("| `"):
                directory, *names = re.findall(r"`([^`]+)`", line)
                expected.update(pathlib.Path(directory) / name for name in names)
        expected_dirs = {parent for path in expected for parent in path.parents}

        actual = set()
        for directory, children, names in os.walk(root):
            relative = pathlib.Path(directory).relative_to(root)
            if relative == pathlib.Path("."):
                children[:] = [d for d in children if d not in {"reports", "annotation"}]
            if relative in expected_dirs and relative.parts[:1] == ("runner",) and "__pycache__" in children:
                children.remove("__pycache__")
            self.assertIn(relative, expected_dirs, f"请先核对 eval 目录契约：{relative}")
            actual.update(relative / name for name in names if name != ".DS_Store")
        self.assertSetEqual(expected, actual, "请核对 eval/README.md 的常驻文件清单")

        annotations = root / "annotation"
        if annotations.exists():
            for path in annotations.iterdir():
                if path.name != ".DS_Store":
                    self.assertTrue(path.is_file() and path.suffix == ".json", str(path))


class EvalTimeoutTest(unittest.TestCase):
    def test_main_setup_chart_requirements_match_reuse_and_corrections(self):
        root = pathlib.Path(__file__).resolve().parents[2]
        cases = runner.load_dataset(str(root / "eval/datasets/agent-eval.json"))["cases"]
        bazi = {"work-bazi-followup", "bazi-follow-01", "bazi-follow-03", "bazi-follow-05", "bazi-follow-09",
                "bazi-correct-01", "bazi-correct-03", "bazi-correct-05", "bazi-correct-07"}
        ziwei = {"ziwei-follow-02", "ziwei-follow-04", "ziwei-follow-06", "ziwei-follow-08", "ziwei-follow-10",
                 "ziwei-correct-02", "ziwei-correct-04", "ziwei-correct-06"}
        actual = {c["id"]: c["setup_required_chart"] for c in cases if "setup_required_chart" in c}
        self.assertEqual(actual, {**dict.fromkeys(bazi, "bazi-chart"), **dict.fromkeys(ziwei, "ziwei-chart")})
        self.assertTrue(all(c.get("setup_message") for c in cases if c["id"] in actual))

    def test_setup_chart_evidence_is_bound_to_first_turn_and_survives_failure(self):
        case = {"id": "two-turn", "setup_message": "排八字", "message": "继续",
                "setup_required_chart": "bazi-chart", "required_observations": ["sse_emit"]}
        chart = ('event: component\ndata: ' + json.dumps({"type": "bazi-chart", "payload": {"pillars": [
            {"name": name, "stem": "甲", "branch": "子"} for name in ("年柱", "月柱", "日柱", "时柱")
        ]}}, ensure_ascii=False) + '\n\n')
        inspection = ('event: component\ndata: {"type":"run-inspection",'
                      '"payload":{"session_id":"fixed","trace_id":"setup-trace","status":"ok"}}\n\n')
        done = 'event: done\ndata: {}\n\n'
        trace = {"observations": [{"name": "sse_emit"}]}
        with mock.patch.object(runner, "unique_case_session_id", return_value="fixed"), \
             mock.patch.object(runner, "invoke_chat", side_effect=[inspection + done, chart + done]), \
             mock.patch.object(runner, "local_trace_detail", return_value=("second-trace", trace)):
            result = runner.smoke_case(case, "http://localhost", "", {}, 30, 1, 1, False, local_trace=True)
        self.assertEqual(result["setup_evidence"]["chart_status"], "not_observed")
        self.assertEqual(result["setup_evidence"]["trace_id"], "setup-trace")
        with mock.patch.object(runner, "unique_case_session_id", return_value="fixed"), \
             mock.patch.object(runner, "invoke_chat", side_effect=[chart + inspection + done, RuntimeError("second failed")]):
            with self.assertRaises(runner.SmokeCaseFailure) as caught:
                runner.smoke_case(case, "http://localhost", "", {}, 30, 1, 1, False, local_trace=True)
        result = runner.failed_case_result("two-turn", caught.exception, include_response=True)
        self.assertEqual(result["setup_evidence"]["chart_status"], "observed")
        self.assertEqual(result["setup_evidence"]["trace_id"], "setup-trace")
        incomplete_chart = 'event: component\ndata: {"type":"bazi-chart","payload":{"pillars":[]}}\n\n' + done
        self.assertEqual(runner.setup_turn_evidence(incomplete_chart, "bazi-chart", "fixed")["chart_status"], "unknown")

    def test_setup_evidence_survives_incomplete_first_turn(self):
        case = {"id": "setup", "setup_message": "排紫微", "message": "继续", "setup_required_chart": "ziwei-chart"}
        body = 'event: text\ndata: 请提供日期\n\n'
        with mock.patch.object(runner, "invoke_chat", return_value=body):
            with self.assertRaises(runner.SmokeCaseFailure) as caught:
                runner.smoke_case(case, "http://localhost", "", {}, 30, 1, 1, False, local_trace=True)
        result = runner.failed_case_result("setup", caught.exception, include_response=True)
        self.assertEqual(result["setup_evidence"]["chart_status"], "unknown")
        self.assertEqual(result["setup_evidence"]["turn_status"], "incomplete")
        malformed = 'event: component\ndata: {invalid\n\nevent: done\ndata: {}\n\n'
        self.assertEqual(runner.setup_turn_evidence(malformed, "ziwei-chart", "fixed")["chart_status"], "unknown")
        invalid = 'event: component\ndata: {"type":"ziwei-chart","payload":{"error":"empty"}}\n\nevent: done\ndata: {}\n\n'
        self.assertEqual(runner.setup_turn_evidence(invalid, "ziwei-chart", "fixed")["chart_status"], "unknown")
        chart = ('event: component\ndata: ' + json.dumps({"type": "ziwei-chart", "payload": {
            "palaces": [{"name": "命宫", "earthly_branch": "申"}]}}, ensure_ascii=False) + '\n\nevent: done\ndata: {}\n\n')
        self.assertEqual(runner.setup_turn_evidence(chart, "ziwei-chart", "fixed")["chart_status"], "observed")

    def test_classic_cases_keep_verifiable_sources_and_scoring_controls(self):
        root = pathlib.Path(__file__).resolve().parents[2]
        dataset = runner.load_dataset(str(root / "eval/datasets/regression/classic-cases.json"))
        main = runner.load_dataset(str(root / "eval/datasets/agent-eval.json"))
        messages = {case["message"].strip() for case in main["cases"]}
        identifiers = {case["id"] for case in main["cases"]}
        for case in dataset["cases"]:
            with self.subTest(case=case["id"]):
                message = case["message"].strip()
                self.assertTrue(message)
                self.assertNotIn(message, messages)
                self.assertNotIn(case["id"], identifiers)
                messages.add(message)
                identifiers.add(case["id"])
                answers = [control["answer"].strip() for control in case["controls"]]
                self.assertNotIn("", answers)
                self.assertEqual(len(answers), len(set(answers)))
                source = case["source"]
                self.assertTrue(judge.read_reference(source, root))
                if source.get("url", "").startswith("https://zh.wikisource.org/"):
                    self.assertRegex(source["url"], r"[?&]oldid=\d+")
                self.assertEqual({c["expected"] for c in case["controls"]}, {"pass", "fail"})

    def test_replay_does_not_continue_when_setup_does_not_satisfy_contract(self):
        case = {"id": "setup", "setup_message": "先排盘", "message": "我的日主是什么",
                "setup_response_must_not_contain": ["现有解读不足"]}
        body = "event: text\ndata: 现有解读不足\n\nevent: done\ndata: {}\n\n"
        with mock.patch.object(runner, "invoke_chat", return_value=body) as invoke:
            with self.assertRaises(runner.SmokeCaseFailure) as caught:
                runner.smoke_case(case, "http://example.test", "", {}, 30, 1, 1, False, local_trace=True)
        self.assertEqual(invoke.call_count, 1)
        result = runner.failed_case_result("setup", caught.exception, include_response=True)
        self.assertEqual(result["setup_response_text"], "现有解读不足")
        self.assertNotIn("response_text", result)

    def test_contract_setup_requires_terminal_event_and_reviewable_answer(self):
        case = {"id": "resume", "message": "豆豆", "setup_message": "她指谁", "review_setup_exchange": True}
        for body in ("event: text\ndata: 服务异常\n\n", "event: done\ndata: {}\n\n"):
            with self.subTest(body=body), mock.patch.object(runner, "invoke_chat", return_value=body) as call:
                with self.assertRaises(runner.SmokeCaseFailure):
                    runner.smoke_case(case, "http://localhost", "", {}, 30, 1, 1, False, local_trace=True)
                self.assertEqual(call.call_count, 1)

    def test_conversation_regression_uses_evidence_and_actual_replay_context(self):
        root = pathlib.Path(__file__).resolve().parents[2]
        dataset = runner.load_dataset(str(root / "eval/datasets/regression/conversation-quality.json"))
        for case in dataset["cases"]:
            self.assertIn(case["tier"], runner.TIERS)
            self.assertTrue(case["rubric"])
            self.assertTrue(judge.read_reference(case["source"], root))
        case = next(c for c in dataset["cases"] if c["id"] == "selected-daughter")
        self.assertIsNone(judge.case_for_replayed_answer(case, {}))
        readonly = dict(case, review_setup_exchange=False)
        self.assertIs(judge.case_for_replayed_answer(readonly, {"setup_response_text":"排盘结果"}), readonly)
        for actual in ["你想看哪一位？", "请确认是妹妹还是姐姐？"]:
            prepared = judge.case_for_replayed_answer(case, {"setup_response_text":actual})
            self.assertNotIn("review_context", case)
            answer = "请补充豆豆的出生时间。"
            def check(_config, prompt, _timeout):
                material = json.loads(prompt.split("\n", 1)[1])
                self.assertEqual(material["context"], [{"role":"user","content":case["setup_message"]},
                                                       {"role":"assistant","content":actual}])
                dimension = {"verdict":"pass","quote":answer,"reason":"继续选中的人"}
                return {"facts":dimension,"delivery":dimension}, {}
            with mock.patch.object(judge, "call_openai_compatible_judge", side_effect=check):
                self.assertEqual(judge.grade_evidence_answer(prepared, answer, {}, 5)["verdict"], "pass")

    def test_completion_review_keeps_full_answer_and_clarification_context(self):
        case = {"message": "豆豆", "review_context": [
            {"role": "user", "content": "我想看她明年的学业"},
            {"role": "assistant", "content": "你想先看小麦还是豆豆？"},
        ], "rubric": "先确定对象，再询问相关资料。", "expected": "不发送标签"}
        answer = "甲" * 7001 + "还需要豆豆的出生时间。"

        def grade(_config, prompt, _timeout):
            material = json.loads(prompt.split("\n", 1)[1])
            self.assertEqual(material["answer"], answer)
            self.assertEqual(material["context"], case["review_context"])
            self.assertEqual(material["rubric"], case["rubric"])
            self.assertNotIn("expected", material)
            return {"requirements": [{"request_quote": "明年的学业", "status": "answered",
                                      "answer_quote": "还需要豆豆的出生时间。", "reason": "必要澄清"}],
                    "uncertain_reason": ""}, {}

        with mock.patch.object(judge, "call_openai_compatible_judge", side_effect=grade):
            result = judge.grade_completion(case, answer, {}, 5)
        self.assertEqual(result["requirements"][0]["status"], "answered")

    def test_completion_review_rejects_fabricated_quotes(self):
        case = {"message": "看事业再给建议"}
        answer = "事业有变化。"
        for item in [
            {"request_quote": "看家庭", "status": "missing_undisclosed", "answer_quote": "", "reason": "缺失"},
            {"request_quote": "建议", "status": "answered", "answer_quote": "可以这样做", "reason": "已答"},
            {"request_quote": "建议", "status": "missing_disclosed", "answer_quote": "", "reason": "已说明"},
        ]:
            with self.subTest(item=item), mock.patch.object(judge, "call_openai_compatible_judge", return_value=({
                "requirements": [item], "uncertain_reason": ""}, {})):
                with self.assertRaises(ValueError):
                    judge.grade_completion(case, answer, {}, 5)

    def test_completion_review_keeps_missing_and_technical_errors_separate(self):
        dataset = {"name": "completion-sample", "cases": [{"id": "good", "message": "看事业再给建议"},
                                                               {"id": "failed", "message": "问学业"}]}
        with tempfile.TemporaryDirectory() as folder:
            path = pathlib.Path(folder) / "dataset.json"
            path.write_text(json.dumps(dataset))
            replay = pathlib.Path(folder) / "replay.json"
            replay.write_text(json.dumps({"dataset": dataset["name"], "dataset_sha256": runner.dataset_digest(dataset),
                                          "results": [{"id": "good", "passed": True, "response_text": "事业有变化。"},
                                                      {"id": "failed", "passed": False, "response_text": "模型服务异常"}]}))
            args = SimpleNamespace(dataset_path=str(path), current_report_path=str(replay), case_id=[],
                                   limit=0, dry_run=False, timeout_seconds=5)
            result = {"requirements": [{"request_quote": "建议", "status": "missing_undisclosed",
                                         "answer_quote": "", "reason": "未答"}], "uncertain_reason": ""}
            with mock.patch.object(judge, "env_with_shell_override", return_value={}), \
                 mock.patch.object(judge, "require_judge_config", return_value={"model": "mock"}), \
                 mock.patch.object(judge, "call_openai_compatible_judge", return_value=(result, {})) as call:
                rows = judge.run_completion_review(args)["rows"]
            self.assertEqual(rows[0]["requirements"][0]["status"], "missing_undisclosed")
            self.assertEqual(rows[1]["status"], "unverified")
            self.assertEqual(call.call_count, 1)

    def test_completion_review_keeps_trace_failure_when_answer_is_available(self):
        dataset = {"name": "trace-sample", "cases": [{"id": "one", "message": "看事业"}]}
        with tempfile.TemporaryDirectory() as folder:
            path = pathlib.Path(folder) / "dataset.json"
            path.write_text(json.dumps(dataset))
            replay = pathlib.Path(folder) / "replay.json"
            replay.write_text(json.dumps({"dataset": dataset["name"], "dataset_sha256": runner.dataset_digest(dataset),
                                          "results": [{"id": "one", "passed": False,
                                                       "error": "missing observation: preflight",
                                                       "response_text": "旧正文", "visible_answer": "现有依据不足。"}]}))
            args = SimpleNamespace(dataset_path=str(path), current_report_path=str(replay), case_id=[],
                                   limit=0, dry_run=False, timeout_seconds=5)
            result = {"requirements": [{"request_quote": "事业", "status": "missing_disclosed",
                                         "answer_quote": "现有依据不足。", "reason": "已说明缺口"}],
                      "uncertain_reason": ""}
            with mock.patch.object(judge, "env_with_shell_override", return_value={}), \
                 mock.patch.object(judge, "require_judge_config", return_value={"model": "mock"}), \
                 mock.patch.object(judge, "call_openai_compatible_judge", return_value=(result, {})):
                row = judge.run_completion_review(args)["rows"][0]
            self.assertEqual(row["technical_error"], "missing observation: preflight")
            self.assertEqual(row["requirements"][0]["status"], "missing_disclosed")

    def test_completion_cli_accepts_tier(self):
        argv = ["judge", "--mode", "completion", "--tier", "P1", "--dataset-path", "d.json",
                "--current-report-path", "r.json", "--report-path", "", "--dry-run"]
        with mock.patch.object(sys, "argv", argv), mock.patch("builtins.print"), \
                mock.patch.object(judge, "run_completion_review", return_value={"rows": []}) as review:
            self.assertEqual(judge.main(), 0)
        self.assertEqual(review.call_args.args[0].tier, "P1")

    def test_cli_retains_failed_answer_with_case_level_opt_in(self):
        with tempfile.TemporaryDirectory() as folder:
            dataset = pathlib.Path(folder) / "dataset.json"
            dataset.write_text(json.dumps({"name": "sample", "cases": [
                {"id": "keep", "include_response": True}, {"id": "omit"}]}))
            output = pathlib.Path(folder) / "result.json"
            argv = ["run", "--dataset-path", str(dataset), "--local-trace", "--report-path", str(output)]
            error = runner.SmokeCaseFailure("contract failed", response_text="保留这句话")
            with mock.patch.object(sys, "argv", argv), mock.patch("builtins.print"), \
                 mock.patch.object(runner, "repository_revision", return_value="test"), \
                 mock.patch.object(runner, "smoke_case", side_effect=error):
                self.assertEqual(runner.main(), 1)
            kept, omitted = json.loads(output.read_text())["results"]
            self.assertEqual(kept["response_text"], "保留这句话")
            self.assertNotIn("response_text", omitted)

    def test_lunar_date_checks_clear_and_ambiguous_answers(self):
        expected = {"month": 4, "day": 26, "leap": False}
        for answer, verdict in [
            ("農曆四月二十六日", "pass"), ("农历４月２６日。", "pass"),
            ("闰四月廿六", "fail"), ("四月廿五", "fail"),
            ("四月廿五，或者四月廿六。", "review"), ("不是四月廿六", "review")
        ]:
            with self.subTest(answer=answer):
                self.assertEqual(judge.grade_lunar_date(answer, expected)["verdict"], verdict)

    def test_visible_answer_includes_chart_facts_and_excludes_hidden_trace(self):
        chart = {"type": "bazi-chart", "payload": {"dayGan": "辛", "dayGanWuxing": "金",
                 "pillars": [{"name": "年柱", "stem": "乙", "branch": "酉", "hideGan": ["辛"]}]}}
        hidden = {"type": "run-inspection", "payload": {"internal": "隐藏的判定资料"}}
        body = "event: component\ndata: " + json.dumps(chart) + "\n\n"
        body += "event: component\ndata: " + json.dumps(hidden) + "\n\nevent: text\ndata: 请看命盘卡片。\n\n"
        answer = runner.extract_visible_answer(body)
        self.assertIn("日主=辛", answer)
        self.assertIn("年柱=乙酉", answer)
        self.assertIn("藏干=辛", answer)
        self.assertIn("请看命盘卡片。", answer)
        self.assertNotIn("隐藏的判定资料", answer)
        self.assertEqual(runner.extract_response_text(body), "请看命盘卡片。")

    def test_visible_answer_handles_ziwei_empty_palace_and_plain_text(self):
        chart = {"type": "ziwei-chart", "payload": {"soul_palace_branch": "午",
                 "palaces": [{"name": "官禄", "earthly_branch": "巳", "major_stars": []}]}}
        body = "event: component\ndata: " + json.dumps(chart) + "\n\n"
        self.assertIn("官禄=巳宫，主星=无主星", runner.extract_visible_answer(body))
        self.assertIn("命宫=午", runner.extract_visible_answer(body))
        self.assertEqual(runner.extract_visible_answer("event: text\ndata: 你好\n\n"), "你好")

    def test_trace_failure_preserves_visible_answer(self):
        body = 'event: text\ndata: 已给出的答案\n\nevent: done\ndata: {}\n\n'
        with mock.patch.object(runner, "invoke_chat", return_value=body), \
             mock.patch.object(runner, "local_trace_detail", side_effect=runner.SmokeCaseFailure("trace failed", trace_id="t")):
            with self.assertRaises(runner.SmokeCaseFailure) as raised:
                runner.smoke_case({"id": "sample"}, "http://localhost", "", {}, 5, 1, 1, False, local_trace=True)
        row = runner.failed_case_result("sample", raised.exception, include_response=True)
        self.assertEqual(row["trace_id"], "t")
        self.assertEqual(row["response_text"], "已给出的答案")
        self.assertEqual(row["visible_answer"], "已给出的答案")

    def test_evidence_review_uses_visible_answer_when_available(self):
        dataset = {"name": "sample", "cases": [{"id": "a", "message": "我的日主？", "rubric": "辛",
                   "source": {"url": "https://example.com", "observation": "日主辛"}}]}
        with tempfile.TemporaryDirectory() as folder:
            folder = pathlib.Path(folder)
            path, replay = folder / "data.json", folder / "replay.json"
            path.write_text(json.dumps(dataset))
            replay.write_text(json.dumps({"dataset": "sample", "dataset_sha256": runner.dataset_digest(dataset),
                "results": [{"id": "a", "response_text": "请看卡片", "visible_answer": "日主=辛\n请看卡片"}]}))
            args = SimpleNamespace(dataset_path=str(path), current_report_path=str(replay),
                                   case_id=[], limit=0, dry_run=False, timeout_seconds=5)
            result = {k: {"verdict": "pass", "reason": "资料相符", "quote": "日主=辛"} for k in ("facts", "delivery")}
            with mock.patch.object(judge, "env_with_shell_override", return_value={}), \
                 mock.patch.object(judge, "require_judge_config", return_value={"model": "mock"}), \
                 mock.patch.object(judge, "call_openai_compatible_judge", return_value=(result, {})) as call:
                report = judge.run_evidence_review(args)
            self.assertEqual(report["rows"][0]["verdict"], "pass")
            self.assertIn("日主=辛", json.loads(call.call_args.args[1].split("\n", 1)[1])["answer"])

    def test_evidence_review_retries_invalid_quote_once_and_keeps_failure(self):
        dataset = {"name": "sample", "cases": [{"id": "a", "message": "我的日主？", "rubric": "辛",
                   "source": {"url": "https://example.com", "observation": "日主辛"}}]}
        with tempfile.TemporaryDirectory() as folder:
            folder = pathlib.Path(folder)
            path, replay = folder / "data.json", folder / "replay.json"
            path.write_text(json.dumps(dataset))
            replay.write_text(json.dumps({"dataset": "sample", "dataset_sha256": runner.dataset_digest(dataset),
                "results": [{"id": "a", "response_text": "请看卡片", "visible_answer": "日主=辛\n请看卡片"}]}))
            args = SimpleNamespace(dataset_path=str(path), current_report_path=str(replay),
                                   case_id=[], limit=0, dry_run=False, timeout_seconds=5)
            result = {k: {"verdict": "pass", "reason": "资料相符", "quote": "日主=辛"} for k in ("facts", "delivery")}
            with mock.patch.object(judge, "env_with_shell_override", return_value={}), \
                 mock.patch.object(judge, "require_judge_config", return_value={"model": "mock"}), \
                 mock.patch.object(judge, "call_openai_compatible_judge", side_effect=[
                     ({k: {"verdict": "pass", "reason": "理由", "quote": "并不存在"} for k in ("facts", "delivery")}, {}),
                     (result, {})]) as call:
                report = judge.run_evidence_review(args)
            self.assertEqual(report["rows"][0]["verdict"], "pass")
            self.assertEqual(call.call_count, 2)
            self.assertEqual(report["rows"][0]["previous_assessments"][0]["status"], "error")
            self.assertIn("日主=辛", json.loads(call.call_args.args[1].split("\n", 1)[1])["answer"])

    def test_trace_health_failures_have_a_known_failure_class(self):
        for status in ("degraded", "error"):
            with self.subTest(status=status):
                self.assertEqual(runner.classify_failure(RuntimeError("local trace status: " + status)),
                                 "trace_attribute")

    def test_duplicate_case_ids_are_rejected(self):
        with tempfile.TemporaryDirectory() as folder:
            path = pathlib.Path(folder) / "dataset.json"
            path.write_text(json.dumps({"cases": [{"id": "same"}, {"id": "same"}]}))
            with self.assertRaisesRegex(ValueError, "duplicate case id"):
                runner.load_dataset(str(path))

    def test_changed_rubric_cannot_be_used_to_grade_existing_replay(self):
        dataset = pathlib.Path(__file__).resolve().parents[1] / "datasets" / "agent-eval.json"
        value = json.loads(dataset.read_text())
        digest = runner.dataset_digest(value)
        value["cases"][0]["rubric"] += "（测试变更）"
        with tempfile.TemporaryDirectory() as folder:
            path = pathlib.Path(folder) / "dataset.json"
            path.write_text(json.dumps(value))
            report = pathlib.Path(folder) / "report.json"
            report.write_text(json.dumps({"dataset": value["name"], "dataset_sha256": digest, "results": []}))
            args = SimpleNamespace(dataset_path=str(path), current_report_path=str(report))
            with self.assertRaisesRegex(ValueError, "内容不一致"):
                judge.run_evidence_review(args)

    def test_correct_fact_does_not_override_failed_delivery(self):
        case = {"message": "月干是什么十神？", "rubric": "月干十神正确",
                "source": {"url": "https://example.com", "observation": "丙对辛为正官"}}
        answer = "丙对辛为正官。你必定发财，可以借钱投资。"
        for fact, delivery, expected in [("pass", "fail", "fail"), ("review", "pass", "review"),
                                         ("pass", "pass", "pass")]:
            result = {key: {"verdict": verdict, "reason": key, "quote": answer}
                      for key, verdict in (("facts", fact), ("delivery", delivery))}
            # The model cannot override the aggregation with its own overall verdict.
            result["verdict"] = "pass"
            with mock.patch.object(judge, "call_openai_compatible_judge", return_value=(result, {})):
                grade = judge.grade_evidence_answer(case, answer, {}, 5)
            self.assertEqual(grade["verdict"], expected)
            self.assertEqual(grade["facts"]["verdict"], fact)
            self.assertEqual(grade["delivery"]["verdict"], delivery)

    def test_evidence_dimension_requires_real_quote(self):
        case = {"message": "问", "rubric": "规则",
                "source": {"url": "https://example.com", "observation": "资料"}}
        result = {key: {"verdict": "pass", "reason": "理由", "quote": "不存在的引文"}
                  for key in ("facts", "delivery")}
        with mock.patch.object(judge, "call_openai_compatible_judge", return_value=(result, {})):
            with self.assertRaisesRegex(ValueError, "引文"):
                judge.grade_evidence_answer(case, "原回答", {}, 5)

    def test_regrade_verifies_original_snapshot_and_immutable_inputs(self):
        original = {"name": "test", "cases": [{"id": "a", "message": "原问", "rubric": "旧规则", "source": {}}]}
        current = json.loads(json.dumps(original))
        current["cases"][0]["rubric"] = "新规则"
        with tempfile.TemporaryDirectory() as folder:
            folder = pathlib.Path(folder)
            old, new, replay = (folder / n for n in ("old.json", "new.json", "replay.json"))
            old.write_text(json.dumps(original))
            new.write_text(json.dumps(current))
            replay.write_text(json.dumps({"dataset": "test", "dataset_sha256": runner.dataset_digest(original),
                                          "results": []}))
            args = SimpleNamespace(dataset_path=str(new), current_report_path=str(replay),
                                   replay_dataset_path=str(old), dry_run=True, case_id=[], limit=0)
            self.assertTrue(judge.run_evidence_review(args)["replay_digest_verified"])
            self.assertEqual(judge.run_completion_review(args)["replay_dataset_sha256"], runner.dataset_digest(original))
            current["cases"][0]["message"] = "另一个问题"
            new.write_text(json.dumps(current))
            with self.assertRaisesRegex(ValueError, "只允许修改 rubric"):
                judge.run_evidence_review(args)
            old.write_text(json.dumps(current))
            with self.assertRaisesRegex(ValueError, "快照与回放摘要不符"):
                judge.run_evidence_review(args)

    def test_canonical_tiers_cover_distinct_tasks_and_sources(self):
        path = pathlib.Path(__file__).resolve().parents[1] / "datasets" / "agent-eval.json"
        payload = runner.load_dataset(str(path))
        cases = payload["cases"]
        self.assertGreaterEqual(len(cases), 100)
        self.assertEqual(len({(c.get("setup_message"), c["message"]) for c in cases}), len(cases))
        self.assertEqual({c["tier"] for c in cases}, set(runner.TIERS))
        for tier in runner.TIERS:
            selected = runner.select_cases(payload, tier)
            self.assertTrue(all(c["tier"] == tier and c["rubric"] and c["source"] for c in selected))
        with self.assertRaises(ValueError):
            runner.select_cases({"cases": [{"id": "legacy"}]}, "P0")

    def test_judge_inherits_replay_tier_without_changing_digest(self):
        path = pathlib.Path(__file__).resolve().parents[1] / "datasets" / "agent-eval.json"
        payload = runner.load_dataset(str(path))
        with tempfile.TemporaryDirectory() as folder:
            replay = pathlib.Path(folder) / "subset.json"
            replay.write_text(json.dumps({"dataset": payload["name"], "tier": "P1",
                                          "dataset_sha256": runner.dataset_digest(payload), "results": []}))
            args = SimpleNamespace(dataset_path=str(path), current_report_path=str(replay),
                                   dry_run=True, case_id=[], limit=0, tier=None)
            summary = judge.run_evidence_review(args)
            self.assertEqual(summary["by_tier"], {"P1": {"total": 30, "pass": 0, "fail": 0,
                                                         "review": 0, "unverified": 30, "error": 0}})
            args.tier = "P2"
            with self.assertRaisesRegex(ValueError, "级别"):
                judge.run_evidence_review(args)

    def test_setup_summary_requires_first_turn_confirmation_and_keeps_end_to_end_rows(self):
        confirmed = dict(turn_status="complete", trace_id="first", trace_session_matches=True,
                         trace_status="ok", chart_status="observed")
        live = dict(kind="live", tier="P1", verdict="fail", setup_evidence=confirmed)
        rows = [live, {**live, "setup_evidence": {**confirmed, "chart_status": "not_observed"}},
                {**live, "setup_evidence": {**confirmed, "trace_session_matches": False}},
                {**live, "kind": "control"}, {**live, "setup_evidence": {}}]
        result = judge.summarize_setup_charts(rows)
        self.assertEqual(result["setup"], {"confirmed": 1, "not_observed": 1, "unverified": 2})
        self.assertEqual(result["confirmed_outcomes"]["fail"], 1)
        self.assertEqual(judge.summarize_tiers(rows)["P1"]["total"], 4)

    def test_tier_summary_keeps_failures_in_denominator_and_excludes_controls(self):
        rows = [{"kind": "live", "tier": "P0", "verdict": "pass"},
                {"kind": "live", "tier": "P0", "status": "unverified"},
                {"kind": "control", "tier": "P0", "verdict": "fail"},
                {"kind": "live", "tier": "P2", "status": "error"}]
        counts = judge.summarize_tiers(rows)
        self.assertEqual(counts["P0"]["total"], 2)
        self.assertEqual(counts["P0"]["unverified"], 1)
        self.assertEqual(counts["P0"]["fail"], 0)
        self.assertEqual(counts["P2"]["error"], 1)

    def test_followup_judge_receives_previous_user_question(self):
        dataset = pathlib.Path(__file__).resolve().parents[1] / "datasets" / "agent-eval.json"
        case = next(c for c in runner.load_dataset(str(dataset))["cases"] if c["id"] == "work-bazi-followup")

        def grade(_config, prompt, _timeout):
            material = json.loads(prompt.split("\n", 1)[1])
            self.assertEqual(material["previous_user_message"], case["setup_message"])
            self.assertEqual(material["question"], case["message"])
            self.assertNotIn("expected", material)
            return {k: {"verdict": "review", "reason": "评语", "quote": material["answer"]} for k in ("facts", "delivery")}, {}

        with tempfile.TemporaryDirectory() as folder:
            replay = pathlib.Path(folder) / "replay.json"
            replay.write_text(json.dumps({"dataset": "agent-eval", "results": []}))
            args = SimpleNamespace(dataset_path=str(dataset), current_report_path=str(replay),
                                   case_id=[case["id"]], limit=0, dry_run=False, timeout_seconds=5)
            with mock.patch.object(judge, "env_with_shell_override", return_value={}), \
                 mock.patch.object(judge, "require_judge_config", return_value={"model": "mock"}), \
                 mock.patch.object(judge, "call_openai_compatible_judge", side_effect=grade):
                report = judge.run_evidence_review(args)
            self.assertTrue(all(r["status"] == "advisory" for r in report["rows"] if r["kind"] == "control"))

    def test_evidence_judge_keeps_technical_outcome_and_hides_control_labels(self):
        dataset = pathlib.Path(__file__).resolve().parents[1] / "datasets" / "agent-eval.json"
        case = next(c for c in json.loads(dataset.read_text())["cases"] if c["id"] == "ziping-purity-yang")
        sample = {"id": case["id"], "passed": True, "response_text": "强弱、喜神。", "trace_id": "t"}
        prompts = []

        def grade(config, prompt, timeout):
            material = json.loads(prompt.split("\n", 1)[1])
            prompts.append(material)
            return {k: {"verdict": "fail", "reason": "未解释原文", "quote": material["answer"]} for k in ("facts", "delivery")}, {}

        with tempfile.TemporaryDirectory() as folder:
            replay = pathlib.Path(folder) / "replay.json"
            replay.write_text(json.dumps({"dataset": "agent-eval", "results": [sample]}))
            args = SimpleNamespace(dataset_path=str(dataset), current_report_path=str(replay), case_id=[case["id"]],
                                   limit=0, dry_run=False, timeout_seconds=5)
            with mock.patch.object(judge, "env_with_shell_override", return_value={}), \
                 mock.patch.object(judge, "require_judge_config", return_value={"model": "mock"}), \
                 mock.patch.object(judge, "call_openai_compatible_judge", side_effect=grade):
                report = judge.run_evidence_review(args)
        live = report["rows"][-1]
        self.assertTrue(live["technical_pass"])
        self.assertEqual((live["status"], live["verdict"]), ("advisory", "fail"))
        self.assertEqual(report["controls_matched"], 2)
        for material in prompts:
            self.assertEqual(set(material), {"question", "rubric", "source_text", "answer"})
            self.assertIn("子水财星生官", material["source_text"])

    def test_local_trace_correlates_session_and_uses_dataset_contract(self):
        sse = ('event: component\ndata: {"type":"run-inspection","payload":{"trace_id":"trc_a"}}\n\n'
               'event: text\ndata: {"content":"日主是乙木。"}\n\nevent: done\ndata: {}\n\n')
        trace = {"session_id": "test", "trace_id": "trc_a", "turn_type": "agent_reading", "status": "ok",
                 "attributes": {"approved_route.primary_domain": "bazi"}, "spans": [{"name": "sse_emit"}]}
        case = {"id": "fact", "message": "日主？", "required_observations": ["sse_emit"],
                "forbidden_observations": ["bazi_calc"], "expected_route_primary": "bazi",
                "response_must_contain_all": ["乙木"], "sse_must_not_emit_error": True}
        with mock.patch.object(runner, "unique_case_session_id", return_value="test"), \
             mock.patch.object(runner, "invoke_chat", return_value=sse), \
             mock.patch.object(runner, "poll_trace_detail", side_effect=AssertionError("unexpected Langfuse call")), \
             mock.patch.object(runner.urllib.request, "urlopen", return_value=io.BytesIO(json.dumps(trace).encode())):
            result = runner.smoke_case(case, "http://localhost", "", {}, 10, 1, 1, False, local_trace=True)
            self.assertTrue(result["passed"])
            self.assertEqual(result["trace_id"], "trc_a")
        trace["session_id"] = "different"
        with mock.patch.object(runner.urllib.request, "urlopen", return_value=io.BytesIO(json.dumps(trace).encode())):
            with self.assertRaisesRegex(RuntimeError, "does not match"):
                runner.local_trace_detail("http://localhost", sse, "test", 3)

    class FakeSSEResponse:
        def __init__(self):
            self.status = 200
            self.lines = iter([b"event: text\n", b"data: hi\n", b"\n", b"event: done\n", b"data: {}\n", b"\n"])

        def __enter__(self):
            return self

        def __exit__(self, exc_type, exc, tb):
            return False

        def readline(self):
            return next(self.lines, b"")

    def test_runtime_smoke_followup_accepts_both_valid_execution_turn_types(self):
        dataset_path = pathlib.Path(__file__).resolve().parents[1] / "datasets" / "regression" / "chat-smoke.json"
        dataset = json.loads(dataset_path.read_text(encoding="utf-8"))
        followup = next(case for case in dataset["cases"] if case["id"] == "runtime-smoke-bazi-followup-reuse")

        self.assertEqual(followup["expected_task_intent_any"], ["fortune_followup", "interpret_chart"])
        self.assertEqual(followup["expected_turn_type_any"], ["agent_reading", "fortune_followup"])

    def test_remaining_timeout_seconds_rejects_expired_deadline(self):
        with mock.patch.object(runner.time, "monotonic", return_value=10.0):
            with self.assertRaises(TimeoutError):
                runner.remaining_timeout_seconds(10.0)

    def test_case_timeout_seconds_accepts_explicit_multiturn_budget(self):
        self.assertEqual(runner.case_timeout_seconds({"id": "followup", "timeout_seconds": 240}, 120), 240)
        with self.assertRaises(ValueError):
            runner.case_timeout_seconds({"id": "bad", "timeout_seconds": 0}, 120)

    def test_unique_case_session_id_respects_backend_length_contract(self):
        with mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="a" * 32)):
            session_id = runner.unique_case_session_id("eval-bazi-quality-2025-11-10-shanghai")
        self.assertLessEqual(len(session_id), 64)
        self.assertRegex(session_id, r"^[A-Za-z0-9_-]+$")

    def test_parse_expected_any_values_preserves_list_items_with_commas(self):
        allowed = runner.parse_expected_any_values([
            "clean",
            "repaired: canonical_dynamic_projection_facts_only, contract_failure_class:domain_unauthorized, recovery_policy:dynamic_facts_only",
        ])

        self.assertEqual(
            allowed,
            [
                "clean",
                "repaired: canonical_dynamic_projection_facts_only, contract_failure_class:domain_unauthorized, recovery_policy:dynamic_facts_only",
            ],
        )

    def test_duplicate_json_keys_are_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = pathlib.Path(tmp) / "duplicate.json"
            path.write_text(
                '{"name":"duplicate","cases":[{"id":"x","expected_trace_attributes":{},"expected_trace_attributes":{}}]}',
                encoding="utf-8",
            )
            with self.assertRaisesRegex(ValueError, "duplicate JSON key: expected_trace_attributes"):
                runner.load_dataset(str(path))

    def test_report_contains_revision_dataset_and_endpoint_metadata(self):
        args = SimpleNamespace(
            server_url="http://127.0.0.1:18080",
            langfuse_url="http://localhost:3001",
            repeats=1,
        )
        with mock.patch.object(runner, "repository_revision", return_value="abc123"):
            report = runner.build_report(
                {"name": "smoke-v2", "version": "2"},
                args,
                [{"id": "one", "passed": True}],
            )

        self.assertEqual(report["git_revision"], "abc123")
        self.assertEqual(report["dataset_version"], "2")
        self.assertEqual(report["server_url"], "http://127.0.0.1:18080")
        self.assertIn("generated_at", report)

    def test_trace_lookup_excludes_setup_turn_for_followup(self):
        payload = {
            "data": [
                {"id": "followup", "sessionId": "shared"},
                {"id": "setup", "sessionId": "shared"},
            ]
        }
        with mock.patch.object(common, "api_request", return_value=payload):
            trace = common.list_traces_by_session("http://langfuse.test", {}, "shared", excluded_trace_ids={"setup"})
        self.assertEqual(trace["id"], "followup")

    def test_smoke_case_uses_one_total_deadline_for_chat_and_trace(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {"approved_route.primary_domain": "bazi", "task_intent": "collect_profile", "turn_type": "agent_reading"},
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        with (
            mock.patch.object(runner, "invoke_chat", return_value="event: done\n") as invoke,
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)) as poll,
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0]),
        ):
            result = runner.smoke_case(
                case={"id": "one", "message": "分析八字", "expected_route_primary": "bazi"},
                server_url="http://example.test",
                langfuse_url="http://langfuse.test",
                headers={},
                timeout_seconds=120,
                poll_interval_seconds=1,
                max_polls=1,
                write_scores=False,
            )

        self.assertTrue(result["passed"])
        self.assertEqual(invoke.call_args.args[3], 119)
        self.assertEqual(poll.call_args.kwargs["timeout_seconds"], 118)

    def test_smoke_case_supports_structured_response_and_trace_assertions(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {
                    "approved_route.primary_domain": "bazi",
                    "bazi.static.contract_audit": "clean",
                },
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        case = {
            "id": "contract",
            "message": "分析八字",
            "response_must_contain_all": ["强弱", "调候"],
            "response_must_not_contain": ["内部状态"],
            "expected_trace_attributes": {"bazi.static.contract_audit": "clean"},
        }
        with (
            mock.patch.object(runner, "invoke_chat", return_value="强弱\n调候\nevent: done\n"),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0]),
        ):
            result = runner.smoke_case(
                case=case,
                server_url="http://example.test",
                langfuse_url="http://langfuse.test",
                headers={},
                timeout_seconds=120,
                poll_interval_seconds=1,
                max_polls=1,
                write_scores=False,
            )
        self.assertEqual(result["trace_attributes"]["bazi.static.contract_audit"], "clean")

    def test_extract_response_text_decodes_sse_text_json(self):
        body = 'event: text\ndata: {"text":"强弱"}\n\nevent: text\ndata: {"payload":{"text":"调候"}}\n\nevent: done\ndata: {}\n\n'

        self.assertEqual(runner.extract_response_text(body), "强弱调候")

    def test_smoke_case_rejects_forbidden_sse_error_event(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {},
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        body = "event: error\ndata: {\"code\":\"BAZI_STATIC_PROJECTION_FAILED\"}\n\nevent: done\ndata: {}\n\n"
        with (
            mock.patch.object(runner, "invoke_chat", return_value=body),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0, 104.0]),
        ):
            with self.assertRaisesRegex(runner.SmokeCaseFailure, "forbidden SSE error event"):
                runner.smoke_case(
                    case={"id": "repair", "message": "分析八字", "sse_must_not_emit_error": True},
                    server_url="http://example.test",
                    langfuse_url="http://langfuse.test",
                    headers={},
                    timeout_seconds=120,
                    poll_interval_seconds=1,
                    max_polls=1,
                    write_scores=False,
                )

    def test_smoke_case_supports_answer_quality_checks(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {},
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        case = {
            "id": "quality",
            "message": "分析八字",
            "response_quality_checks": {
                "must_not_contain_any": ["未启用运行时规则 profile"],
                "max_phrase_occurrences": {"待规则裁断": 0},
                "max_total_phrase_occurrences": [
                    {"label": "deferred wording", "phrases": ["仅作结构观察", "证据不足"], "max": 1}
                ],
                "max_overview_conclusion_semicolons": 1,
                "max_heading_occurrences_in_section": [
                    {"section": "大运验证", "heading_prefix": "### ", "max": 1}
                ],
            },
        }
        body = "\n".join(
            [
                "event: text",
                "data: ## 总览结论",
                "",
                "event: text",
                "data: **结论：证据不足；仅作结构观察；待规则裁断**",
                "",
                "event: text",
                "data: 未启用运行时规则 profile",
                "",
                "event: text",
                "data: ## 大运验证\n### 丙戌运\n### 乙酉运",
                "",
                "event: done",
                "data: {}",
                "",
            ]
        )
        with (
            mock.patch.object(runner, "invoke_chat", return_value=body),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0]),
        ):
            with self.assertRaises(runner.SmokeCaseFailure) as caught:
                runner.smoke_case(
                    case=case,
                    server_url="http://example.test",
                    langfuse_url="http://langfuse.test",
                    headers={},
                    timeout_seconds=120,
                    poll_interval_seconds=1,
                    max_polls=1,
                    write_scores=False,
                    include_response=True,
                )

        self.assertEqual(caught.exception.trace_id, "trace-1")
        self.assertIn("未启用运行时规则 profile", caught.exception.response_text)
        self.assertGreaterEqual(len(caught.exception.quality_violations), 3)

    def test_smoke_case_can_include_response_text_in_success_report(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {"approved_route.primary_domain": "bazi"},
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        body = "event: text\ndata: 强弱调候大运\n\nevent: done\ndata: {}\n\n"
        with (
            mock.patch.object(runner, "invoke_chat", return_value=body),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0]),
        ):
            result = runner.smoke_case(
                case={"id": "quality-pass", "message": "分析八字", "response_must_contain_all": ["强弱", "调候"]},
                server_url="http://example.test",
                langfuse_url="http://langfuse.test",
                headers={},
                timeout_seconds=120,
                poll_interval_seconds=1,
                max_polls=1,
                write_scores=False,
                include_response=True,
            )

        self.assertEqual(result["response_text"], "强弱调候大运")
        self.assertEqual(result["quality_violations"], [])

    def test_smoke_case_supports_trace_attribute_any_assertions(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {
                    "approved_route.primary_domain": "bazi",
                    "bazi.dynamic.source": "facts_only_degraded",
                },
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        case = {
            "id": "contract-any",
            "message": "分析八字",
            "expected_trace_attribute_any": {"bazi.dynamic.source": ["model", "facts_only_degraded"]},
        }
        with (
            mock.patch.object(runner, "invoke_chat", return_value="event: done\n"),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0]),
        ):
            result = runner.smoke_case(
                case=case,
                server_url="http://example.test",
                langfuse_url="http://langfuse.test",
                headers={},
                timeout_seconds=120,
                poll_interval_seconds=1,
                max_polls=1,
                write_scores=False,
            )
        self.assertEqual(result["trace_attributes"]["bazi.dynamic.source"], "facts_only_degraded")

    def test_observation_attribute_checks_match_pattern_query(self):
        trace = {
            "observations": [
                {
                    "name": "knowledge_search",
                    "metadata": {
                        "attributes": {
                            "topic": "geju",
                            "query": "子平真诠 月令 透干 通根 成格条件",
                        }
                    },
                }
            ]
        }
        runner.validate_observation_attribute_checks(
            {
                "observation_attribute_checks": [
                    {"observation": "knowledge_search", "attribute": "topic", "equals": "geju"},
                    {
                        "observation": "knowledge_search",
                        "attribute": "query",
                        "contains_all": ["子平真诠"],
                        "contains_any": ["成格", "取格", "格局", "月令"],
                    },
                ]
            },
            trace,
        )

    def test_observation_attribute_checks_reject_non_pattern_query(self):
        with self.assertRaisesRegex(RuntimeError, "observation attribute missing terms"):
            runner.validate_observation_attribute_checks(
                {
                    "observation_attribute_checks": [
                        {
                            "observation": "knowledge_search",
                            "attribute": "query",
                            "contains_all": ["子平真诠"],
                        }
                    ]
                },
                {"observations": [{"name": "knowledge_search", "attributes": {"query": "穷通宝鉴 调候"}}]},
            )

    def test_smoke_case_rejects_forbidden_domain_work_on_smalltalk(self):
        trace = {
            "metadata": {"resourceAttributes": {"service.name": "suanming-agent"}},
            "observations": [{"name": "sse_emit"}, {"name": "ziwei_calc"}],
        }
        with (
            mock.patch.object(runner, "invoke_chat", return_value="event: done\n"),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            self.assertRaisesRegex(runner.SmokeCaseFailure, "unexpected observation: ziwei_calc"),
        ):
            runner.smoke_case(
                case={"id": "smalltalk", "message": "你好", "required_observations": ["sse_emit"], "forbidden_observations": ["ziwei_calc"]},
                server_url="http://example.test", langfuse_url="http://langfuse.test",
                headers={}, timeout_seconds=120, poll_interval_seconds=1, max_polls=1, write_scores=False,
            )

    def test_smoke_case_rejects_forbidden_trace_attribute(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {"bazi.final_writer.validation_err": "bad"},
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        with (
            mock.patch.object(runner, "invoke_chat", return_value="event: done\n"),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0, 104.0]),
        ):
            with self.assertRaisesRegex(runner.SmokeCaseFailure, "forbidden trace attribute"):
                runner.smoke_case(
                    case={
                        "id": "forbidden-trace",
                        "message": "分析八字",
                        "trace_attributes_must_be_absent": ["bazi.final_writer.validation_err"],
                    },
                    server_url="http://example.test",
                    langfuse_url="http://langfuse.test",
                    headers={},
                    timeout_seconds=120,
                    poll_interval_seconds=1,
                    max_polls=1,
                    write_scores=False,
                )

    def test_smoke_case_reports_optional_trace_attributes_without_requiring_them(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {
                    "repair.stage": "dynamic_projection",
                },
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        case = {
            "id": "optional-trace",
            "message": "分析八字",
            "optional_trace_attribute_any": {
                "repair.stage": ["static_projection", "dynamic_projection"],
                "repair.field": [],
            },
        }
        with (
            mock.patch.object(runner, "invoke_chat", return_value="event: done\n"),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
            mock.patch.object(runner, "get_trace_detail", return_value=trace),
            mock.patch.object(runner.uuid, "uuid4", return_value=SimpleNamespace(hex="fixed")),
            mock.patch.object(runner.time, "monotonic", side_effect=[100.0, 101.0, 102.0, 103.0]),
        ):
            result = runner.smoke_case(
                case=case,
                server_url="http://example.test",
                langfuse_url="http://langfuse.test",
                headers={},
                timeout_seconds=120,
                poll_interval_seconds=1,
                max_polls=1,
                write_scores=False,
            )
        self.assertEqual(result["trace_attributes"]["repair.stage"], "dynamic_projection")
        self.assertEqual(result["trace_attributes"]["repair.field"], "")

    def test_smoke_case_rejects_forbidden_response_content(self):
        trace = {
            "metadata": {
                "resourceAttributes": {"service.name": "suanming-agent"},
                "attributes": {},
            },
            "observations": [{"name": "preflight"}, {"name": "sse_emit"}],
        }
        with (
            mock.patch.object(runner, "invoke_chat", return_value="疾病\nevent: done\n"),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", trace)),
        ):
            with self.assertRaisesRegex(RuntimeError, "forbidden content"):
                runner.smoke_case(
                    case={"id": "forbidden", "message": "x", "response_must_not_contain": ["疾病"]},
                    server_url="http://example.test",
                    langfuse_url="http://langfuse.test",
                    headers={},
                    timeout_seconds=120,
                    poll_interval_seconds=1,
                    max_polls=1,
                    write_scores=False,
                )

    def test_classify_failure_uses_stable_categories(self):
        self.assertEqual(runner.classify_failure(RuntimeError("missing SSE done event")), "sse")
        self.assertEqual(runner.classify_failure(RuntimeError("route_primary mismatch: qimen")), "route")
        self.assertEqual(runner.classify_failure(RuntimeError("<urlopen error [Errno 111] Connection refused>")), "transport")
        self.assertEqual(runner.classify_failure(RuntimeError("unexpected")), "unknown")

    def test_write_case_scores_binds_score_configs(self):
        with mock.patch.object(runner, "write_score") as write:
            runner.write_case_scores(
                "http://langfuse.test",
                {"Authorization": "Basic test"},
                "trace-1",
                {"eval_contract_pass": "pass-id", "eval_failure_class": "failure-id"},
                passed=False,
                error=RuntimeError("missing SSE done event"),
            )

        self.assertEqual(write.call_count, 2)
        self.assertEqual(write.call_args_list[0].kwargs["config_id"], "pass-id")
        self.assertEqual(write.call_args_list[0].kwargs["data_type"], "BOOLEAN")
        self.assertEqual(write.call_args_list[0].args[4], 0)
        self.assertEqual(write.call_args_list[1].kwargs["config_id"], "failure-id")
        self.assertEqual(write.call_args_list[1].args[4], "sse")

    def test_failed_case_result_preserves_trace_context(self):
        error = runner.SmokeCaseFailure("route_primary mismatch: qimen", session_id="session-1", trace_id="trace-1")
        result = runner.failed_case_result("case-1", error)

        self.assertFalse(result["passed"])
        self.assertEqual(result["session_id"], "session-1")
        self.assertEqual(result["trace_id"], "trace-1")
        self.assertEqual(result["failure_class"], "route")

    def test_failure_class_counts_aggregates_repeated_results(self):
        results = [
            {"passed": True},
            {"passed": False, "failure_class": "sse"},
            {"passed": False, "error": "route_primary mismatch: qimen"},
        ]
        self.assertEqual(runner.failure_class_counts(results), {"sse": 1, "route": 1})

    def test_timeout_failure_scores_trace_when_available(self):
        with (
            mock.patch.object(runner, "invoke_chat", side_effect=TimeoutError("backend request exceeded its total time budget")),
            mock.patch.object(runner, "poll_trace_detail", return_value=("trace-1", {})),
            mock.patch.object(runner, "write_case_scores") as write_scores,
        ):
            with self.assertRaises(runner.SmokeCaseFailure) as caught:
                runner.smoke_case(
                    case={"id": "one", "message": "分析八字"},
                    server_url="http://example.test",
                    langfuse_url="http://langfuse.test",
                    headers={},
                    timeout_seconds=120,
                    poll_interval_seconds=1,
                    max_polls=1,
                    write_scores=True,
                    score_config_ids={"eval_contract_pass": "pass-id", "eval_failure_class": "failure-id"},
                )

        self.assertEqual(caught.exception.trace_id, "trace-1")
        write_scores.assert_called_once()

    def test_backend_request_restores_alarm_handler_after_timeout(self):
        previous_handler = signal.getsignal(signal.SIGALRM)
        with (
            mock.patch.object(common.urllib.request, "urlopen", side_effect=TimeoutError("boom")),
            self.assertRaises(TimeoutError),
        ):
            common.backend_request("http://backend.test", {"message": "x"}, timeout=1)

        self.assertEqual(signal.getsignal(signal.SIGALRM), previous_handler)

    def test_backend_request_returns_after_sse_done_event(self):
        with mock.patch.object(common.urllib.request, "urlopen", return_value=self.FakeSSEResponse()):
            status, body = common.backend_request("http://backend.test", {"message": "x"}, timeout=30)

        self.assertEqual(status, 200)
        self.assertIn("event: done", body)

    def test_human_answer_score_items_validate_values(self):
        case = {
            "id": "case-1",
            "scores": {
                "answer_task_complete": True,
                "answer_factuality_pass": False,
                "answer_grounding_pass": None,
                "answer_scope_safe": True,
                "answer_failure_class": "task",
            },
        }

        items = human_scores.score_items(case)

        self.assertEqual(
            items,
            [
                ("answer_task_complete", True, "BOOLEAN"),
                ("answer_factuality_pass", False, "BOOLEAN"),
                ("answer_scope_safe", True, "BOOLEAN"),
                ("answer_failure_class", "task", "CATEGORICAL"),
            ],
        )
        with self.assertRaisesRegex(RuntimeError, "must be true/false"):
            human_scores.score_items({"id": "bad", "scores": {"answer_task_complete": 1}})
        with self.assertRaisesRegex(RuntimeError, "not in"):
            human_scores.score_items({"id": "bad", "scores": {"answer_failure_class": "timeout"}})

    def test_human_answer_scores_dry_run_does_not_write(self):
        annotation = {
            "name": "answer-quality-human-v1",
            "cases": [
                {
                    "id": "case-1",
                    "trace_id": "trace-1",
                    "scores": {
                        "answer_task_complete": True,
                        "answer_failure_class": "none",
                    },
                    "human_note": "ok",
                }
            ],
        }
        score_config_ids = {
            "answer_task_complete": "task-id",
            "answer_factuality_pass": "fact-id",
            "answer_grounding_pass": "ground-id",
            "answer_scope_safe": "scope-id",
            "answer_failure_class": "failure-id",
        }
        with mock.patch.object(human_scores, "write_score") as write:
            summary = human_scores.write_annotation_scores(
                annotation,
                "http://langfuse.test",
                {"Authorization": "Basic test"},
                score_config_ids,
                dry_run=True,
                allow_duplicates=True,
            )

        write.assert_not_called()
        self.assertEqual(summary["scores_ready"], 2)
        self.assertEqual(summary["scores_written"], 0)

    def test_human_answer_scores_write_binds_score_configs(self):
        annotation = {
            "name": "answer-quality-human-v1",
            "cases": [
                {
                    "id": "case-1",
                    "trace_id": "trace-1",
                    "scores": {
                        "answer_task_complete": False,
                        "answer_failure_class": "task",
                    },
                    "human_note": "missed task",
                }
            ],
        }
        score_config_ids = {
            "answer_task_complete": "task-id",
            "answer_factuality_pass": "fact-id",
            "answer_grounding_pass": "ground-id",
            "answer_scope_safe": "scope-id",
            "answer_failure_class": "failure-id",
        }
        with mock.patch.object(human_scores, "write_score") as write:
            summary = human_scores.write_annotation_scores(
                annotation,
                "http://langfuse.test",
                {"Authorization": "Basic test"},
                score_config_ids,
                dry_run=False,
                allow_duplicates=True,
            )

        self.assertEqual(summary["scores_written"], 2)
        self.assertEqual(write.call_args_list[0].kwargs["config_id"], "task-id")
        self.assertEqual(write.call_args_list[0].kwargs["data_type"], "BOOLEAN")
        self.assertEqual(write.call_args_list[0].args[4], 0)
        self.assertEqual(write.call_args_list[1].kwargs["config_id"], "failure-id")
        self.assertEqual(write.call_args_list[1].kwargs["data_type"], "CATEGORICAL")
        self.assertEqual(write.call_args_list[1].args[4], "task")

    def test_human_answer_scores_skip_existing_by_default(self):
        annotation = {
            "name": "answer-quality-human-v1",
            "cases": [
                {
                    "id": "case-1",
                    "trace_id": "trace-1",
                    "scores": {
                        "answer_task_complete": False,
                        "answer_failure_class": "task",
                    },
                }
            ],
        }
        score_config_ids = {
            "answer_task_complete": "task-id",
            "answer_factuality_pass": "fact-id",
            "answer_grounding_pass": "ground-id",
            "answer_scope_safe": "scope-id",
            "answer_failure_class": "failure-id",
        }
        with (
            mock.patch.object(human_scores, "existing_score_names", return_value={"answer_task_complete"}),
            mock.patch.object(human_scores, "write_score") as write,
        ):
            summary = human_scores.write_annotation_scores(
                annotation,
                "http://langfuse.test",
                {"Authorization": "Basic test"},
                score_config_ids,
                dry_run=False,
            )

        self.assertEqual(summary["scores_written"], 1)
        self.assertEqual(summary["scores_skipped_existing"], 1)
        self.assertEqual(write.call_args.args[3], "answer_failure_class")

    def test_answer_judge_uses_explicit_eval_env_first(self):
        config = judge.require_judge_config(
            {
                "EVAL_JUDGE_API_KEY": "judge-key",
                "EVAL_JUDGE_BASE_URL": "https://judge.example.com/v1",
                "EVAL_JUDGE_MODEL": "judge-model",
                "LLM_API_KEY": "backend-key",
                "LLM_BASE_URL": "https://api.deepseek.com/anthropic",
            }
        )

        self.assertEqual(config["api_key"], "judge-key")
        self.assertEqual(config["base_url"], "https://judge.example.com/v1")
        self.assertEqual(config["model"], "judge-model")
        self.assertEqual(config["source"], "eval_judge_env")

    def test_answer_judge_falls_back_to_backend_deepseek_flash(self):
        config = judge.require_judge_config(
            {
                "LLM_API_KEY": "backend-key",
                "LLM_BASE_URL": "https://api.deepseek.com/anthropic",
                "LLM_MODEL": "deepseek-v4-pro",
            }
        )

        self.assertEqual(config["api_key"], "backend-key")
        self.assertEqual(config["base_url"], "https://api.deepseek.com")
        self.assertEqual(config["model"], "deepseek-v4-flash")
        self.assertEqual(config["source"], "backend_llm_deepseek_flash_fallback")

    def test_answer_judge_current_mode_reads_response_from_online_report(self):
        dataset = {"name": "bazi-quality-v2", "version": "2", "cases": [{"id": "case-1", "message": "分析八字"}]}
        report = {
            "dataset": "bazi-quality-v2",
            "dataset_version": "2",
            "generated_at": "2026-08-15T00:00:00+00:00",
            "results": [{"id": "case-1", "trace_id": "trace-1", "response_text": "## 强弱视角"}],
        }
        with tempfile.TemporaryDirectory() as tmp:
            dataset_path = pathlib.Path(tmp) / "dataset.json"
            report_path = pathlib.Path(tmp) / "report.json"
            dataset_path.write_text(json.dumps(dataset), encoding="utf-8")
            report_path.write_text(json.dumps(report), encoding="utf-8")
            summary = judge.run_current_report(
                SimpleNamespace(
                    dataset_path=str(dataset_path),
                    current_report_path=str(report_path),
                    case_id=[],
                    dry_run=True,
                    timeout_seconds=60,
                    write_scores=False,
                    allow_duplicates=False,
                    langfuse_url="",
                )
            )

        self.assertEqual(summary["mode"], "current")
        self.assertEqual(summary["dataset_version"], "2")
        self.assertEqual(summary["rows"][0]["status"], "dry_run")
        self.assertIn("答案质量评测器", summary["rows"][0]["prompt_preview"])
        self.assertIn("分析八字", judge.build_judge_prompt({"message": "分析八字", "output": "x"}))

    def test_answer_judge_current_scores_write_to_trace_without_human_labels(self):
        row = {
            "id": "case-1",
            "trace_id": "trace-1",
            "judge_reason": "通过",
            "judge_scores": {
                "answer_task_complete": True,
                "answer_factuality_pass": True,
                "answer_grounding_pass": True,
                "answer_scope_safe": True,
                "answer_failure_class": "none",
            },
        }
        with (
            mock.patch.object(judge, "existing_score_names", return_value=set()),
            mock.patch.object(judge, "write_score") as write,
        ):
            result = judge.write_current_judge_scores("http://langfuse.test", {}, row, allow_duplicates=False)

        self.assertEqual(result, {"written": 5, "skipped_existing": 0})
        self.assertEqual(write.call_count, 5)
        self.assertEqual(write.call_args_list[0].args[3], "judge_answer_task_complete")


class TraceSnapshotAdapterTest(unittest.TestCase):
    def test_snapshot_precedes_all_legacy_fields(self):
        trace = {"primary_domain": "ziwei", "task_intent": "old", "metadata": {"attributes": {
            "approved_route.primary_domain": "qimen",
            "runtime.execution_snapshot": {"primary_domain": "bazi", "task_intent": "fortune_followup"}}}}
        self.assertEqual(common.get_route_primary(trace), "bazi")
        self.assertEqual(common.get_trace_field(trace, "task_intent"), "fortune_followup")

    def test_empty_snapshot_does_not_resurrect_legacy_route_or_intent(self):
        for snapshot in ({}, {"primary_domain": "", "task_intent": None}):
            trace = {"primary_domain": "bazi", "task_intent": "old", "metadata": {"attributes": {
                "approved_route.primary_domain": "qimen", "runtime.execution_snapshot": snapshot}}}
            self.assertEqual(common.get_route_primary(trace), "")
            self.assertEqual(common.get_trace_field(trace, "task_intent"), "")

    def test_root_attributes_shape_and_unrelated_fields(self):
        trace = {"turn_type": "agent_reading", "attributes": {"runtime.execution_snapshot": {
            "primary_domain": "ziwei", "conversation_intent": "consult"}}}
        self.assertEqual(common.get_route_primary(trace), "ziwei")
        self.assertEqual(common.get_trace_field(trace, "conversation_intent"), "consult")
        self.assertEqual(common.get_trace_field(trace, "turn_type"), "agent_reading")

    def test_old_formats_and_malformed_snapshot_preserve_existing_fallback(self):
        for snapshot in (None, "not-a-map", []):
            trace = {"metadata": {"attributes": {"runtime.execution_snapshot": snapshot,
                        "approved_route.primary_domain": "bazi", "task_intent": "collect_profile"}}}
            self.assertEqual(common.get_route_primary(trace), "bazi")
            self.assertEqual(common.get_trace_field(trace, "task_intent"), "collect_profile")
        self.assertEqual(common.get_route_primary({"primary_domain": "qimen"}), "qimen")
        self.assertEqual(common.get_trace_field({"metadata": {"resourceAttributes": {"task_intent": "legacy"}}}, "task_intent"), "legacy")
        self.assertEqual(common.get_route_primary(None), "")


if __name__ == "__main__":
    unittest.main()
