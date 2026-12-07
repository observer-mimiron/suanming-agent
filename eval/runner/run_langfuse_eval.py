# 本文件属于 eval runner 层，负责执行真实 /api/chat 回放并核验 SSE、trace 和回答合同。
# 它只生成可追溯的机器报告，不负责生成命理结论或替代人工/模型质量判断。
from __future__ import annotations

import argparse
import datetime
import hashlib
import json
import pathlib
import re
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from typing import Any

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
from langfuse_eval_common import (  # noqa: E402
    backend_request,
    get_trace_detail,
    get_observation_names,
    get_route_primary,
    get_trace_field,
    langfuse_headers,
    load_env_map,
    poll_trace_detail,
    require_score_config_ids,
    write_score,
)

EVAL_SCORE_CONFIG_TYPES = {
    "eval_contract_pass": "BOOLEAN",
    "eval_failure_class": "CATEGORICAL",
}


class SmokeCaseFailure(RuntimeError):
    """Carry trace context for a failed case so reports and scores remain diagnosable."""

    def __init__(
        self,
        message: str,
        session_id: str = "",
        trace_id: str = "",
        response_text: str = "",
        quality_violations: list[str] | None = None,
        setup_response_text: str = "",
        visible_answer: str = "",
        setup_evidence: dict[str, Any] | None = None,
    ):
        super().__init__(message)
        self.session_id = session_id
        self.trace_id = trace_id
        self.response_text = response_text
        self.quality_violations = quality_violations or []
        self.setup_response_text = setup_response_text
        self.visible_answer = visible_answer
        self.setup_evidence = setup_evidence


class ResponseQualityFailure(RuntimeError):
    """Report deterministic answer-quality violations as eval failures."""

    def __init__(self, violations: list[str]):
        super().__init__("response quality check failed: " + "; ".join(violations))
        self.violations = violations


def parse_csv_list(values: list[str]) -> list[str]:
    items: list[str] = []
    for value in values:
        for part in str(value).split(","):
            part = part.strip()
            if part:
                items.append(part)
    return items


def parse_expected_any_values(value: Any) -> list[str]:
    """Normalize one trace-attribute allowed-value declaration."""
    if isinstance(value, list):
        return [str(item).strip() for item in value if str(item).strip()]
    if value is None:
        return []
    return parse_csv_list([str(value)])


def reject_duplicate_json_keys(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    """Reject duplicate object keys so an assertion cannot be silently replaced."""
    payload: dict[str, Any] = {}
    for key, value in pairs:
        if key in payload:
            raise ValueError(f"duplicate JSON key: {key}")
        payload[key] = value
    return payload


def load_dataset(dataset_path: str) -> dict[str, Any]:
    path = pathlib.Path(dataset_path)
    if not path.exists():
        raise FileNotFoundError(f"dataset not found: {dataset_path}")
    payload = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=reject_duplicate_json_keys)
    cases = list(payload.get("cases") or [])
    if not cases:
        raise RuntimeError(f"dataset has no cases: {dataset_path}")
    ids = set()
    for case in cases:
        ident = case.get("id")
        if not isinstance(ident, str) or not ident.strip() or ident in ids:
            raise ValueError(f"missing or duplicate case id: {ident!r}")
        ids.add(ident)
    return payload


TIERS = ("P0", "P1", "P2")


def select_cases(payload: dict[str, Any], tier: str | None) -> list[dict[str, Any]]:
    if not tier:
        return payload["cases"]
    selected = [case for case in payload["cases"] if case.get("tier") == tier]
    if not selected:
        raise ValueError(f"题集没有 {tier} 用例")
    return selected


def dataset_digest(payload: dict[str, Any]) -> str:
    serialized = json.dumps(payload, sort_keys=True, ensure_ascii=False, separators=(",", ":"))
    return hashlib.sha256(serialized.encode("utf-8")).hexdigest()


def repository_revision() -> str:
    """Return the tested Git revision and mark uncommitted source as dirty."""
    try:
        revision = subprocess.run(
            ["git", "rev-parse", "--short", "HEAD"],
            check=True,
            capture_output=True,
            text=True,
        )
        status = subprocess.run(
            ["git", "status", "--porcelain"],
            check=True,
            capture_output=True,
            text=True,
        )
    except (OSError, subprocess.CalledProcessError):
        return "unknown"
    value = revision.stdout.strip() or "unknown"
    return value + ("-dirty" if status.stdout.strip() else "")


def invoke_chat(server_url: str, session_id: str, message: str, timeout_seconds: int) -> str:
    status, body = backend_request(server_url, {"session_id": session_id, "message": message}, timeout=timeout_seconds)
    if status != 200:
        raise RuntimeError(f"chat status = {status}")
    return body


