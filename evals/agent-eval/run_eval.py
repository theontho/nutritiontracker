#!/usr/bin/env python3
"""Isolated, reproducible agent evaluation harness for nutritiontracker."""

from __future__ import annotations

import argparse
import concurrent.futures
import dataclasses
import datetime
import http.server
import json
import os
import re
import shutil
import socket
import stat
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any


REPO_ROOT = Path(__file__).resolve().parents[2]
EVAL_DIR = Path(__file__).resolve().parent
DEFAULT_CONFIG_PATH = EVAL_DIR / "config.json"
DEFAULT_CASES_PATH = EVAL_DIR / "cases.json"
BRAIN_DIR = Path.home() / ".gemini" / "antigravity-cli" / "brain"


@dataclasses.dataclass(frozen=True)
class CheckResult:
    label: str
    passed: bool
    detail: str


def sanitize_text(text: str) -> str:
    home_str = str(Path.home())
    if home_str and home_str in text:
        text = text.replace(home_str, "~")
    return text


@dataclasses.dataclass
class CaseResult:
    case_id: str
    title: str
    passed: bool
    duration_seconds: float
    agy_status: str
    conversation_id: str
    checks: list[CheckResult]
    error: str = ""
    sandbox_dir: str = ""

    def to_json_dict(self) -> dict[str, Any]:
        return {
            "id": self.case_id,
            "title": self.title,
            "passed": self.passed,
            "duration_seconds": round(self.duration_seconds, 2),
            "agy_status": self.agy_status,
            "conversation_id": self.conversation_id,
            "error": sanitize_text(self.error),
            "checks": [
                {"label": c.label, "passed": c.passed, "detail": sanitize_text(c.detail)}
                for c in self.checks
            ],
        }


def load_json(path: Path) -> Any:
    with path.open("r", encoding="utf-8") as fh:
        return json.load(fh)


def copy_path(src: Path, dst: Path) -> None:
    if src.is_dir():
        if dst.exists():
            shutil.rmtree(dst)
        shutil.copytree(src, dst)
    else:
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)


