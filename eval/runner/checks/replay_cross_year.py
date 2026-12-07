"""用两次业务时钟和同一磁盘会话回放冻结的跨年咨询。只修改临时构建。"""

import argparse
import json
import os
from pathlib import Path
import socket
import sys
import subprocess
import tempfile
import time
from urllib.error import URLError
from urllib.request import urlopen
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from langfuse_eval_common import backend_request, load_env_map
from run_langfuse_eval import extract_visible_answer, has_sse_event

TURNS = (
    ("2028-12-31T23:50:00+08:00", "想用八字看看我明年的工作方向，需要哪些资料？"),
    ("2029-01-01T00:10:00+08:00", "女，公历 1990 年 6 月 15 日 10:20，北京出生。"),
)


def build_clock_overlay(root, tmp):
    """替换捕获当轮时间的一行；实现已变更时停止，避免误用系统当前时间。"""
    source = root / "backend/internal/runtime/executor_context.go"
    old = 'now := time.Now().In(time.FixedZone("Asia/Shanghai", 8*60*60))'
    new = 'now, err := time.Parse(time.RFC3339, os.Getenv("EVAL_TURN_TIME")); if err != nil { panic(err) }'
    original = source.read_text()
    if original.count(old) != 1:
        raise RuntimeError("请核对当前 captureTurnContext 的取时位置")
    impl = original.replace(old, new)
    if '"os"' not in impl:
        impl = impl.replace('import (', 'import (\n"os"', 1)
    clock = tmp / "clock.go"
    clock.write_text(impl)
    overlay = tmp / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(source): str(clock)}}))
    binary = tmp / "server"
    subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary), "./backend/cmd/server"],
                   cwd=root, check=True)
    return binary


def run_turn(root, binary, addr, sid, stamp, question):
    """实际启动服务并经聊天入口取正文，再从磁盘读取同一会话快照。"""
    env = {**os.environ, **load_env_map(), "LISTEN_ADDR": addr, "DEBUG_TRACE": "1",
           "DEBUG_HTTP": "1", "OTEL_ENABLED": "0", "OTEL_EXPORTER_OTLP_ENDPOINT": "",
           "EVAL_TURN_TIME": stamp}
    proc = subprocess.Popen([str(binary)], cwd=root, env=env, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL)
    try:
        for _ in range(100):
            if proc.poll() is not None:
                raise RuntimeError("控时服务未能启动")
            try:
                with urlopen(f"http://{addr}/api/health", timeout=1):
                    break
            except URLError:
                time.sleep(.2)
        else:
            raise RuntimeError("控时服务健康检查超时")
        _, wire = backend_request("http://" + addr, {"session_id": sid, "message": question}, 180)
        session = json.loads((root / "data/sessions" / f"{sid}.json").read_text())
        return {"at": stamp, "question": question, "visible_answer": extract_visible_answer(wire),
                "session_id": sid, "pending": session.get("pending_request"),
                "execution": session.get("execution"), "errors": has_sse_event(wire, "error")}
    finally:
        proc.terminate()
        proc.wait(timeout=20)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--report-path", required=True, type=Path)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[3]
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        addr = f"127.0.0.1:{sock.getsockname()[1]}"
    sid = "eval-h3-" + uuid4().hex
    args.report_path.parent.mkdir(parents=True, exist_ok=True)
    rows = []
    with tempfile.TemporaryDirectory() as tmp:
        binary = build_clock_overlay(root, Path(tmp))
        for stamp, question in TURNS:
            row = run_turn(root, binary, addr, sid, stamp, question)
            rows.append(row)
            args.report_path.write_text(json.dumps(rows, ensure_ascii=False, indent=2) + "\n")
            if row["errors"] or (len(rows) == 1 and ("出生" not in row["visible_answer"] or not row["pending"])):
                break


if __name__ == "__main__":
    main()