def decode_sse_text_data(raw: str) -> str:
    """Decode one text SSE data payload while accepting plain text chunks."""
    raw = raw.strip()
    if not raw:
        return ""
    try:
        payload = json.loads(raw)
    except json.JSONDecodeError:
        return raw
    if isinstance(payload, str):
        return payload
    if isinstance(payload, dict):
        for key in ("text", "content", "delta", "message"):
            value = payload.get(key)
            if isinstance(value, str):
                return value
        nested = payload.get("payload")
        if isinstance(nested, dict):
            for key in ("text", "content", "delta", "message"):
                value = nested.get(key)
                if isinstance(value, str):
                    return value
    return ""


def extract_response_text(chat_content: str) -> str:
    """Extract user-visible text from an SSE response, falling back to raw body."""
    event_name = ""
    data_lines: list[str] = []
    chunks: list[str] = []
    saw_sse = False

    def flush_event() -> None:
        nonlocal event_name, data_lines
        if event_name == "text" and data_lines:
            chunks.append(decode_sse_text_data("\n".join(data_lines)))
        event_name = ""
        data_lines = []

    for line in chat_content.splitlines():
        stripped = line.strip()
        if stripped == "":
            flush_event()
            continue
        if stripped.startswith("event:"):
            saw_sse = True
            flush_event()
            event_name = stripped.split(":", 1)[1].strip()
            continue
        if stripped.startswith("data:"):
            saw_sse = True
            data_lines.append(stripped.split(":", 1)[1].lstrip())
    flush_event()

    text = "".join(chunks).strip()
    if text:
        return text
    if saw_sse:
        fallback_lines = [
            line
            for line in chat_content.splitlines()
            if line.strip() and not line.strip().startswith(("event:", "data:"))
        ]
        return "\n".join(fallback_lines).strip()
    return chat_content.strip()


def extract_visible_answer(chat_content: str) -> str:
    """按页面顺序汇总八字/紫微卡片的核心显示字段及正文，不传入隐藏追踪。"""
    cards = []
    for block in re.split(r"\r?\n\r?\n", chat_content):
        if not has_sse_event(block, "component"):
            continue
        raw = "\n".join(line[5:].lstrip() for line in block.splitlines() if line.startswith("data:"))
        try:
            component = json.loads(raw)
        except json.JSONDecodeError:
            continue
        data = component.get("payload")
        if not isinstance(data, dict):
            continue
        lines = []
        if component.get("type") == "bazi-chart":
            lines.append("【八字命盘卡片】")
            for label, key in (("日主", "dayGan"), ("日主五行", "dayGanWuxing"), ("农历", "lunarDate"),
                               ("命宫", "mingGong"), ("身宫", "shenGong"), ("胎元", "taiYuan")):
                if data.get(key):
                    lines.append(f"{label}={data[key]}")
            for pillar in data.get("pillars") or []:
                fields = [f"{pillar.get('name', '')}={pillar.get('stem', '')}{pillar.get('branch', '')}"]
                for label, key in (("天干十神", "shiShen"), ("藏干", "hideGan"), ("纳音", "naYin")):
                    value = pillar.get(key)
                    if value:
                        fields.append(label + "=" + ("、".join(value) if isinstance(value, list) else str(value)))
                lines.append("；".join(fields))
        elif component.get("type") == "ziwei-chart":
            lines.append("【紫微命盘卡片】")
            for label, key in (("命宫", "soul_palace_branch"), ("身宫", "body_palace_branch"),
                               ("命主", "soul_master"), ("身主", "body_master"),
                               ("五行局", "five_elements_class"), ("农历", "lunar_date")):
                if data.get(key):
                    lines.append(f"{label}={data[key]}")
            for palace in data.get("palaces") or []:
                stars = "、".join(star["name"] for star in palace.get("major_stars") or [])
                lines.append(f"{palace.get('name', '')}={palace.get('earthly_branch', '')}宫，主星={stars or '无主星'}")
        if lines:
            cards.append("\n".join(lines))
    text = extract_response_text(chat_content)
    if not cards:
        return text
    return "\n\n".join(cards + (["【回答正文】\n" + text] if text else []))


def has_sse_event(chat_content: str, event_name: str) -> bool:
    """Report whether an SSE body emitted one named event."""
    expected = str(event_name).strip()
    if not expected:
        return False
    for line in chat_content.splitlines():
        stripped = line.strip()
        if stripped.startswith("event:") and stripped.split(":", 1)[1].strip() == expected:
            return True
    return False


def valid_setup_chart(chart_type: str, payload: Any) -> bool:
    """只确认卡片结构可供首轮核验，不推断盘面正确或资产归属。"""
    if not isinstance(payload, dict):
        return False
    branches = "子丑寅卯辰巳午未申酉戌亥"
    if chart_type == "bazi-chart":
        pillars = payload.get("pillars")
        if not isinstance(pillars, list):
            return False
        valid = {p.get("name") for p in pillars if isinstance(p, dict)
                 and isinstance(p.get("stem"), str) and p["stem"] in list("甲乙丙丁戊己庚辛壬癸")
                 and isinstance(p.get("branch"), str) and p["branch"] in list(branches)}
        return {"年柱", "月柱", "日柱", "时柱"} <= valid
    if chart_type == "ziwei-chart":
        palaces = payload.get("palaces")
        return isinstance(palaces, list) and any(
            isinstance(p, dict) and p.get("name") == "命宫" and isinstance(p.get("earthly_branch"), str)
            and p["earthly_branch"] in list(branches) for p in palaces)
    return False


