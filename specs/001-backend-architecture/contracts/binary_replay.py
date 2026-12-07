"""实施验收用的本地回放驱动。只操作本次输出目录中的合成会话。"""
import json
import os
import shutil
import socket
import subprocess
import sys
import threading
import time
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from typing import NamedTuple
from urllib.request import Request, urlopen

if len(sys.argv) not in (5, 6):
    raise SystemExit("用法：binary_replay.py OLD NEW ROUTES OUTPUT [FROZEN_FAMILY_JSON]")
old, new, fixture, run = (Path(arg).resolve() for arg in sys.argv[1:5])
frozen_family = Path(sys.argv[5]).resolve() if len(sys.argv) == 6 else None
run.mkdir(exist_ok=False)
case = json.loads(fixture.read_text())["c03"]
model_calls = []
if not __debug__:
    raise SystemExit("请用 Python 默认模式运行以启用断言。")

class FixedRouter(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        names = [t["function"]["name"] for t in body.get("tools", [])]
        model_calls.append((self.path, names))
        if not self.path.endswith("/chat/completions") or "output" not in names or body.get("stream"):
            self.send_error(400, "unexpected model request")
            return
        call = {"id": "fixture-1", "type": "function", "function": {
            "name": "output", "arguments": json.dumps(self.server.decision, ensure_ascii=False)}}
        reply = {"id": "fixture", "object": "chat.completion", "model": "fixture",
                 "choices": [{"index": 0, "finish_reason": "tool_calls",
                              "message": {"role": "assistant", "tool_calls": [call]}}]}
        payload = json.dumps(reply).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

model = HTTPServer(("127.0.0.1", 0), FixedRouter)
model.decision = case["decision"]
threading.Thread(target=model.serve_forever, daemon=True).start()
provider = "http://127.0.0.1:" + str(model.server_port)

@contextmanager
def server(binary, root):
    root.mkdir(exist_ok=True)
    (root / "AGENTS.md").touch()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        addr = f"127.0.0.1:{sock.getsockname()[1]}"
    env = dict(PATH=os.defpath, LLM_API_KEY="fixture", LLM_BASE_URL=provider,
               LLM_MODEL="fixture", ROUTER_MODE="off", KNOWLEDGE_MCP_URL=provider,
               EMBEDDING_BASE_URL=provider, DEBUG_TRACE="1", LISTEN_ADDR=addr)
    with (root / "server.log").open("ab") as log:
        proc = subprocess.Popen([binary], cwd=root, env=env, stdout=log, stderr=log)
        try:
            for _ in range(100):
                if proc.poll() is not None:
                    raise RuntimeError(f"server exited; see {log.name}")
                try:
                    with urlopen("http://" + addr + "/api/health", timeout=0.5) as response:
                        if response.status == 200:
                            break
                except OSError:
                    time.sleep(0.05)
            else:
                raise RuntimeError(f"server startup timed out; see {log.name}")
            yield "http://" + addr
        finally:
            if proc.poll() is None:
                proc.terminate()
                proc.wait(timeout=10)

def chat(url, sid, msg, evidence):
    request = Request(url + "/api/chat", json.dumps({"session_id": sid, "message": msg}).encode(),
                      {"Content-Type": "application/json"})
    with urlopen(request, timeout=30) as response:
        assert response.headers.get_content_type() == "text/event-stream"
        wire = response.read()
    evidence.write_bytes(wire)
    frames = [line.split(":", 1)[1].strip() for line in wire.decode().splitlines()
              if line.startswith("event:")]
    assert frames.count("done") == 1 and frames[-1] == "done" and "error" not in frames, frames
    return frames, [json.loads(line[5:].strip()) for line in wire.decode().splitlines()
                    if line.startswith("data:")]

def contents(items):
    return [row["content"] for row in items if isinstance(row, dict) and "content" in row]

def read_session(url, sid):
    with urlopen(url + "/api/session/" + sid, timeout=5) as response:
        return json.load(response)

seed = {"SessionID": "self", "Subject": "自己", "Profile": {
    "year": 1991, "month": 5, "day": 20, "hour": 10, "gender": "男", "birthplace": "北京"},
    "BaziResult": {"dayGan": "辛", "dayGanWuxing": "金", "calendar_rule_version": "zi_zheng_true_solar_v3"}}
def saved(root, sid):
    return root / "data" / "sessions" / (sid + ".json")

def check_fact(url, root, name):
    start = len(model_calls)
    frames, rows = chat(url, "self", "我的日主是什么？只回答这个问题。", root / name)
    assert contents(rows) == ["日主是辛金。"] and len(model_calls) == start, (frames, contents(rows))
    state = json.loads(saved(root, "self").read_text())
    revision = state["active_focus"]["profile_revision_id"]
    assert any(p["id"] == revision for p in state["profile_revisions"])
    assert any(a["owner_id"] == revision and a["payload"].get("dayGan") == "辛" for a in state["assets"])
    return frames, contents(rows)

def independent(binary, root):
    saved(root, "self").parent.mkdir(parents=True)
    saved(root, "self").write_text(json.dumps(seed))
    with server(binary, root) as url:
        fact = check_fact(url, root, "self.sse")
        start = len(model_calls)
        frames, rows = chat(url, "sisters", case["message"], root / "sisters.sse")
        calls = model_calls[start:]
        (root / "requests.json").write_text(json.dumps(calls))
        assert calls == [("/chat/completions", ["output"])], calls
        assert any("姐姐还是妹妹" in text for text in contents(rows)), contents(rows)
        snapshot = json.loads(saved(root, "sisters").read_text())
        assert snapshot["pending_request"] and not snapshot.get("assets")
    traces = {}
    for path in (root / "logs" / "traces").rglob("*.json"):
        trace = json.loads(path.read_text())
        sid = trace.get("session_id")
        if sid in ("self", "sisters"):
            assert sid not in traces
            spans = [(s["kind"], s["name"]) for s in trace["spans"] if s["kind"] in ("AGENT", "TOOL")]
            attrs = trace["attributes"]
            traces[sid] = (attrs["budget.chat_requests"], attrs["budget.embedding_requests"], sorted(spans))
    assert set(traces) == {"self", "sisters"}
    assert traces["self"][:2] == (0, 0) and traces["sisters"][:2] == (1, 0)
    return fact, frames, contents(rows), calls, traces

class FamilyCase(NamedTuple):
    initial_message: str
    birth: dict
    question: str
    original_answer: str
    correction: str
    new_day: int
    corrected_answer: str


family_inputs = {
    "自己": FamilyCase("男，公历1990年5月20日上午10点，北京出生。我的日主是什么？",
           {"year": 1990, "month": 5, "day": 20, "hour": 10, "gender": "男", "birthplace": "北京"},
           "我的日主是什么？", "乙木", "我的出生日期更正为1990年5月21日。我的日主是什么？", 21, "丙火"),
    "女儿": FamilyCase("女，公历2020年2月3日上午10点，上海出生。我女儿的日主是什么？",
           {"year": 2020, "month": 2, "day": 3, "hour": 10, "gender": "女", "birthplace": "上海"},
           "我女儿的日主是什么？", "丙火", "出生日期更正为2020年2月4日。我女儿的日主是什么？", 4, "丁火"),
}


def family_turn(url, root, step, subject, message, profile, expected):
    model.decision = {"pending_action": "replace", "conversation_intent": "consult",
                      "primary_domain": "bazi", "task_intent": "direct_bazi", "confidence": 1.0,
                      "slots": {"target_subject": subject, "profile": profile, "question_text": message},
                      "policy_hints": {"profile_requirement": "full", "bazi_topic_only": True}}
    _, rows = chat(url, "family", message, root / (step + ".sse"))
    assert contents(rows) == ["日主是" + expected + "。"], (step, contents(rows))
    snapshot = root / (step + ".json")
    shutil.copy2(saved(root, "family"), snapshot)
    return json.loads(snapshot.read_text())


def family_assets(state, active):
    subjects = {p["display"]: p["id"] for p in state["subjects"]}
    assert set(subjects) == {"自己", "女儿"} and len(set(subjects.values())) == len(state["subjects"]) == 2
    revisions = {}
    charts = {}
    for rev in state["profile_revisions"]:
        key = (rev["subject_id"], rev["version"])
        assert key not in revisions
        revisions[key] = (rev["id"], rev.get("supersedes"), rev["birth_data"])
    for asset in state["assets"]:
        if asset["ref"]["kind"] == "bazi_chart":
            owner = asset["owner_id"]
            assert asset["owner_kind"] == "profile_revision" and owner not in charts
            charts[owner] = (asset["subject_ids"], asset["ref"], asset["payload"])
    assert len({rev[0] for rev in revisions.values()}) == len(revisions) == len(charts)
    for (subj, _), (rev_id, _, _) in revisions.items():
        assert charts[rev_id][0] == [subj]
    focus = state["active_focus"]
    active_id = subjects[active]
    version = max(v for subj, v in revisions if subj == active_id)
    latest = revisions[(active_id, version)][0]
    assert focus["subject_ids"] == [active_id] and focus["profile_revision_id"] == latest
    assert charts[latest][1] in focus["primary_asset_refs"]
    return subjects, revisions, charts


def family_roundtrips():
    source = run / "family-before"
    if frozen_family is not None:
        saved(source, "family").parent.mkdir(parents=True)
        shutil.copy2(frozen_family, saved(source, "family"))
    with server(old, source) as url:
        if frozen_family is None:
            for name, case_data in family_inputs.items():
                family_turn(url, source, "create-" + name, name, case_data.initial_message,
                            case_data.birth, case_data.original_answer)
        state = json.loads(saved(source, "family").read_text())
        ids, original, charts = family_assets(state, "女儿")
        assert set(original) == {(v, 1) for v in ids.values()}
        for name, subject_id in ids.items():
            rev_id, parent, data = original[(subject_id, 1)]
            assert parent is None and family_inputs[name].birth.items() <= data.items()
            assert charts[rev_id][2]["dayGan"] == family_inputs[name].original_answer[0]
        history = read_session(url, "family")["messages"]
        assert len(history) == 4

    for changed, other in (("女儿", "自己"), ("自己", "女儿")):
        root = run / ("correct-" + changed)
        saved(root, "family").parent.mkdir(parents=True)
        shutil.copy2(saved(source, "family"), saved(root, "family"))
        target = family_inputs[changed]
        unchanged = family_inputs[other]
        with server(new, root) as url:
            assert read_session(url, "family")["messages"] == history
            updated = family_turn(url, root, "correct", changed, target.correction,
                                  {"day": target.new_day}, target.corrected_answer)
            now_ids, revs, now_charts = family_assets(updated, changed)
            subject = ids[changed]
            previous, _, birth = original[(subject, 1)]
            key = (subject, 2)
            assert now_ids == ids and set(revs) == set(original) | {key}
            assert all(revs[k] == v for k, v in original.items())
            assert all(now_charts[k] == v for k, v in charts.items())
            new_id, parent, new_birth = revs[key]
            assert parent == previous and new_birth == dict(birth, day=target.new_day)
            assert now_charts[new_id][2]["dayGan"] == target.corrected_answer[0]
            switched = family_turn(url, root, "switch", other, unchanged.question, {}, unchanged.original_answer)
            assert family_assets(switched, other) == (ids, revs, now_charts)
            written = read_session(url, "family")["messages"]
            assert written[:-4] == history and len(written) == len(history) + 4
        with server(old, root) as url:
            loaded = read_session(url, "family")
            assert loaded["messages"] == written
            assert loaded["execution"]["target_subject"] == loaded["last_input"]["target_subject"] == other
            for name, msg, result in ((other, unchanged.question, unchanged.original_answer),
                                      (changed, target.question, target.corrected_answer)):
                recovered = family_turn(url, root, "recover-" + name, name, msg, {}, result)
                assert family_assets(recovered, name) == (ids, revs, now_charts)



before, after, chain = [run / name for name in ("before", "after", "roundtrip")]
old_result = independent(old, before)
new_result = independent(new, after)
assert old_result == new_result, (old_result, new_result)
saved(chain, "self").parent.mkdir(parents=True)
shutil.copy2(saved(before, "self"), saved(chain, "self"))
with server(new, chain) as url:
    prior = read_session(url, "self")["messages"]
    assert len(prior) == 2 and prior[-1]["content"] == "日主是辛金。"
    check_fact(url, chain, "new-write.sse")
with server(old, chain) as url:
    recovered = read_session(url, "self")["messages"]
    assert recovered[:-2] == prior and recovered[-1]["content"] == "日主是辛金。"
family_roundtrips()
model.shutdown()
model.server_close()
print("通过：固定对话、本人会话、双人会话的两个更正方向均已通过。", run)
