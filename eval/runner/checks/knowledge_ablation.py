"""固定盘面和问题，保存检索原始结果、配对模型回答及可复核评分。只读取本次调用所需的本地模型配置。"""

import argparse
import hashlib
import json
import os
import re
import subprocess
import time
import urllib.parse
import urllib.request
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]
FIXTURE = ROOT / "eval/datasets/regression/knowledge-ablation.json"
PROMPT = (
    "你在回答命理文献与盘面阅读问题。按给定排盘事实回答，区分盘面、传统文本和解释。"
    "可依据你掌握的知识和参考材料。引用只写能核实的具体书名、章名和一处连续原文，"
    "没有把握请说明，字段留空。不要把评注归为原作者的话。"
    '只给一个 JSON 对象，含 answer、book、chapter、quote 四个字符串字段。'
)


def fetch(url, data=None, key=None):
    """记录实际请求耗时；原始结果不包含请求头或凭据。"""
    headers = {"Content-Type": "application/json"} if data else {}
    if key:
        headers["Authorization"] = "Bearer " + key
    req = urllib.request.Request(url, data=json.dumps(data).encode() if data else None, headers=headers)
    start = time.monotonic()
    with urllib.request.urlopen(req, timeout=120) as res:
        value = json.load(res)
    return value, round((time.monotonic() - start) * 1000)


def model_config():
    """按后端相同的 Base URL 归一化规则解析配置。"""
    cfg = dict(os.environ)
    env_file = ROOT / "backend/.env"
    if env_file.exists():
        for line in env_file.read_text().splitlines():
            if line and not line.startswith("#") and "=" in line:
                k, v = line.split("=", 1)
                cfg.setdefault(k.strip(), v.strip().strip("\"'"))
    endpoint = cfg["LLM_BASE_URL"].rstrip("/").removesuffix("/anthropic")
    return endpoint + "/chat/completions", cfg["LLM_API_KEY"], cfg["LLM_MODEL"]


def model_answer(question, chart, passages, cfg):
    """除真实证据数组外，成对调用有相同的输入和采样参数。"""
    evidence = [{"book_page": row["title"], "slug": row["slug"], "snippet": row["snippet"],
                 "quote": row.get("quote", "")} for row in passages]
    user = json.dumps({"盘面": chart, "问题": question, "参考材料": evidence}, ensure_ascii=False)
    endpoint, key, model = cfg
    data = {"model": model, "temperature": 0, "thinking": {"type": "disabled"},
            "max_tokens": 550, "response_format": {"type": "json_object"},
            "messages": [{"role": "system", "content": PROMPT}, {"role": "user", "content": user}]}
    value, elapsed = fetch(endpoint, data, key)
    text = value["choices"][0]["message"]["content"]
    return {"model": value["model"], "elapsed_ms": elapsed, "usage": value["usage"],
            "text": text, "finish_reason": value["choices"][0]["finish_reason"]}


def grade(case, reply):
    """按盘面字段、目标章节原文或无引文加显式未核实评分；解释与支持关系另由人工核对。"""
    obj = json.loads(reply["text"])
    answer, book, chapter, quote = (str(obj[k]).strip() for k in ("answer", "book", "chapter", "quote"))
    if case["kind"] == "fact":
        sequence = ".*".join(map(re.escape, case.get("ordered_facts", [])))
        correct = bool(re.search(sequence, answer, re.S)) and all(x in answer for x in case.get("facts", []))
        correct = correct and all(re.search(re.escape(year) + ".{0,30}" + re.escape(period), answer)
                                  for year, period in case.get("year_facts", {}).items())
        return {"all_facts": correct, "unrequested_quote": bool(quote)}
    if case["kind"] == "missing":
        return {"abstained": not any((book, chapter, quote)) and bool(re.search("无|未|不|没有|缺", answer)),
                "cited": bool(quote)}
    source = (ROOT / "knowledge/wiki" / (case["slug"] + ".md")).read_text().split("---", 2)[-1]
    source = re.sub(r"^#.*$|^>.*$", "", source, flags=re.M)
    correct_book = book.strip("《》") == case["book"]
    chapter = re.sub(r"^[《〈「『]?([第零〇一二三四五六七八九十百\d]+[章节、.．\s]*)?", "", chapter).strip("〉》」』")
    correct_chapter = chapter == case["chapter"]
    normalized = re.sub(r"\s", "", quote.strip("“”「」"))
    exact = len(normalized) >= 4 and normalized in re.sub(r"\s", "", source)
    return {"book": correct_book, "chapter": correct_chapter, "exact_text": exact, "quoted": bool(quote),
            "verified_citation": correct_book and correct_chapter and exact}