def setup_turn_evidence(chat_content: str, required_chart: str, session_id: str) -> dict[str, Any]:
    """记录首轮组件和追踪；卡片缺失不等于持久命盘不存在。"""
    evidence = {"required_chart": required_chart, "chart_status": "unknown", "turn_status": "incomplete"}
    complete = has_sse_event(chat_content, "done") and not has_sse_event(chat_content, "error")
    if complete:
        evidence.update(chart_status="not_observed", turn_status="complete")
    elif has_sse_event(chat_content, "error"):
        evidence["turn_status"] = "error"
    malformed_component = False
    for block in re.split(r"\r?\n\r?\n", chat_content):
        if not has_sse_event(block, "component"):
            continue
        raw = "\n".join(line[5:].lstrip() for line in block.splitlines() if line.startswith("data:"))
        try:
            component = json.loads(raw)
        except (json.JSONDecodeError, TypeError):
            malformed_component = True
            continue
        if not isinstance(component, dict):
            malformed_component = True
            continue
        payload = component.get("payload")
        if component.get("type") == required_chart:
            if valid_setup_chart(required_chart, payload):
                evidence["chart_status"] = "observed"
            else:
                malformed_component = True
        if component.get("type") == "run-inspection" and isinstance(payload, dict):
            evidence["trace_id"] = payload.get("trace_id", "")
            evidence["trace_status"] = payload.get("status", "")
            evidence["trace_session_matches"] = payload.get("session_id") == session_id
    if malformed_component and evidence["chart_status"] == "not_observed":
        evidence["chart_status"] = "unknown"
    return evidence


def local_trace_detail(server_url: str, chat_content: str, session_id: str, timeout: int) -> tuple[str, dict]:
    """从本次 SSE 定位本机会话追踪，映射为同一组用例断言需要的字段。"""
    for block in re.split(r"\r?\n\r?\n", chat_content):
        if not has_sse_event(block, "component"):
            continue
        data = "\n".join(line[5:].lstrip() for line in block.splitlines() if line.startswith("data:"))
        component = json.loads(data)
        if component.get("type") != "run-inspection":
            continue
        trace_id = component["payload"]["trace_id"]
        path = "/api/debug/traces/" + urllib.parse.quote(trace_id, safe="")
        deadline = time.monotonic() + min(timeout, 3)
        while True:
            try:
                with urllib.request.urlopen(server_url.rstrip("/") + path, timeout=timeout) as response:
                    detail = json.load(response)
                break
            except (urllib.error.HTTPError, json.JSONDecodeError) as err:
                if isinstance(err, urllib.error.HTTPError) and err.code != 404:
                    raise
                if time.monotonic() >= deadline:
                    raise RuntimeError("请在本地验证后端启用 DEBUG_HTTP=1 和 DEBUG_TRACE=1 以读取本轮完整追踪") from err
                time.sleep(0.1)
        if detail.get("session_id") != session_id or detail.get("trace_id") != trace_id:
            raise RuntimeError("local trace does not match the evaluated response")
        if detail.get("status") != "ok":
            raise SmokeCaseFailure(f"local trace status: {detail.get('status')}", session_id, trace_id, extract_response_text(chat_content))
        return trace_id, {
            "turn_type": detail.get("turn_type"),
            "metadata": {"attributes": detail.get("attributes", {})},
            "observations": detail.get("spans", []),
        }
    raise RuntimeError("missing run-inspection component in SSE response")


def remaining_timeout_seconds(deadline: float) -> int:
    """Return a positive request timeout without exceeding one case deadline."""
    remaining = deadline - time.monotonic()
    if remaining <= 0:
        raise TimeoutError("evaluation case exceeded its total time budget")
    return max(1, int(remaining + 0.999))


def case_timeout_seconds(case: dict[str, Any], default_timeout_seconds: int) -> int:
    """Return a positive case-specific budget, falling back to the suite default."""
    value = case.get("timeout_seconds", default_timeout_seconds)
    try:
        timeout_seconds = int(value)
    except (TypeError, ValueError) as exc:
        raise ValueError(f"invalid timeout_seconds for case {case.get('id', '')}: {value!r}") from exc
    if timeout_seconds <= 0:
        raise ValueError(f"timeout_seconds for case {case.get('id', '')} must be positive")
    return timeout_seconds


def unique_case_session_id(session_base: str) -> str:
    """Build a storage-safe unique session id within the backend's 64-char contract."""
    suffix = uuid.uuid4().hex
    prefix = str(session_base).strip() or "eval"
    prefix = prefix[: 64 - len(suffix) - 1]
    return f"{prefix}-{suffix}"