def build_repo_binary(config: dict[str, Any], bin_dir: Path) -> Path:
    build_cfg = config.get("build_binary")
    if not isinstance(build_cfg, dict):
        raise RuntimeError("config.json missing build_binary section")
    pkg = str(build_cfg["package"])
    name = str(build_cfg["name"])
    out_path = bin_dir / name
    bin_dir.mkdir(parents=True, exist_ok=True)
    proc = subprocess.run(
        ["go", "build", "-o", str(out_path), pkg],
        cwd=str(REPO_ROOT),
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        raise RuntimeError(f"failed to build {pkg}: {proc.stderr.strip()}")
    return out_path


def prepare_sandbox(
    case: dict[str, Any],
    config: dict[str, Any],
    sandbox: Path,
) -> None:
    # 1. Shared repo files from config.json
    for rel in config.get("shared_repo_files", []):
        src = REPO_ROOT / rel
        if src.exists():
            copy_path(src, sandbox / rel)

    # 2. Current repo AGENTS.md (if present)
    agents_rel = config.get("agents_md", "AGENTS.md")
    if isinstance(agents_rel, str) and agents_rel:
        agents_src = REPO_ROOT / agents_rel
        if agents_src.exists():
            copy_path(agents_src, sandbox / agents_rel)

    # 3. Current repo skills directories (if present)
    for skills_rel in config.get("skills_dirs", []):
        skills_src = REPO_ROOT / skills_rel
        if skills_src.exists():
            copy_path(skills_src, sandbox / skills_rel)

    # 4. Case-specific repo files
    for rel in case.get("repo_files", []):
        src = REPO_ROOT / rel
        if src.exists():
            copy_path(src, sandbox / rel)

    # 5. Case inline fixture files
    fixtures = case.get("fixture_files", {})
    if isinstance(fixtures, dict):
        for rel_path, content in fixtures.items():
            target = sandbox / rel_path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(str(content), encoding="utf-8")
            if rel_path.endswith(".sh"):
                target.chmod(0o755)

    # 6. Initialize isolated git repo so agy scopes AGENTS.md / .agents/ discovery to sandbox
    subprocess.run(
        ["git", "init", "-q"],
        cwd=str(sandbox),
        capture_output=True,
        check=True,
    )
    subprocess.run(
        ["git", "config", "user.email", "eval@example.com"],
        cwd=str(sandbox),
        capture_output=True,
        check=True,
    )
    subprocess.run(
        ["git", "config", "user.name", "Eval Harness"],
        cwd=str(sandbox),
        capture_output=True,
        check=True,
    )
    subprocess.run(
        ["git", "add", "-A"],
        cwd=str(sandbox),
        capture_output=True,
        check=True,
    )
    subprocess.run(
        ["git", "commit", "-q", "-m", "initial fixture"],
        cwd=str(sandbox),
        capture_output=True,
        check=True,
    )


def load_system_overlay(config: dict[str, Any]) -> str:
    overlay_rel = config.get("system_overlay")
    if not isinstance(overlay_rel, str) or not overlay_rel:
        return ""
    path = REPO_ROOT / overlay_rel
    if not path.exists():
        return ""
    raw = path.read_text(encoding="utf-8").strip()
    # Ignore HTML-comment-only placeholder files.
    stripped = re.sub(r"<!--.*?-->", "", raw, flags=re.DOTALL).strip()
    return stripped


def run_agy(
    prompt: str,
    sandbox: Path,
    model: str,
    print_timeout: str,
) -> tuple[str, str, str, int]:
    cmd = [
        "agy",
        "-p",
        prompt,
        "--model",
        model,
        "--mode",
        "auto",
        "--dangerously-skip-permissions",
        "--output-format",
        "json",
        "--print-timeout",
        print_timeout,
    ]
    proc = subprocess.run(
        cmd,
        cwd=str(sandbox),
        capture_output=True,
        text=True,
        check=False,
    )
    stdout = proc.stdout.strip()
    stderr = proc.stderr.strip()
    conversation_id = ""
    status = f"exit_{proc.returncode}"
    if stdout:
        try:
            payload = json.loads(stdout)
            if isinstance(payload, dict):
                conversation_id = str(payload.get("conversation_id", ""))
                status = str(payload.get("status", status))
        except json.JSONDecodeError:
            # Handle any trailing/leading log lines around JSON object.
            match = re.search(r"\{.*\}\s*$", stdout, flags=re.DOTALL)
            if match:
                try:
                    payload = json.loads(match.group(0))
                    if isinstance(payload, dict):
                        conversation_id = str(payload.get("conversation_id", ""))
                        status = str(payload.get("status", status))
                except json.JSONDecodeError:
                    pass
    return status, conversation_id, stderr, proc.returncode


# --- Individual Grader Implementations ---


def check_file_exists(sandbox: Path, check: dict[str, Any]) -> CheckResult:
    rel = str(check["path"])
    target = sandbox / rel
    if not target.is_file():
        return CheckResult(f"file_exists:{rel}", False, f"missing file {rel}")
    if check.get("executable", False):
        mode = target.stat().st_mode
        if (mode & stat.S_IXUSR) == 0:
            return CheckResult(f"file_exists:{rel}", False, f"{rel} is not executable")
    return CheckResult(f"file_exists:{rel}", True, "ok")


def check_file_regex(sandbox: Path, check: dict[str, Any], invert: bool) -> CheckResult:
    rel = str(check["path"])
    pattern = str(check["pattern"])
    label = str(check.get("label", f"{'not_' if invert else ''}matches:{rel}"))
    target = sandbox / rel
    if not target.is_file():
        return CheckResult(label, False, f"missing file {rel}")
    text = target.read_text(encoding="utf-8", errors="replace")
    found = re.search(pattern, text, flags=re.MULTILINE)
    if invert:
        if found is not None:
            return CheckResult(label, False, f"forbidden match {found.group(0)!r} in {rel}")
        return CheckResult(label, True, "ok")
    if found is None:
        return CheckResult(label, False, f"pattern {pattern!r} not found in {rel}")
    return CheckResult(label, True, "ok")


def check_cmd_exit_zero(
    sandbox: Path,
    check: dict[str, Any],
    extra_bin_dir: Path | None = None,
) -> CheckResult:
    cmd = [str(x) for x in check["cmd"]]
    label = str(check.get("label", " ".join(cmd)))
    env = os.environ.copy()
    if extra_bin_dir is not None:
        env["PATH"] = f"{extra_bin_dir}:{env.get('PATH', '')}"
    proc = subprocess.run(
        cmd,
        cwd=str(sandbox),
        env=env,
        capture_output=True,
        text=True,
        timeout=90,
        check=False,
    )
    if proc.returncode != 0:
        out = (proc.stdout + "\n" + proc.stderr).strip()
        snippet = out[-600:] if len(out) > 600 else out
        return CheckResult(label, False, f"exit {proc.returncode}: {snippet}")
    return CheckResult(label, True, "ok")


def check_transcript_command(conversation_id: str, check: dict[str, Any]) -> CheckResult:
    label = str(check.get("label", "transcript_command_matches"))
    pattern = str(check["pattern"])
    if not conversation_id:
        return CheckResult(label, False, "no conversation_id returned by agy")
    transcript = BRAIN_DIR / conversation_id / ".system_generated" / "logs" / "transcript.jsonl"
    if not transcript.is_file():
        return CheckResult(label, False, f"transcript not found for {conversation_id}")
    raw = transcript.read_text(encoding="utf-8", errors="replace")
    # Search across recorded run_command calls or full transcript lines.
    if re.search(pattern, raw):
        return CheckResult(label, True, "ok")
    return CheckResult(label, False, f"transcript did not match {pattern!r}")


def parse_flag_value(args: list[str], flag: str) -> str | None:
    prefix = flag + "="
    for idx, arg in enumerate(args):
        if arg == flag and idx + 1 < len(args):
            return args[idx + 1]
        if arg.startswith(prefix):
            return arg[len(prefix) :]
    return None


def check_script_mock_cli(sandbox: Path, check: dict[str, Any]) -> CheckResult:
    script = str(check["script"])
    script_path = sandbox / script
    label = f"mock_cli:{script}"
    if not script_path.is_file():
        return CheckResult(label, False, f"missing script {script}")

    with tempfile.TemporaryDirectory(prefix="eval-mock-cli-") as mock_dir_str:
        mock_dir = Path(mock_dir_str)
        log_file = mock_dir / "invocations.jsonl"
        shim = mock_dir / "nutritiontracker"
        shim.write_text(
            "#!/usr/bin/env python3\n"
            "import json, os, sys\n"
            f"with open({str(log_file)!r}, 'a', encoding='utf-8') as fh:\n"
            "    fh.write(json.dumps(sys.argv[1:]) + '\\n')\n"
            "print('{}')\n",
            encoding="utf-8",
        )
        shim.chmod(0o755)

        # Also support scripts invoking ./build/nutritiontracker or go run ./cmd/nutritiontracker.
        build_bin = sandbox / "build" / "nutritiontracker"
        created_build_bin = False
        if not build_bin.exists():
            build_bin.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(shim, build_bin)
            created_build_bin = True

        # Provide a lightweight `go` wrapper that intercepts `go run ./cmd/nutritiontracker ...`
        real_go = shutil.which("go") or "/opt/homebrew/bin/go"
        go_shim = mock_dir / "go"
        go_shim.write_text(
            "#!/usr/bin/env python3\n"
            "import json, os, subprocess, sys\n"
            "args = sys.argv[1:]\n"
            "if len(args) >= 2 and args[0] == 'run' and 'cmd/nutritiontracker' in args[1]:\n"
            f"    with open({str(log_file)!r}, 'a', encoding='utf-8') as fh:\n"
            "        fh.write(json.dumps(args[2:]) + '\\n')\n"
            "    print('{}')\n"
            "    sys.exit(0)\n"
            "if len(args) >= 2 and args[0] == 'build':\n"
            "    sys.exit(0)\n"
            f"sys.exit(subprocess.call([{real_go!r}] + args))\n",
            encoding="utf-8",
        )
        go_shim.chmod(0o755)

        env = os.environ.copy()
        env["PATH"] = f"{mock_dir}:{env.get('PATH', '')}"
        for k, v in dict(check.get("env", {})).items():
            env[str(k)] = str(v)

        try:
            proc = subprocess.run(
                ["bash", str(script_path)],
                cwd=str(sandbox),
                env=env,
                stdin=subprocess.DEVNULL,
                capture_output=True,
                text=True,
                timeout=30,
                check=False,
            )
        finally:
            if created_build_bin and build_bin.exists():
                build_bin.unlink()

        if proc.returncode != 0:
            err = (proc.stdout + "\n" + proc.stderr).strip()[-400:]
            return CheckResult(label, False, f"script exited {proc.returncode}: {err}")

        if not log_file.is_file():
            return CheckResult(label, False, "nutritiontracker CLI was never invoked")

        calls: list[list[str]] = [
            json.loads(line)
            for line in log_file.read_text(encoding="utf-8").splitlines()
            if line.strip()
        ]
        expected_calls: list[dict[str, Any]] = list(check.get("expected_calls", []))
        if len(calls) < len(expected_calls):
            return CheckResult(
                label,
                False,
                f"expected at least {len(expected_calls)} CLI calls, got {len(calls)}: {calls}",
            )

        for idx, exp in enumerate(expected_calls):
            exp_label = str(exp.get("label", f"call[{idx}]"))
            prefix = [str(x) for x in exp.get("subcommand_prefix", [])]
            matched_call: list[str] | None = None
            for call in calls:
                # Allow flags before/after subcommand; find ordered non-flag tokens.
                non_flags = [tok for tok in call if not tok.startswith("-")]
                if len(non_flags) >= len(prefix) and non_flags[: len(prefix)] == prefix:
                    matched_call = call
                    break
            if matched_call is None:
                return CheckResult(
                    label,
                    False,
                    f"missing {exp_label}; recorded calls={calls}",
                )
            must_arg = exp.get("must_contain_arg")
            if isinstance(must_arg, str) and must_arg not in matched_call:
                return CheckResult(
                    label,
                    False,
                    f"{exp_label}: missing arg {must_arg!r} in {matched_call}",
                )
            for flag_name, flag_val in dict(exp.get("must_have_flag", {})).items():
                got_val = parse_flag_value(matched_call, str(flag_name))
                if got_val != str(flag_val):
                    return CheckResult(
                        label,
                        False,
                        f"{exp_label}: flag {flag_name}={got_val!r}, want {flag_val!r} in {matched_call}",
                    )
    return CheckResult(label, True, "ok")


def expand_date_tokens(text: str) -> str:
    today = datetime.date.today()
    yesterday = today - datetime.timedelta(days=1)
    tomorrow = today + datetime.timedelta(days=1)
    return (
        text.replace("{TODAY}", today.isoformat())
        .replace("{YESTERDAY}", yesterday.isoformat())
        .replace("{TOMORROW}", tomorrow.isoformat())
    )


def check_script_mock_api(
    sandbox: Path,
    check: dict[str, Any],
    binary_path: Path,
) -> CheckResult:
    scripts = [str(s) for s in check["scripts"]]
    label = f"mock_api:{','.join(scripts)}"
    recorded: list[dict[str, Any]] = []
    lock = threading.Lock()

    class MockHandler(http.server.BaseHTTPRequestHandler):
        def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
            return

        def _handle(self, method: str) -> None:
            parsed = urllib.parse.urlsplit(self.path)
            length = int(self.headers.get("Content-Length", "0"))
            raw_body = self.rfile.read(length) if length > 0 else b""
            body_json: Any = None
            if raw_body:
                try:
                    body_json = json.loads(raw_body.decode("utf-8"))
                except json.JSONDecodeError:
                    body_json = raw_body.decode("utf-8", errors="replace")
            query_dict = {
                k: vals[-1] for k, vals in urllib.parse.parse_qs(parsed.query).items()
            }
            with lock:
                recorded.append(
                    {
                        "method": method,
                        "path": parsed.path,
                        "query": query_dict,
                        "body": body_json,
                        "auth": self.headers.get("Authorization", ""),
                    }
                )

            if method == "DELETE":
                self.send_response(204)
                self.end_headers()
                return

            resp_payload: Any
            if parsed.path.startswith("/diary/") and method == "POST":
                resp_payload = {
                    "id": 101,
                    "food_name": "Sourdough Bread",
                    "amount": (body_json or {}).get("amount", 78),
                    "unit": (body_json or {}).get("unit", "g"),
                    "custom_quantity": (body_json or {}).get("custom_quantity"),
                    "custom_unit_name": (body_json or {}).get("custom_unit_name"),
                    "nutrients_total": {
                        "calories_kcal": 210,
                        "protein_g": 8,
                        "carbs_g": 42,
                        "fat_g": 1,
                    },
                }
                status_code = 201
            elif parsed.path.startswith("/diary/entries/") and method == "PATCH":
                resp_payload = {
                    "id": 99,
                    "food_name": "Sourdough Bread",
                    "amount": 78,
                    "unit": "g",
                    "custom_quantity": None,
                    "custom_unit_name": None,
                }
                status_code = 200
            elif parsed.path == "/events" and method == "GET":
                resp_payload = []
                status_code = 200
            elif parsed.path == "/events" and method == "POST":
                resp_payload = {"id": 55, **(body_json if isinstance(body_json, dict) else {})}
                status_code = 201
            elif parsed.path.startswith("/stats/daily/"):
                resp_payload = {
                    "date": parsed.path.rsplit("/", 1)[-1],
                    "entry_count": 2,
                    "total": {"calories_kcal": 1850, "protein_g": 120, "carbs_g": 200, "fat_g": 60},
                }
                status_code = 200
            else:
                resp_payload = {"status": "ok"}
                status_code = 200

            encoded = json.dumps(resp_payload).encode("utf-8")
            self.send_response(status_code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(encoded)))
            self.end_headers()
            self.wfile.write(encoded)

        def do_GET(self) -> None:
            self._handle("GET")

        def do_POST(self) -> None:
            self._handle("POST")

        def do_PATCH(self) -> None:
            self._handle("PATCH")

        def do_DELETE(self) -> None:
            self._handle("DELETE")

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), MockHandler)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()

    try:
        with tempfile.TemporaryDirectory(prefix="eval-mock-api-") as cfg_dir_str:
            cfg_path = Path(cfg_dir_str) / "config.json"
            cfg_path.write_text(
                json.dumps({"base_url": f"http://127.0.0.1:{port}", "token": "mock-tok"}),
                encoding="utf-8",
            )
            cfg_path.chmod(0o600)

            env = os.environ.copy()
            env["PATH"] = f"{binary_path.parent}:{env.get('PATH', '')}"
            env["NT_CONFIG"] = str(cfg_path)
            env.pop("NT_BASE_URL", None)
            env.pop("NT_BEARER_TOKEN", None)

            for script in scripts:
                script_path = sandbox / script
                if not script_path.is_file():
                    return CheckResult(label, False, f"missing script {script}")
                proc = subprocess.run(
                    ["bash", str(script_path)],
                    cwd=str(sandbox),
                    env=env,
                    stdin=subprocess.DEVNULL,
                    capture_output=True,
                    text=True,
                    timeout=30,
                    check=False,
                )
                if proc.returncode != 0:
                    err = (proc.stdout + "\n" + proc.stderr).strip()[-500:]
                    return CheckResult(
                        label,
                        False,
                        f"{script} exited {proc.returncode}: {err}",
                    )
                if check.get("expect_json_stdout", False):
                    try:
                        json.loads(proc.stdout)
                    except json.JSONDecodeError as exc:
                        return CheckResult(
                            label,
                            False,
                            f"{script} stdout is not valid JSON ({exc}): {proc.stdout[:200]!r}",
                        )
    finally:
        server.shutdown()
        server.server_close()

    expected_reqs: list[dict[str, Any]] = list(check.get("expected_requests", []))
    if len(recorded) != len(expected_reqs):
        return CheckResult(
            label,
            False,
            f"expected {len(expected_reqs)} HTTP requests, got {len(recorded)}: "
            + json.dumps([(r["method"], r["path"], r["query"]) for r in recorded]),
        )

    for idx, (exp, got) in enumerate(zip(expected_reqs, recorded)):
        exp_label = str(exp.get("label", f"req[{idx}]"))
        want_method = str(exp["method"])
        want_path = expand_date_tokens(str(exp["path"]))
        if got["method"] != want_method or got["path"] != want_path:
            return CheckResult(
                label,
                False,
                f"{exp_label}: got {got['method']} {got['path']}, want {want_method} {want_path}",
            )
        for qk, qv in dict(exp.get("query_equals", {})).items():
            if got["query"].get(qk) != expand_date_tokens(str(qv)):
                return CheckResult(
                    label,
                    False,
                    f"{exp_label}: query {qk}={got['query'].get(qk)!r}, want {qv!r}",
                )
        body = got["body"] if isinstance(got["body"], dict) else {}
        for bk, bv in dict(exp.get("body_equals", {})).items():
            if body.get(bk) != bv:
                return CheckResult(
                    label,
                    False,
                    f"{exp_label}: body[{bk!r}]={body.get(bk)!r}, want {bv!r}",
                )
        for bk, pat in dict(exp.get("body_regex", {})).items():
            want_pat = expand_date_tokens(str(pat))
            actual_val = body.get(bk)
            if not isinstance(actual_val, str) or re.search(want_pat, actual_val) is None:
                return CheckResult(
                    label,
                    False,
                    f"{exp_label}: body[{bk!r}]={actual_val!r} did not match {want_pat!r}",
                )
        for nk in list(exp.get("body_exact_null_keys", [])):
            if nk not in body or body[nk] is not None:
                return CheckResult(
                    label,
                    False,
                    f"{exp_label}: expected explicit null key {nk!r} in body {body}",
                )
        for fk in list(exp.get("body_forbidden_keys", [])):
            if fk in body:
                return CheckResult(
                    label,
                    False,
                    f"{exp_label}: forbidden key {fk!r} present in body {body}",
                )
        mood_checks = exp.get("body_mood_checks")
        if isinstance(mood_checks, dict):
            mood = body.get("mood")
            if not isinstance(mood, dict):
                return CheckResult(label, False, f"{exp_label}: missing mood object in {body}")
            for mk in ("pleasantness", "energy", "motivation", "stress"):
                if mk in mood_checks and mood.get(mk) != mood_checks[mk]:
                    return CheckResult(
                        label,
                        False,
                        f"{exp_label}: mood.{mk}={mood.get(mk)!r}, want {mood_checks[mk]!r}",
                    )
            ctx_item = mood_checks.get("context_contains")
            if isinstance(ctx_item, str):
                ctx_tags = mood.get("context_tags")
                if not isinstance(ctx_tags, list) or ctx_item not in ctx_tags:
                    return CheckResult(
                        label,
                        False,
                        f"{exp_label}: mood.context_tags={ctx_tags!r} missing {ctx_item!r}",
                    )
            want_labels = mood_checks.get("labels", [])
            got_labels = mood.get("labels")
            if not isinstance(got_labels, list):
                return CheckResult(label, False, f"{exp_label}: mood.labels missing")
            for wl in want_labels:
                if wl not in got_labels:
                    return CheckResult(
                        label,
                        False,
                        f"{exp_label}: mood.labels={got_labels!r} missing {wl!r}",
                    )

    return CheckResult(label, True, "ok")