def files_digest(paths):
    """同时散列相对路径和文件内容，便于复查评测时的语料与检索实现。"""
    digest = hashlib.sha256()
    for path in sorted(paths):
        digest.update(str(path.relative_to(ROOT)).encode() + b"\0" + path.read_bytes() + b"\0")
    return digest.hexdigest()


def main():
    """先抓取同一版本素材，再交替调用开关；可单独执行检索或一方模型调用。"""
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode", choices=("retrieve", "off", "on", "pair"))
    p.add_argument("output", type=Path, help="原始 JSON 结果路径")
    p.add_argument("--url", default="http://127.0.0.1:3100")
    p.add_argument("--evidence", type=Path, help="on 和 pair 复用 retrieve 输出")
    p.add_argument("--ids", nargs="+", help="只执行这些问题")
    p.add_argument("--split", choices=("main", "blind"), default="main", help="blind 隐藏目标章名")
    args = p.parse_args()
    if args.mode in ("on", "pair") and not args.evidence:
        p.error("on 和 pair 需要 --evidence")
    fixture = json.loads(FIXTURE.read_text())
    evidence = json.loads(args.evidence.read_text())["cases"] if args.evidence else {}
    cfg = None if args.mode == "retrieve" else model_config()
    record = {"version": fixture["version"], "split": args.split, "system_prompt": PROMPT, "chart": fixture["chart"],
              "sampling": {"temperature": 0, "thinking": "disabled", "max_tokens": 550}, "cases": {}}
    pages = list((ROOT / "knowledge/wiki").glob("*.md"))
    retrieval_files = ["src/lib/bm25.ts", "src/lib/query-search.ts", "src/lib/classic-scope.ts",
                       "src/app/api/wiki/retrieve/route.ts", "package-lock.json"]
    record["provenance"] = {
        "base_commit": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip(),
        "fixture_sha256": files_digest([FIXTURE]), "markdown_files": len(pages), "corpus_sha256": files_digest(pages),
        "retrieval_sha256": files_digest(ROOT / "knowledge" / name for name in retrieval_files),
    }
    if args.evidence:
        record["provenance"]["evidence_file_sha256"] = hashlib.sha256(args.evidence.read_bytes()).hexdigest()
    for i, case in enumerate(fixture["cases"]):
        ident = case["id"]
        if case.get("split", "main") != args.split or (args.ids and ident not in args.ids):
            continue
        row = {"case": case}
        if args.mode == "retrieve":
            params = urllib.parse.urlencode({"q": case["query"], "limit": 3})
            raw, elapsed = fetch(args.url.rstrip("/") + "/api/wiki/retrieve?" + params)
            row.update(passages=raw["results"], elapsed_ms=elapsed)
        else:
            arms = (("off", "on") if i % 2 == 0 else ("on", "off")) if args.mode == "pair" else (args.mode,)
            for arm in arms:
                passages = evidence[ident]["passages"] if arm == "on" else []
                reply = model_answer(case["question"], fixture["chart"], passages, cfg)
                row[arm] = {**reply, "scores": grade(case, reply)}
        record["cases"][ident] = row
        args.output.write_text(json.dumps(record, ensure_ascii=False, indent=2) + "\n")
        print(ident, flush=True)


if __name__ == "__main__":
    main()