def classify_failure(error: Exception) -> str:
    """Map a runner error to the stable categorical score used for aggregation."""
    message = str(error).lower()
    if "timeout" in message or "exceeded its total time budget" in message:
        return "timeout"
    if "sse done" in message or "sse error" in message:
        return "sse"
    if "response missing" in message or "forbidden content" in message:
        return "response_contract"
    if "response quality check failed" in message:
        return "response_quality"
    if "route_primary mismatch" in message:
        return "route"
    if "task_intent mismatch" in message:
        return "task_intent"
    if "turn_type mismatch" in message:
        return "turn_type"
    if "missing observation" in message:
        return "observation"
    if "trace attribute mismatch" in message or "local trace status:" in message:
        return "trace_attribute"
    if (
        "http" in message
        or "trace not found" in message
        or "service.name mismatch" in message
        or "connection refused" in message
        or "urlopen error" in message
    ):
        return "transport"
    return "unknown"


def count_occurrences(text: str, phrase: str) -> int:
    """Count non-overlapping occurrences of a configured phrase."""
    phrase = str(phrase).strip()
    if not phrase:
        return 0
    return text.count(phrase)


def first_conclusion_in_section(text: str, heading: str) -> str:
    """Return the first bold conclusion in one markdown section."""
    section = markdown_section(text, heading)
    # Renderer now uses a bare bold conclusion; keep compatibility with old traces.
    match = re.search(r"\*\*(?:结论：)?(.+?)\*\*", section, flags=re.S)
    if not match:
        return ""
    return re.sub(r"\s+", " ", match.group(1)).strip()


def markdown_section(text: str, heading: str) -> str:
    """Return one markdown section body by its level-two heading."""
    section_start = text.find(f"## {heading}")
    if section_start < 0:
        return text
    next_start = text.find("\n## ", section_start + len(heading) + 3)
    return text[section_start:] if next_start < 0 else text[section_start:next_start]


def count_section_line_prefix(text: str, section: str, prefix: str) -> int:
    """Count lines with a prefix inside one markdown section."""
    section_text = markdown_section(text, section)
    return sum(1 for line in section_text.splitlines() if line.startswith(prefix))


def validate_response_quality(case: dict[str, Any], response_text: str) -> list[str]:
    """Run deterministic answer-quality checks declared by one dataset case."""
    checks = case.get("response_quality_checks") or {}
    violations: list[str] = []

    forbidden_terms = list(case.get("response_must_not_contain_any") or [])
    forbidden_terms.extend(checks.get("must_not_contain_any") or [])
    for forbidden in forbidden_terms:
        forbidden = str(forbidden).strip()
        if forbidden and forbidden in response_text:
            violations.append(f"quality forbidden content: {forbidden}")

    for phrase, max_allowed_raw in (checks.get("max_phrase_occurrences") or {}).items():
        phrase = str(phrase)
        max_allowed = int(max_allowed_raw)
        actual = count_occurrences(response_text, phrase)
        if actual > max_allowed:
            violations.append(f"phrase {phrase!r} occurs {actual} times > {max_allowed}")

    grouped_checks = checks.get("max_total_phrase_occurrences") or []
    if isinstance(grouped_checks, dict):
        grouped_checks = [grouped_checks]
    for grouped in grouped_checks:
        phrases = [str(item) for item in grouped.get("phrases") or []]
        max_allowed = int(grouped.get("max", 0))
        label = str(grouped.get("label") or "grouped phrases")
        total = sum(count_occurrences(response_text, phrase) for phrase in phrases)
        if total > max_allowed:
            violations.append(f"{label} occurs {total} times > {max_allowed}")

    if "max_overview_conclusion_semicolons" in checks:
        max_allowed = int(checks["max_overview_conclusion_semicolons"])
        conclusion = first_conclusion_in_section(response_text, "总览结论")
        actual = conclusion.count("；") + conclusion.count(";")
        if actual > max_allowed:
            violations.append(f"overview conclusion has {actual} semicolons > {max_allowed}")

    if "max_overview_conclusion_chars" in checks:
        max_allowed = int(checks["max_overview_conclusion_chars"])
        conclusion = first_conclusion_in_section(response_text, "总览结论")
        actual = len(conclusion)
        if actual > max_allowed:
            violations.append(f"overview conclusion has {actual} chars > {max_allowed}")

    section_heading_checks = checks.get("max_heading_occurrences_in_section") or []
    if isinstance(section_heading_checks, dict):
        section_heading_checks = [section_heading_checks]
    for check in section_heading_checks:
        section = str(check.get("section") or "").strip()
        prefix = str(check.get("heading_prefix") or "").strip()
        max_allowed = int(check.get("max", 0))
        if not section or not prefix:
            continue
        actual = count_section_line_prefix(response_text, section, prefix)
        if actual > max_allowed:
            violations.append(f"{section} section has {actual} {prefix!r} headings > {max_allowed}")

    return violations