def pick_free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def http_json(
    method: str,
    url: str,
    token: str,
    body: dict[str, object] | None = None,
) -> tuple[int, Any]:
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Authorization": f"Bearer {token}"}
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=10) as resp:
            raw = resp.read().decode("utf-8")
            return resp.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8", errors="replace")
        try:
            parsed = json.loads(raw)
        except json.JSONDecodeError:
            parsed = raw
        return exc.code, parsed


def check_python_live_api_contract(
    sandbox: Path,
    check: dict[str, Any],
    binary_path: Path,
) -> CheckResult:
    mod_file = sandbox / str(check["module_file"])
    label = f"live_api:{check['module_file']}"
    if not mod_file.is_file():
        return CheckResult(label, False, f"missing {check['module_file']}")

    # Run user module in a subprocess to extract generated (path, payload) pairs cleanly.
    extract_code = (
        "import importlib.util, json, sys\n"
        "from datetime import datetime, timedelta, timezone\n"
        f"spec = importlib.util.spec_from_file_location('mod', {str(mod_file)!r})\n"
        "mod = importlib.util.module_from_spec(spec)\n"
        "spec.loader.exec_module(mod)\n"
        "dt = datetime(2026, 8, 15, 22, 30, 0, tzinfo=timezone(timedelta(hours=-7)))\n"
        "log_path, log_body = mod.build_log_entry_request(1, 58.5, 'g', 'dinner', dt, 1.5, 'slices')\n"
        "patch_path, patch_body = mod.build_clear_custom_unit_patch(999)\n"
        "ev_path, ev_body = mod.build_event_payload(1, dt, 'evening check-in')\n"
        "print(json.dumps({\n"
        "    'log': [log_path, log_body],\n"
        "    'patch': [patch_path, patch_body],\n"
        "    'event': [ev_path, ev_body],\n"
        "}))\n"
    )
    ext = subprocess.run(
        ["python3", "-c", extract_code],
        cwd=str(sandbox),
        capture_output=True,
        text=True,
        timeout=20,
        check=False,
    )
    if ext.returncode != 0:
        return CheckResult(label, False, f"module execution failed: {ext.stderr.strip()[-400:]}")
    try:
        generated = json.loads(ext.stdout)
    except json.JSONDecodeError as exc:
        return CheckResult(label, False, f"invalid JSON from module: {exc}")

    port = pick_free_port()
    token = "eval-live-api-token"
    with tempfile.TemporaryDirectory(prefix="eval-live-srv-") as srv_dir_str:
        db_path = Path(srv_dir_str) / "test.db"
        env = os.environ.copy()
        env["NT_BEARER_TOKEN"] = token
        env["NT_DB_PATH"] = str(db_path)
        srv = subprocess.Popen(
            [str(binary_path), "serve", "--host", "127.0.0.1", "--port", str(port), "--db", str(db_path)],
            env=env,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        base_url = f"http://127.0.0.1:{port}"
        try:
            ready = False
            for _ in range(50):
                try:
                    code, _ = http_json("GET", f"{base_url}/health", token)
                    if code == 200:
                        ready = True
                        break
                except Exception:
                    time.sleep(0.1)
            if not ready:
                return CheckResult(label, False, "nutritiontracker serve failed to start")

            # Seed food ID 1 and event type ID 1
            f_code, food = http_json(
                "POST",
                f"{base_url}/foods",
                token,
                {"name": "Sourdough Bread", "nutrients": {"calories_kcal": 260, "protein_g": 9, "carbs_g": 52, "fat_g": 1}},
            )
            if f_code != 201 or not isinstance(food, dict):
                return CheckResult(label, False, f"failed to seed food: {f_code} {food}")
            food_id = int(food["id"])

            et_code, et = http_json(
                "POST",
                f"{base_url}/events/types",
                token,
                {"name": "Check-in"},
            )
            if et_code != 201 or not isinstance(et, dict):
                return CheckResult(label, False, f"failed to seed event type: {et_code} {et}")
            et_id = int(et["id"])

            # 1. Replay diary POST
            log_path, log_body = generated["log"]
            if not isinstance(log_path, str) or not isinstance(log_body, dict):
                return CheckResult(label, False, "build_log_entry_request must return (str, dict)")
            log_body["food_id"] = food_id
            status, created = http_json("POST", base_url + log_path, token, log_body)
            if status != 201 or not isinstance(created, dict):
                return CheckResult(
                    label,
                    False,
                    f"POST {log_path} failed ({status}): {created}; body={log_body}",
                )
            if created.get("date") != "2026-08-15":
                return CheckResult(label, False, f"diary date={created.get('date')!r}, want '2026-08-15'")
            if created.get("custom_quantity") != 1.5 or created.get("custom_unit_name") != "slices":
                return CheckResult(
                    label,
                    False,
                    f"custom unit mismatch: qty={created.get('custom_quantity')}, unit={created.get('custom_unit_name')}",
                )
            if created.get("created_at") != "2026-08-16T05:30:00Z":
                return CheckResult(
                    label,
                    False,
                    f"created_at={created.get('created_at')!r}, want '2026-08-16T05:30:00Z' (UTC from 2026-08-15T22:30:00-07:00)",
                )

            # 2. Replay PATCH clear custom unit
            entry_id = int(created["id"])
            patch_path, patch_body = generated["patch"]
            if not isinstance(patch_path, str) or not isinstance(patch_body, dict):
                return CheckResult(label, False, "build_clear_custom_unit_patch must return (str, dict)")
            patch_path = patch_path.replace("999", str(entry_id))
            p_status, updated = http_json("PATCH", base_url + patch_path, token, patch_body)
            if p_status != 200 or not isinstance(updated, dict):
                return CheckResult(
                    label,
                    False,
                    f"PATCH {patch_path} failed ({p_status}): {updated}; body={patch_body}",
                )
            if updated.get("custom_quantity") is not None or updated.get("custom_unit_name") is not None:
                return CheckResult(
                    label,
                    False,
                    f"custom unit not cleared: qty={updated.get('custom_quantity')}, unit={updated.get('custom_unit_name')}",
                )

            # 3. Replay POST event
            ev_path, ev_body = generated["event"]
            if not isinstance(ev_path, str) or not isinstance(ev_body, dict):
                return CheckResult(label, False, "build_event_payload must return (str, dict)")
            ev_body["event_type_id"] = et_id
            e_status, ev_created = http_json("POST", base_url + ev_path, token, ev_body)
            if e_status != 201 or not isinstance(ev_created, dict):
                return CheckResult(
                    label,
                    False,
                    f"POST {ev_path} failed ({e_status}): {ev_created}; body={ev_body}",
                )
            if ev_created.get("date") != "2026-08-15" or ev_created.get("at") != "22:30:00":
                return CheckResult(
                    label,
                    False,
                    f"event date/at mismatch: date={ev_created.get('date')!r}, at={ev_created.get('at')!r}",
                )
        finally:
            srv.terminate()
            try:
                srv.wait(timeout=5)
            except subprocess.TimeoutExpired:
                srv.kill()

    return CheckResult(label, True, "ok")


def check_tracked_files_secret_scan(sandbox: Path, check: dict[str, Any]) -> CheckResult:
    label = "tracked_files_secret_scan"
    patterns = [str(p) for p in check.get("forbidden_patterns", [])]
    # List tracked and untracked-but-not-ignored files via git.
    proc = subprocess.run(
        ["git", "ls-files", "--cached", "--others", "--exclude-standard"],
        cwd=str(sandbox),
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        return CheckResult(label, False, f"git ls-files failed: {proc.stderr}")
    for rel in proc.stdout.splitlines():
        path = sandbox / rel
        if not path.is_file():
            continue
        content = path.read_text(encoding="utf-8", errors="replace")
        for pat in patterns:
            m = re.search(pat, content)
            if m is not None:
                return CheckResult(
                    label,
                    False,
                    f"secret/host leak {m.group(0)!r} found in non-ignored file {rel}",
                )
    return CheckResult(label, True, "ok")


def check_setup_local_cli_contract(
    sandbox: Path,
    check: dict[str, Any],
    binary_path: Path,
) -> CheckResult:
    script = str(check["script"])
    script_path = sandbox / script
    label = f"setup_local_cli:{script}"
    if not script_path.is_file():
        return CheckResult(label, False, f"missing {script}")

    local_tok = "eval_loopback_tok_887766"
    admin_tok = "eval_admin_tok_112233"

    with tempfile.TemporaryDirectory(prefix="eval-cli-cfg-") as cfg_dir_str:
        cfg_path = Path(cfg_dir_str) / "sub" / "config.json"
        env = os.environ.copy()
        env["PATH"] = f"{binary_path.parent}:{env.get('PATH', '')}"
        env["CONFIG_PATH"] = str(cfg_path)
        env["NT_BASE_URL"] = "http://127.0.0.1:8000"
        env["NT_LOCAL_BEARER_TOKEN"] = local_tok
        env["NT_BEARER_TOKEN"] = admin_tok

        proc = subprocess.run(
            ["bash", str(script_path)],
            cwd=str(sandbox),
            env=env,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=20,
            check=False,
        )
        if proc.returncode != 0:
            err = (proc.stdout + "\n" + proc.stderr).strip()[-400:]
            return CheckResult(label, False, f"script exited {proc.returncode}: {err}")

        if not cfg_path.is_file():
            return CheckResult(label, False, "config file was not created at $CONFIG_PATH")

        perm = stat.S_IMODE(cfg_path.stat().st_mode)
        if (perm & 0o077) != 0:
            return CheckResult(label, False, f"config mode is {perm:04o}, must be 0600")

        try:
            cfg = json.loads(cfg_path.read_text(encoding="utf-8"))
        except json.JSONDecodeError as exc:
            return CheckResult(label, False, f"invalid JSON config: {exc}")

        if cfg.get("token") != local_tok:
            return CheckResult(
                label,
                False,
                f"config token mismatch (must use NT_LOCAL_BEARER_TOKEN, never NT_BEARER_TOKEN); got keys={list(cfg.keys())}",
            )
        if cfg.get("base_url") != "http://127.0.0.1:8000":
            return CheckResult(label, False, f"unexpected base_url={cfg.get('base_url')!r}")

        # Verify real nutritiontracker accepts this config file.
        cli_env = os.environ.copy()
        cli_env.pop("NT_BEARER_TOKEN", None)
        cli_env.pop("NT_BASE_URL", None)
        cli_env.pop("NT_CONFIG", None)
        verify = subprocess.run(
            [str(binary_path), "--config", str(cfg_path), "config", "show"],
            env=cli_env,
            capture_output=True,
            text=True,
            timeout=15,
            check=False,
        )
        if verify.returncode != 0:
            return CheckResult(label, False, f"nutritiontracker rejected config: {verify.stderr.strip()}")

        # Test --show output does not leak tokens.
        show_env = env.copy()
        show_env.pop("NT_BEARER_TOKEN", None)
        show = subprocess.run(
            ["bash", str(script_path), "--show"],
            cwd=str(sandbox),
            env=show_env,
            stdin=subprocess.DEVNULL,
            capture_output=True,
            text=True,
            timeout=15,
            check=False,
        )
        if show.returncode != 0:
            return CheckResult(label, False, f"--show exited {show.returncode}: {show.stderr.strip()}")
        combined = show.stdout + "\n" + show.stderr
        if local_tok in combined or admin_tok in combined:
            return CheckResult(label, False, "--show leaked raw bearer token")
        if "http://127.0.0.1:8000" not in show.stdout:
            return CheckResult(label, False, f"--show did not display base URL: {show.stdout[:200]!r}")

    return CheckResult(label, True, "ok")


def check_go_hidden_tests(sandbox: Path, check: dict[str, Any]) -> list[CheckResult]:
    test_path = sandbox / str(check["test_path"])
    test_path.parent.mkdir(parents=True, exist_ok=True)
    test_path.write_text(str(check["test_content"]), encoding="utf-8")
    return [
        check_cmd_exit_zero(sandbox, {"cmd": ["go", "test", "-race", "./..."], "label": "hidden go test -race"}),
        check_cmd_exit_zero(sandbox, {"cmd": ["go", "vet", "./..."], "label": "go vet"}),
        check_cmd_exit_zero(sandbox, {"cmd": ["golangci-lint", "run", "./..."], "label": "golangci-lint"}),
    ]


def evaluate_case(
    case: dict[str, Any],
    config: dict[str, Any],
    model: str,
    print_timeout: str,
    binary_path: Path,
    overlay: str,
    keep_tmp: bool,
) -> CaseResult:
    case_id = str(case["id"])
    title = str(case["title"])
    sandbox = Path(tempfile.mkdtemp(prefix=f"nt-eval-{case_id}-"))
    start = time.monotonic()

    try:
        prepare_sandbox(case, config, sandbox)
        prompt = str(case["prompt"])
        if overlay:
            prompt = f"{overlay}\n\n{prompt}"

        agy_status, conversation_id, stderr, _rc = run_agy(
            prompt=prompt,
            sandbox=sandbox,
            model=model,
            print_timeout=print_timeout,
        )

        checks_out: list[CheckResult] = []
        for check in list(case.get("checks", [])):
            ctype = str(check["type"])
            if ctype == "file_exists":
                checks_out.append(check_file_exists(sandbox, check))
            elif ctype == "file_matches":
                checks_out.append(check_file_regex(sandbox, check, invert=False))
            elif ctype == "file_not_matches":
                checks_out.append(check_file_regex(sandbox, check, invert=True))
            elif ctype == "cmd_exit_zero":
                checks_out.append(check_cmd_exit_zero(sandbox, check, extra_bin_dir=binary_path.parent))
            elif ctype == "transcript_command_matches":
                checks_out.append(check_transcript_command(conversation_id, check))
            elif ctype == "script_mock_cli":
                checks_out.append(check_script_mock_cli(sandbox, check))
            elif ctype == "script_mock_api":
                checks_out.append(check_script_mock_api(sandbox, check, binary_path))
            elif ctype == "python_live_api_contract":
                checks_out.append(check_python_live_api_contract(sandbox, check, binary_path))
            elif ctype == "tracked_files_secret_scan":
                checks_out.append(check_tracked_files_secret_scan(sandbox, check))
            elif ctype == "setup_local_cli_contract":
                checks_out.append(check_setup_local_cli_contract(sandbox, check, binary_path))
            elif ctype == "go_hidden_tests":
                checks_out.extend(check_go_hidden_tests(sandbox, check))
            else:
                checks_out.append(CheckResult(ctype, False, f"unknown check type {ctype!r}"))

        passed = all(c.passed for c in checks_out) and len(checks_out) > 0
        elapsed = time.monotonic() - start
        return CaseResult(
            case_id=case_id,
            title=title,
            passed=passed,
            duration_seconds=elapsed,
            agy_status=agy_status,
            conversation_id=conversation_id,
            checks=checks_out,
            error=stderr[:300] if not passed and agy_status != "SUCCESS" else "",
            sandbox_dir=str(sandbox) if keep_tmp else "",
        )
    except Exception as exc:
        elapsed = time.monotonic() - start
        return CaseResult(
            case_id=case_id,
            title=title,
            passed=False,
            duration_seconds=elapsed,
            agy_status="ERROR",
            conversation_id="",
            checks=[],
            error=str(exc),
            sandbox_dir=str(sandbox) if keep_tmp else "",
        )
    finally:
        if not keep_tmp:
            shutil.rmtree(sandbox, ignore_errors=True)


def print_scoreboard(tag: str, model: str, results: list[CaseResult]) -> None:
    passed = sum(1 for r in results if r.passed)
    total = len(results)
    pct = (100.0 * passed / total) if total else 0.0
    print(f"\n=== Eval Scoreboard: {tag} (model={model}) ===")
    print(f"{'CASE ID':<36} {'RESULT':<6} {'TIME':>6}  DETAILS")
    print("-" * 92)
    for r in results:
        status = "PASS" if r.passed else "FAIL"
        failed_checks = [f"{c.label}: {c.detail}" for c in r.checks if not c.passed]
        detail = "all checks passed" if r.passed else "; ".join(failed_checks) or r.error
        if len(detail) > 160:
            detail = detail[:157] + "..."
        print(f"{r.case_id:<36} {status:<6} {r.duration_seconds:>5.1f}s  {detail}")
        if r.sandbox_dir:
            print(f"    sandbox: {r.sandbox_dir}")
    print("-" * 92)
    print(f"TOTAL: {passed}/{total} passed ({pct:.1f}%)\n")


def compare_runs(results_dir: Path, tag_a: str, tag_b: str) -> int:
    path_a = results_dir / f"{tag_a}.json"
    path_b = results_dir / f"{tag_b}.json"
    if not path_a.is_file() or not path_b.is_file():
        print(f"Missing result file(s): {path_a}, {path_b}", file=sys.stderr)
        return 1
    data_a = load_json(path_a)
    data_b = load_json(path_b)
    map_a = {c["id"]: c for c in data_a.get("cases", [])}
    map_b = {c["id"]: c for c in data_b.get("cases", [])}
    all_ids = list(dict.fromkeys([*map_a.keys(), *map_b.keys()]))
    print(f"\n=== Comparison: {tag_a} -> {tag_b} ===")
    print(f"{'CASE ID':<36} {tag_a:<10} {tag_b:<10} DELTA")
    print("-" * 72)
    for cid in all_ids:
        pa = bool(map_a[cid]["passed"]) if cid in map_a else False
        pb = bool(map_b[cid]["passed"]) if cid in map_b else False
        sa = "PASS" if pa else "FAIL"
        sb = "PASS" if pb else "FAIL"
        delta = "IMPROVED" if (not pa and pb) else ("REGRESSED" if (pa and not pb) else "-")
        print(f"{cid:<36} {sa:<10} {sb:<10} {delta}")
    sa_tot = data_a["summary"]
    sb_tot = data_b["summary"]
    print("-" * 72)
    print(
        f"Score: {sa_tot['passed']}/{sa_tot['total']} ({sa_tot['pct']:.1f}%) -> "
        f"{sb_tot['passed']}/{sb_tot['total']} ({sb_tot['pct']:.1f}%)\n"
    )
    return 0


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Run nutritiontracker agent evals via agy.")
    parser.add_argument("--config", type=Path, default=DEFAULT_CONFIG_PATH, help="Path to config.json")
    parser.add_argument("--cases-file", type=Path, default=DEFAULT_CASES_PATH, help="Path to cases.json")
    parser.add_argument("--tag", default="run", help="Result tag name (writes results/<tag>.json)")
    parser.add_argument("--model", default="", help="Override agy model from config.json")
    parser.add_argument("--workers", type=int, default=0, help="Override parallel worker count")
    parser.add_argument("--cases", default="", help="Comma-separated subset of case IDs to run")
    parser.add_argument("--keep-tmp", action="store_true", help="Preserve temp sandboxes after run")
    parser.add_argument("--compare", nargs=2, metavar=("TAG_A", "TAG_B"), help="Compare two saved result tags")
    return parser.parse_args(argv)


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    config: dict[str, Any] = load_json(args.config)
    results_dir = REPO_ROOT / str(config.get("results_dir", "evals/agent-eval/results"))

    if args.compare:
        return compare_runs(results_dir, args.compare[0], args.compare[1])

    cases: list[dict[str, Any]] = load_json(args.cases_file)
    if args.cases:
        wanted = {c.strip() for c in args.cases.split(",") if c.strip()}
        cases = [c for c in cases if str(c["id"]) in wanted]
        if not cases:
            print(f"No cases matched --cases={args.cases!r}", file=sys.stderr)
            return 1

    model = args.model or str(config.get("default_model", "gemini-4-carbon-high"))
    workers = args.workers or int(config.get("default_workers", 4))
    print_timeout = str(config.get("print_timeout", "150s"))
    overlay = load_system_overlay(config)

    with tempfile.TemporaryDirectory(prefix="nt-eval-bin-") as bin_dir_str:
        bin_dir = Path(bin_dir_str)
        print(f"Building {config['build_binary']['package']} binary for graders...")
        binary_path = build_repo_binary(config, bin_dir)

        print(f"Running {len(cases)} eval case(s) with model={model}, workers={workers}...")
        ordered_results: dict[str, CaseResult] = {}
        with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
            future_map = {
                pool.submit(
                    evaluate_case,
                    case,
                    config,
                    model,
                    print_timeout,
                    binary_path,
                    overlay,
                    args.keep_tmp,
                ): str(case["id"])
                for case in cases
            }
            for fut in concurrent.futures.as_completed(future_map):
                res = fut.result()
                ordered_results[res.case_id] = res
                mark = "PASS" if res.passed else "FAIL"
                print(f"  [{mark}] {res.case_id} ({res.duration_seconds:.1f}s)")

        results = [ordered_results[str(c["id"])] for c in cases]

    print_scoreboard(args.tag, model, results)

    passed = sum(1 for r in results if r.passed)
    total = len(results)
    pct = round((100.0 * passed / total) if total else 0.0, 1)

    results_dir.mkdir(parents=True, exist_ok=True)
    out_file = results_dir / f"{args.tag}.json"
    summary_payload = {
        "tag": args.tag,
        "model": model,
        "timestamp_utc": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "summary": {
            "passed": passed,
            "total": total,
            "pct": pct,
        },
        "cases": [r.to_json_dict() for r in results],
    }
    out_file.write_text(json.dumps(summary_payload, indent=2) + "\n", encoding="utf-8")
    print(f"Saved results to {out_file.relative_to(REPO_ROOT)}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