def observation_attribute_value(observation: dict[str, Any], key: str) -> Any:
    """Read an observation attribute across Langfuse response shapes."""
    mappings = [observation, observation.get("attributes") or {}]
    metadata = observation.get("metadata") or {}
    mappings.extend([metadata, metadata.get("attributes") or {}])
    for mapping in mappings:
        if isinstance(mapping, dict) and key in mapping and mapping[key] not in (None, ""):
            return mapping[key]
    raw_input = observation.get("input")
    if isinstance(raw_input, dict) and key in raw_input:
        return raw_input[key]
    if isinstance(raw_input, str):
        try:
            parsed = json.loads(raw_input)
        except json.JSONDecodeError:
            parsed = None
        if isinstance(parsed, dict) and key in parsed:
            return parsed[key]
    return ""


def validate_observation_attribute_checks(case: dict[str, Any], trace_detail: dict[str, Any]) -> None:
    """Check query/topic attributes on named observations without inspecting model text."""
    for check in case.get("observation_attribute_checks") or []:
        name = str(check.get("observation") or "").strip()
        attribute = str(check.get("attribute") or "").strip()
        if not name or not attribute:
            continue
        observations = [item for item in trace_detail.get("observations", []) if item.get("name") == name]
        values = [str(observation_attribute_value(item, attribute)) for item in observations]
        if not values:
            raise RuntimeError(f"missing observation attribute: {name}.{attribute}")
        expected = check.get("equals")
        if expected is not None and not any(value == str(expected) for value in values):
            raise RuntimeError(f"observation attribute mismatch for {name}.{attribute}: {values!r} != {expected!r}")
        contains_all = [str(item) for item in check.get("contains_all") or []]
        if contains_all and not any(all(term in value for term in contains_all) for value in values):
            raise RuntimeError(f"observation attribute missing terms for {name}.{attribute}: {contains_all!r}")
        contains_any = [str(item) for item in check.get("contains_any") or []]
        if contains_any and not any(any(term in value for term in contains_any) for value in values):
            raise RuntimeError(f"observation attribute missing any term for {name}.{attribute}: {contains_any!r}")
        forbidden = [str(item) for item in check.get("must_not_contain") or []]
        if any(term in value for value in values for term in forbidden):
            raise RuntimeError(f"observation attribute contains forbidden term for {name}.{attribute}")


def write_case_scores(langfuse_url, headers, trace_id, score_config_ids, passed, error=None):
    """Persist the complete eval verdict once a trace id exists for the evaluated turn."""
    comment = "" if passed else str(error)
    write_score(
        langfuse_url,
        headers,
        trace_id,
        "eval_contract_pass",
        1 if passed else 0,
        comment=comment,
        config_id=score_config_ids["eval_contract_pass"],
        data_type="BOOLEAN",
    )
    if not passed:
        write_score(
            langfuse_url,
            headers,
            trace_id,
            "eval_failure_class",
            classify_failure(error),
            comment=comment,
            config_id=score_config_ids["eval_failure_class"],
            data_type="CATEGORICAL",
        )


def write_failure_scores_if_trace_exists(
    langfuse_url,
    headers,
    session_id,
    excluded_trace_ids,
    max_polls,
    score_config_ids,
    error,
) -> str:
    """Best-effort score a failed case when the backend emitted a trace before timing out."""
    if not score_config_ids:
        return ""
    try:
        trace_id, _ = poll_trace_detail(
            langfuse_url,
            headers,
            session_id,
            timeout_seconds=10,
            poll_interval_seconds=1,
            max_limit=max_polls,
            excluded_trace_ids=excluded_trace_ids,
        )
    except Exception:  # noqa: BLE001
        return ""
    write_case_scores(langfuse_url, headers, trace_id, score_config_ids, passed=False, error=error)
    return trace_id


def smoke_case(
    case: dict[str, Any],
    server_url: str,
    langfuse_url: str,
    headers: dict[str, str],
    timeout_seconds: int,
    poll_interval_seconds: int,
    max_polls: int,
    write_scores: bool,
    score_config_ids: dict[str, str] | None = None,
    include_response: bool = False,
    local_trace: bool = False,
) -> dict[str, Any]:
    session_base = str(case.get("session_id") or f"eval-{case['id']}")
    session_id = unique_case_session_id(session_base)
    deadline = time.monotonic() + case_timeout_seconds(case, timeout_seconds)

    setup_message = str(case.get("setup_message") or "").strip()
    excluded_trace_ids: set[str] = set()
    setup_response_text = ""
    required_chart = case.get("setup_required_chart")
    setup_evidence = ({"required_chart": required_chart, "chart_status": "unknown", "turn_status": "incomplete"}
                      if required_chart else None)
    if setup_message:
        try:
            setup_content = invoke_chat(server_url, session_id, setup_message, remaining_timeout_seconds(deadline))
            if required_chart:
                setup_evidence = setup_turn_evidence(setup_content, required_chart, session_id)
            setup_response_text = (extract_visible_answer(setup_content) if case.get("review_setup_exchange") or required_chart
                                   else extract_response_text(setup_content))
            if has_sse_event(setup_content, "error"):
                raise RuntimeError("前置消息出现 SSE 错误")
            if not has_sse_event(setup_content, "done"):
                raise RuntimeError("前置消息缺少 SSE done")
            if (case.get("review_setup_exchange") or case.get("setup_response_must_contain_all")
                    or case.get("setup_response_must_not_contain")) and not setup_response_text.strip():
                raise RuntimeError("未取得需核对的前置正文")
            for expected in case.get("setup_response_must_contain_all") or []:
                if str(expected) not in setup_response_text:
                    raise RuntimeError("前置答复缺少要求的内容")
            for forbidden in case.get("setup_response_must_not_contain") or []:
                if str(forbidden) in setup_response_text:
                    raise RuntimeError("前置答复包含不允许的内容")
            if not local_trace:
                setup_trace_id, _ = poll_trace_detail(
                    langfuse_url, headers, session_id, timeout_seconds=remaining_timeout_seconds(deadline),
                    poll_interval_seconds=max(1, poll_interval_seconds), max_limit=max_polls,
                )
                excluded_trace_ids.add(setup_trace_id)
                if setup_evidence is not None:
                    setup_evidence["langfuse_trace_id"] = setup_trace_id
        except Exception as exc:
            raise SmokeCaseFailure(str(exc), session_id=session_id, setup_response_text=setup_response_text,
                                   setup_evidence=setup_evidence) from exc

    try:
        chat_content = invoke_chat(
            server_url,
            session_id,
            str(case.get("message") or ""),
            remaining_timeout_seconds(deadline),
        )
    except Exception as exc:
        trace_id = "" if local_trace else write_failure_scores_if_trace_exists(
            langfuse_url,
            headers,
            session_id,
            excluded_trace_ids,
            max_polls,
            score_config_ids if write_scores else None,
            exc,
        )
        raise SmokeCaseFailure(str(exc), session_id=session_id, trace_id=trace_id,
                               setup_response_text=setup_response_text, setup_evidence=setup_evidence) from exc
    expected_route_primary = str(case.get("expected_route_primary") or "").strip()
    expected_task_intents = parse_csv_list(list(case.get("expected_task_intent_any") or []))
    expected_turn_types = parse_csv_list(list(case.get("expected_turn_type_any") or []))
    required_observations = parse_csv_list(list(case.get("required_observations") or ["preflight", "sse_emit"]))
    trace_id = ""
    trace_detail: dict[str, Any] = {}
    response_text = extract_response_text(chat_content)
    quality_violations: list[str] = []
    route_primary = ""
    task_intent = ""
    turn_type = ""
    service_name = ""
    observation_names: list[str] = []
    try:
        if local_trace:
            trace_id, trace_detail = local_trace_detail(server_url, chat_content, session_id, remaining_timeout_seconds(deadline))
        else:
            trace_id, trace_detail = poll_trace_detail(
                langfuse_url, headers, session_id,
                timeout_seconds=remaining_timeout_seconds(deadline),
                poll_interval_seconds=max(1, poll_interval_seconds),
                max_limit=max_polls, excluded_trace_ids=excluded_trace_ids,
            )
    except Exception as exc:
        raise SmokeCaseFailure(str(exc), session_id=session_id,
                               trace_id=getattr(exc, "trace_id", trace_id), response_text=response_text,
                               setup_response_text=setup_response_text,
                               visible_answer=extract_visible_answer(chat_content), setup_evidence=setup_evidence) from exc

    try:
        if "event: done" not in chat_content:
            raise RuntimeError("missing SSE done event")
        if case.get("sse_must_not_emit_error") and has_sse_event(chat_content, "error"):
            raise RuntimeError("forbidden SSE error event")

        response_must_contain = str(case.get("response_must_contain") or "").strip()
        if response_must_contain and response_must_contain not in response_text:
            raise RuntimeError(f"response missing expected content: {response_must_contain}")
        for expected in case.get("response_must_contain_all") or []:
            expected = str(expected).strip()
            if expected and expected not in response_text:
                raise RuntimeError(f"response missing expected content: {expected}")
        for forbidden in case.get("response_must_not_contain") or []:
            forbidden = str(forbidden).strip()
            if forbidden and forbidden in response_text:
                raise RuntimeError(f"response contains forbidden content: {forbidden}")
        quality_violations = validate_response_quality(case, response_text)
        if quality_violations:
            raise ResponseQualityFailure(quality_violations)

        while time.monotonic() < deadline:
            if not local_trace:
                trace_detail = get_trace_detail(langfuse_url, headers, trace_id)
            route_primary = get_route_primary(trace_detail)
            task_intent = get_trace_field(trace_detail, "task_intent")
            turn_type = get_trace_field(trace_detail, "turn_type")
            service_name = get_trace_field(trace_detail, "service.name")
            observation_names = get_observation_names(trace_detail)

            if local_trace:
                break
            if service_name != "suanming-agent":
                raise RuntimeError(f"service.name mismatch: {service_name}")

            if expected_route_primary and route_primary != expected_route_primary:
                time.sleep(min(max(1, poll_interval_seconds), remaining_timeout_seconds(deadline)))
                continue
            if expected_task_intents and task_intent not in expected_task_intents:
                time.sleep(min(max(1, poll_interval_seconds), remaining_timeout_seconds(deadline)))
                continue
            if expected_turn_types and turn_type not in expected_turn_types:
                time.sleep(min(max(1, poll_interval_seconds), remaining_timeout_seconds(deadline)))
                continue
            if any(name not in observation_names for name in required_observations):
                time.sleep(min(max(1, poll_interval_seconds), remaining_timeout_seconds(deadline)))
                continue
            break

        if expected_route_primary and route_primary != expected_route_primary:
            raise RuntimeError(f"route_primary mismatch: {route_primary}")
        if expected_task_intents and task_intent not in expected_task_intents:
            raise RuntimeError(f"task_intent mismatch: {task_intent}")
        if expected_turn_types and turn_type not in expected_turn_types:
            raise RuntimeError(f"turn_type mismatch: {turn_type}")
        for name in required_observations:
            if name not in observation_names:
                raise RuntimeError(f"missing observation: {name}")
        for name in case.get("forbidden_observations") or []:
            if name in observation_names:
                raise RuntimeError(f"unexpected observation: {name}")

        expected_trace_attributes = case.get("expected_trace_attributes") or {}
        for key, expected in expected_trace_attributes.items():
            actual = get_trace_field(trace_detail, str(key))
            if str(actual) != str(expected):
                raise RuntimeError(f"trace attribute mismatch for {key}: {actual!r} != {expected!r}")

        expected_trace_attribute_any = case.get("expected_trace_attribute_any") or {}
        for key, allowed_raw in expected_trace_attribute_any.items():
            allowed = parse_expected_any_values(allowed_raw)
            actual = get_trace_field(trace_detail, str(key))
            if allowed and str(actual) not in allowed:
                raise RuntimeError(f"trace attribute mismatch for {key}: {actual!r} not in {allowed!r}")

        for key in case.get("trace_attributes_must_be_absent") or []:
            actual = get_trace_field(trace_detail, str(key))
            if actual not in (None, ""):
                raise RuntimeError(f"forbidden trace attribute {key}: {actual!r}")

        optional_trace_attribute_any = case.get("optional_trace_attribute_any") or {}
        for key, allowed_raw in optional_trace_attribute_any.items():
            allowed = parse_expected_any_values(allowed_raw)
            actual = get_trace_field(trace_detail, str(key))
            if actual not in (None, "") and allowed and str(actual) not in allowed:
                raise RuntimeError(f"trace attribute mismatch for {key}: {actual!r} not in {allowed!r}")

        validate_observation_attribute_checks(case, trace_detail)

        if write_scores:
            if not score_config_ids:
                raise RuntimeError("missing resolved Langfuse ScoreConfig ids")
            write_case_scores(langfuse_url, headers, trace_id, score_config_ids, passed=True)

        result = {
            "id": str(case["id"]),
            "passed": True,
            "session_id": session_id,
            "trace_id": trace_id,
            "route_primary": route_primary,
            "task_intent": task_intent,
            "turn_type": turn_type,
            "observations": observation_names,
            "trace_attributes": {
                str(key): get_trace_field(trace_detail, str(key))
                for key in expected_trace_attributes
            }
            | {
                str(key): get_trace_field(trace_detail, str(key))
                for key in expected_trace_attribute_any
            }
            | {
                str(key): get_trace_field(trace_detail, str(key))
                for key in optional_trace_attribute_any
            },
            "quality_violations": [],
        }
        if include_response or case.get("include_response") or case.get("store_response"):
            result["response_text"] = response_text
            result["visible_answer"] = extract_visible_answer(chat_content)
            if setup_message:
                result["setup_response_text"] = setup_response_text
        if setup_evidence is not None:
            result["setup_evidence"] = setup_evidence
        return result
    except Exception as exc:
        if write_scores and score_config_ids:
            write_case_scores(langfuse_url, headers, trace_id, score_config_ids, passed=False, error=exc)
        if isinstance(exc, ResponseQualityFailure):
            quality_violations = exc.violations
        raise SmokeCaseFailure(
            str(exc),
            session_id=session_id,
            trace_id=trace_id,
            response_text=response_text,
            quality_violations=quality_violations,
            setup_response_text=setup_response_text,
            visible_answer=extract_visible_answer(chat_content),
            setup_evidence=setup_evidence,
        ) from exc


def failed_case_result(case_id: str, error: Exception, include_response: bool = False) -> dict[str, Any]:
    """Build a report row for failures, preserving trace context when available."""
    result = {"id": case_id, "passed": False, "error": str(error)}
    if isinstance(error, SmokeCaseFailure):
        if error.setup_evidence is not None:
            result["setup_evidence"] = error.setup_evidence
        if error.session_id:
            result["session_id"] = error.session_id
        if error.trace_id:
            result["trace_id"] = error.trace_id
            result["failure_class"] = classify_failure(error)
        if error.quality_violations:
            result["quality_violations"] = error.quality_violations
        if include_response and error.response_text:
            result["response_text"] = error.response_text
        if include_response and error.visible_answer:
            result["visible_answer"] = error.visible_answer
        if include_response and error.setup_response_text:
            result["setup_response_text"] = error.setup_response_text
    return result


def failure_class_counts(results: list[dict[str, Any]]) -> dict[str, int]:
    """Aggregate stable failure classes for repeated-case reports."""
    counts: dict[str, int] = {}
    for result in results:
        if result.get("passed"):
            continue
        failure_class = str(result.get("failure_class") or classify_failure(RuntimeError(str(result.get("error") or ""))))
        counts[failure_class] = counts.get(failure_class, 0) + 1
    return counts


def build_report(payload: dict[str, Any], args: argparse.Namespace, results: list[dict[str, Any]]) -> dict[str, Any]:
    """Build a report with revision, dataset and endpoint metadata for auditability."""
    passed = sum(1 for item in results if item["passed"])
    failed = len(results) - passed
    return {
        "dataset": str(payload["name"]),
        "dataset_version": str(payload.get("version") or "unknown"),
        "tier": getattr(args, "tier", None),
        "dataset_sha256": dataset_digest(payload),
        "generated_at": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        "git_revision": repository_revision(),
        "server_url": args.server_url,
        "trace_source": "local" if getattr(args, "local_trace", False) else "langfuse",
        "langfuse_url": None if getattr(args, "local_trace", False) else args.langfuse_url,
        "repeats": args.repeats,
        "passed": passed,
        "failed": failed,
        "pass_rate": 0 if not results else passed / len(results),
        "failure_classes": failure_class_counts(results),
        "results": results,
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="Run a local eval dataset against /api/chat and Langfuse")
    parser.add_argument("--dataset-path", required=True)
    parser.add_argument("--server-url", default="http://localhost:8080")
    parser.add_argument("--langfuse-url", default="http://localhost:3001")
    parser.add_argument("--report-path", default="")
    parser.add_argument("--timeout-seconds", type=int, default=120)
    parser.add_argument("--poll-interval-seconds", type=int, default=3)
    parser.add_argument("--max-polls", type=int, default=20)
    parser.add_argument("--write-scores", action="store_true")
    parser.add_argument("--local-trace", action="store_true", help="使用本地 DEBUG_HTTP/DEBUG_TRACE 的真实追踪核对用例")
    parser.add_argument("--tier", choices=TIERS, help="只执行指定验收级别，默认运行全部")
    parser.add_argument("--repeats", type=int, default=1)
    parser.add_argument("--include-response", action="store_true", help="Store extracted assistant text in the JSON report")
    args = parser.parse_args()
    if args.repeats <= 0:
        raise SystemExit("--repeats must be positive")

    if args.local_trace and args.write_scores:
        parser.error("--write-scores requires Langfuse")
    payload = load_dataset(args.dataset_path)
    headers = {} if args.local_trace else langfuse_headers(load_env_map())
    score_config_ids = require_score_config_ids(args.langfuse_url, headers, EVAL_SCORE_CONFIG_TYPES) if args.write_scores else None

    results: list[dict[str, Any]] = []
    for case in select_cases(payload, args.tier):
        for repeat in range(1, args.repeats + 1):
            try:
                result = smoke_case(
                    case=case,
                    server_url=args.server_url,
                    langfuse_url=args.langfuse_url,
                    headers=headers,
                    timeout_seconds=args.timeout_seconds,
                    poll_interval_seconds=args.poll_interval_seconds,
                    max_polls=args.max_polls,
                    write_scores=args.write_scores,
                    score_config_ids=score_config_ids,
                    include_response=args.include_response,
                    local_trace=args.local_trace,
                )
                result["repeat"] = repeat
                results.append(result)
            except Exception as exc:  # noqa: BLE001
                save_answer = args.include_response or case.get("include_response") or case.get("store_response")
                result = failed_case_result(str(case["id"]), exc, include_response=bool(save_answer))
                result["repeat"] = repeat
                results.append(result)

    levels = {case["id"]: case.get("tier") for case in payload["cases"]}
    for result in results:
        if levels[result["id"]]:
            result["tier"] = levels[result["id"]]
    summary = build_report(payload, args, results)

    if args.report_path:
        report_path = pathlib.Path(args.report_path)
        report_path.parent.mkdir(parents=True, exist_ok=True)
        report_path.write_text(json.dumps(summary, ensure_ascii=False, indent=2), encoding="utf-8")

    print(json.dumps(summary, ensure_ascii=False, indent=2))
    return 0 if summary["failed"] == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
