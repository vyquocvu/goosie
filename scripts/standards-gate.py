#!/usr/bin/env python3
"""Fail-closed standards ladder runner for Goosie.

Exit codes: 0 the requested action passed, 1 a gate or validation failed,
2 the action was refused or could not reach a verdict.
"""

import argparse
import hashlib
import json
import os
import re
import signal
import subprocess
import sys
import threading
import time
from datetime import date, datetime, timezone
from pathlib import Path

OK, FAIL, REFUSE = 0, 1, 2
STATES = {"unmeasured", "provisional", "closed", "regressed", "stale"}


def out(msg=""):
    print(msg, flush=True)


def err(msg):
    print(msg, file=sys.stderr, flush=True)


def utc_now():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def utc_stamp():
    return datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")


def sha_bytes(data):
    return hashlib.sha256(data).hexdigest()


def sha_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def read_json(path):
    with open(path, "r", encoding="utf-8") as fh:
        return json.load(fh)


def environment(root):
    def capture(cmd):
        try:
            return subprocess.run(
                cmd, cwd=root, capture_output=True, text=True, check=True
            ).stdout.strip()
        except (subprocess.CalledProcessError, FileNotFoundError):
            return ""

    env = {
        "go": capture(["go", "version"]),
        "os": capture(["uname", "-a"]),
    }
    try:
        gomod = (root / "go.mod").read_text(encoding="utf-8")
        match = re.search(r"(?m)^\s*github\.com/dop251/goja\s+(v\S+)", gomod)
        if match:
            env["goja"] = match.group(1)
    except OSError:
        pass
    pins = root / "testdata/oracle-pins.json"
    if pins.is_file():
        try:
            env["oracles"] = read_json(pins)
        except (OSError, json.JSONDecodeError):
            pass
    return env


def write_json(path, data):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(path.name + ".tmp")
    with open(tmp, "w", encoding="utf-8") as fh:
        json.dump(data, fh, indent=2, ensure_ascii=False)
        fh.write("\n")
    os.replace(tmp, path)


def repo_root():
    return Path(__file__).resolve().parent.parent


class Layout:
    def __init__(self, args):
        root = repo_root()
        self.root = root
        self.tiers_path = Path(args.tiers) if args.tiers else root / "docs/standards/tiers.v1.json"
        self.status_path = Path(args.status) if args.status else root / "docs/standards/status.json"
        self.artifacts = Path(args.artifacts) if args.artifacts else root / "artifacts/standards"
        self.reports = Path(args.reports) if args.reports else root / "docs/standards/reports"
        self.tiers = read_json(self.tiers_path)
        self.status = read_json(self.status_path)
        self.ladder = self.tiers.get("tiers", [])


def tier_ids(layout):
    return [t["id"] for t in layout.ladder]


def find_tier(layout, tid):
    for t in layout.ladder:
        if t["id"] == tid:
            return t
    return None


def is_standards_metadata(path):
    if path.startswith("artifacts/"):
        return True
    if path == "docs/standards/tiers.v1.json":
        return False
    return path.startswith("docs/standards/")


def git_state(root):
    try:
        head = subprocess.run(
            ["git", "rev-parse", "HEAD"], cwd=root, capture_output=True, text=True, check=True
        ).stdout.strip()
        code = subprocess.run(
            [
                "git",
                "log",
                "-1",
                "--format=%H",
                "--",
                "*.go",
                "go.mod",
                "go.sum",
                "third_party",
                "internal",
                "cmd",
            ],
            cwd=root,
            capture_output=True,
            text=True,
            check=True,
        ).stdout.strip()
        porcelain = subprocess.run(
            ["git", "status", "--porcelain", "-uall"],
            cwd=root,
            capture_output=True,
            text=True,
            check=True,
        ).stdout
        code_dirty = False
        metadata_dirty = False
        for line in porcelain.splitlines():
            if not line.strip():
                continue
            path = line[3:].strip()
            if " -> " in path:
                path = path.split(" -> ")[-1]
            if is_standards_metadata(path):
                metadata_dirty = True
            else:
                code_dirty = True
        return head, code or head, code_dirty, metadata_dirty
    except (subprocess.CalledProcessError, FileNotFoundError):
        return "unknown", "unknown", False, False


def validate_ladder(layout):
    problems = []
    tiers = layout.ladder
    if not tiers:
        return ["tiers file has no tiers"]
    ids = [t.get("id") for t in tiers]
    if len(set(ids)) != len(ids):
        problems.append("tier ids are not unique")
    expected = [f"T{i}" for i in range(len(tiers))]
    if ids != expected:
        problems.append(f"tier ids must be contiguous from T0: got {ids}")
        return problems
    gate_ids = set()
    for i, tier in enumerate(tiers):
        tid = tier["id"]
        requires = tier.get("requires", [])
        want = [tiers[i - 1]["id"]] if i else []
        if requires != want:
            problems.append(f"{tid}: requires {requires}, want exactly {want}")
        gates = tier.get("gates", [])
        if not gates:
            problems.append(f"{tid}: no gates")
        for gate in gates:
            gid = gate.get("id", "")
            if not gid.startswith(tid + "-"):
                problems.append(f"{tid}: gate id {gid!r} is not namespaced")
            if gid in gate_ids:
                problems.append(f"{tid}: duplicate gate id {gid!r}")
            gate_ids.add(gid)
            has_cmd = bool(gate.get("cmd"))
            has_manual = bool(gate.get("manual"))
            if has_cmd == has_manual:
                problems.append(f"{gid}: needs exactly one of cmd or manual")
            if has_cmd and gate.get("timeout_s", 0) <= 0:
                problems.append(f"{gid}: cmd gate needs a positive timeout_s")
            if has_manual and not gate.get("evidence_path"):
                problems.append(f"{gid}: manual gate needs evidence_path")
            if not gate.get("title"):
                problems.append(f"{gid}: missing title")
        for field in ("name", "scope", "claim"):
            if not tier.get(field):
                problems.append(f"{tid}: missing {field}")
    for entry in layout.tiers.get("policy", []):
        f = layout.root / entry.get("file", "")
        if not f.is_file():
            problems.append(f"policy {entry.get('id')}: missing file {entry.get('file')}")
            continue
        try:
            resolve_policy(entry, f)
        except Exception as exc:
            problems.append(f"policy {entry.get('id')}: {exc}")
        if entry.get("direction") not in ("min", "max"):
            problems.append(f"policy {entry.get('id')}: direction must be min or max")
        if "value" not in entry:
            problems.append(f"policy {entry.get('id')}: missing value")
    status_tiers = layout.status.get("tiers", {})
    for tid in ids:
        entry = status_tiers.get(tid)
        if not isinstance(entry, dict):
            problems.append(f"status: missing tier {tid}")
            continue
        if entry.get("state") not in STATES:
            problems.append(f"status: {tid} state {entry.get('state')!r} is not allowed")
    for tid in status_tiers:
        if tid not in ids:
            problems.append(f"status: unknown tier {tid}")
    return problems


def resolve_policy(entry, path):
    if "pointer" in entry:
        value = read_json(path)
        pointer = entry["pointer"]
        if not pointer.startswith("/"):
            raise ValueError("pointer must start with /")
        for part in pointer.split("/")[1:]:
            value = value[part]
        return value
    text = path.read_text(encoding="utf-8")
    match = re.search(entry["regex"], text, re.M)
    if not match:
        raise ValueError(f"regex {entry['regex']!r} did not match")
    return float(match.group(1))


def policy_in_scope(layout, tier_id, fname):
    for entry in layout.tiers.get("policy", []):
        if entry["file"] != fname:
            continue
        scope = entry.get("tiers")
        if scope is None or tier_id in scope:
            return True
    return False


def policy_records(layout, tier_id=None):
    records = {}
    values = {}
    for entry in layout.tiers.get("policy", []):
        scope = entry.get("tiers")
        if tier_id is not None and scope is not None and tier_id not in scope:
            continue
        path = layout.root / entry["file"]
        value = resolve_policy(entry, path)
        want = entry["value"]
        if entry["direction"] == "min" and value < want:
            raise ValueError(
                f"{entry['id']}: {value} is below the protected minimum {want}"
            )
        if entry["direction"] == "max" and value > want:
            raise ValueError(
                f"{entry['id']}: {value} is above the protected maximum {want}"
            )
        digest = sha_file(path)
        slot = records.setdefault(entry["file"], {"sha256": digest, "values": {}})
        if slot["sha256"] != digest:
            raise ValueError(f"{entry['file']}: changed while it was being read")
        slot["values"][entry["recorded_key"]] = value
        values[entry["recorded_key"]] = value
    return records, values


def check_ratchet(layout, records, strict_policy):
    problems = []
    warnings = []
    recorded = layout.status.get("policy", {})
    for fname, slot in records.items():
        old = recorded.get(fname)
        if not old:
            continue
        if old.get("sha256") != slot["sha256"]:
            msg = f"{fname}: policy file changed since the last ladder run; re-run the affected tiers"
            (problems if strict_policy else warnings).append(msg)
        for key, value in slot["values"].items():
            before = old.get("values", {}).get(key)
            if before is None:
                continue
            entry = next(
                (e for e in layout.tiers["policy"] if e["recorded_key"] == key), None
            )
            if not entry:
                continue
            if entry["direction"] == "min" and value < before:
                problems.append(f"{key}: ratchet fell from {before} to {value}")
            if entry["direction"] == "max" and value > before:
                problems.append(f"{key}: ratchet rose from {before} to {value}")
    return problems, warnings


def verify_evidence(layout):
    problems = []
    for tier in layout.ladder:
        entry = layout.status["tiers"].get(tier["id"], {})
        report = entry.get("report")
        if not report:
            continue
        path = layout.root / report
        if not path.is_file():
            problems.append(f"{tier['id']}: recorded report {report} is missing")
            continue
        got = sha_file(path)
        if entry.get("report_sha256") and got != entry["report_sha256"]:
            problems.append(f"{tier['id']}: report {report} does not match its recorded digest")
        try:
            data = read_json(path)
        except Exception as exc:
            problems.append(f"{tier['id']}: report {report} is unreadable: {exc}")
            continue
        if data.get("tier") != tier["id"]:
            problems.append(f"{tier['id']}: report {report} belongs to {data.get('tier')}")
        if data.get("state") != entry.get("state"):
            problems.append(
                f"{tier['id']}: status says {entry.get('state')}, report says {data.get('state')}"
            )
        if entry.get("commit") and data.get("commit") != entry.get("commit"):
            problems.append(f"{tier['id']}: report commit does not match status commit")
        if entry.get("state") == "closed" and data.get("dirty"):
            problems.append(f"{tier['id']}: a closed tier cannot rest on a dirty-tree report")
        for fname, slot in data.get("policy", {}).items():
            if not policy_in_scope(layout, tier["id"], fname):
                continue
            current = layout.root / fname
            if not current.is_file():
                problems.append(f"{tier['id']}: policy file {fname} is missing")
                continue
            if sha_file(current) != slot.get("sha256"):
                problems.append(
                    f"{tier['id']}: {fname} changed since this tier was validated; re-run it"
                )
    return problems


def gate_waiver(tier, gate):
    for waiver in tier.get("waivers", []):
        if waiver.get("gate") != gate["id"]:
            continue
        if len((waiver.get("reason") or "").strip()) < 8:
            continue
        try:
            expires = date.fromisoformat(waiver.get("expires", ""))
        except ValueError:
            continue
        if expires < date.today():
            continue
        if not gate.get("waivable", False):
            return None
        return waiver
    return None


def prereq_problems(layout, tier, strict_commits):
    problems = []
    for req in tier.get("requires", []):
        entry = layout.status["tiers"].get(req, {})
        state = entry.get("state")
        if state != "closed":
            problems.append(f"{req} is {state or 'missing'}; a lower tier must be closed first")
            continue
        _, commit, _, _ = git_state(layout.root)
        if entry.get("commit") and commit != "unknown" and entry["commit"] != commit:
            msg = f"{req} was closed at {entry['commit'][:12]}, HEAD is {commit[:12]}"
            if strict_commits:
                problems.append(msg + "; re-run it on this commit")
            else:
                err(f"warning: {msg}; closure is not yet claimed for this commit")
    return problems


def stream_reader(pipe, handle, quiet):
    for line in pipe:
        handle.write(line)
        handle.flush()
        if not quiet:
            sys.stdout.write(line)
            sys.stdout.flush()


def display_path(layout, path):
    try:
        return str(path.relative_to(layout.root))
    except ValueError:
        return str(path)


def run_gate(layout, gate, log_dir, quiet):
    log_path = log_dir / (gate["id"] + ".log")
    started = time.time()
    exit_code = 0
    detail = ""
    with open(log_path, "w", encoding="utf-8") as log:
        log.write(f"$ {gate['cmd']}\n")
        log.flush()
        proc = subprocess.Popen(
            gate["cmd"],
            shell=True,
            cwd=str(layout.root),
            executable="/bin/bash",
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            errors="replace",
            start_new_session=True,
        )
        reader = threading.Thread(target=stream_reader, args=(proc.stdout, log, quiet))
        reader.daemon = True
        reader.start()
        try:
            exit_code = proc.wait(timeout=gate.get("timeout_s", 3600))
        except subprocess.TimeoutExpired:
            detail = f"timed out after {gate.get('timeout_s', 3600)}s"
            try:
                os.killpg(proc.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            exit_code = 124
        reader.join(timeout=10)
        log.write(f"\n[exit {exit_code}] {detail}\n")
    return {
        "id": gate["id"],
        "state": "passed" if exit_code == 0 else "failed",
        "exit": exit_code,
        "detail": detail,
        "seconds": round(time.time() - started, 3),
        "log": display_path(layout, log_path),
        "log_sha256": sha_file(log_path),
    }


def check_manual_gate(layout, gate):
    path = layout.root / gate["evidence_path"]
    if not path.is_file():
        return {"id": gate["id"], "state": "failed", "exit": 1,
                "detail": f"missing evidence {gate['evidence_path']}", "seconds": 0}
    text = path.read_text(encoding="utf-8", errors="replace")
    _, commit, _, _ = git_state(layout.root)
    match = re.search(r"(?m)^Commit:\s*([0-9a-fA-F]{7,40})\s*$", text)
    approved = re.search(r"(?m)^Approved-by:\s*(\S.*)$", text)
    problems = []
    if not match:
        problems.append("evidence needs a 'Commit: <sha>' line")
    elif not commit.startswith(match.group(1)):
        problems.append(f"evidence commit {match.group(1)} is not the code commit {commit[:12]}")
    if not approved:
        problems.append("evidence needs an 'Approved-by:' line")
    if problems:
        return {"id": gate["id"], "state": "failed", "exit": 1,
                "detail": "; ".join(problems), "seconds": 0}
    return {"id": gate["id"], "state": "passed", "exit": 0,
            "detail": f"signed by {approved.group(1).strip()}", "seconds": 0}


def demote(layout, from_index, reason):
    changed = []
    for tier in layout.ladder[from_index + 1:]:
        entry = layout.status["tiers"][tier["id"]]
        if entry.get("state") in ("closed", "provisional"):
            entry["state"] = "stale"
            entry["stale_reason"] = reason
            entry.pop("closed_at", None)
            changed.append(tier["id"])
    return changed


def print_table(layout):
    out(f"{'tier':4}  {'state':11}  {'commit':12}  claim")
    out(f"{'----':4}  {'-----':11}  {'------':12}  -----")
    for tier in layout.ladder:
        entry = layout.status["tiers"].get(tier["id"], {})
        state = entry.get("state", "missing")
        commit = (entry.get("commit") or "-")[:12]
        out(f"{tier['id']:4}  {state:11}  {commit:12}  {tier['name']}")


def cmd_list(layout, args):
    if args.json:
        write_json_stdout(layout.tiers)
        return OK
    for tier in layout.ladder:
        external = sum(1 for g in tier["gates"] if g.get("external"))
        out(
            f"{tier['id']}  {tier['name']}\n"
            f"     requires: {', '.join(tier.get('requires', [])) or '-'}\n"
            f"     gates: {len(tier['gates'])} ({external} external)"
        )
    return OK


def write_json_stdout(data):
    json.dump(data, sys.stdout, indent=2, ensure_ascii=False)
    sys.stdout.write("\n")


def cmd_check(layout, args):
    problems = validate_ladder(layout)
    records, _ = policy_records(layout)
    ratchet_problems, warnings = check_ratchet(layout, records, args.strict_policy)
    problems += ratchet_problems
    problems += verify_evidence(layout)
    for warning in warnings:
        err(f"warning: {warning}")
    if problems:
        for problem in problems:
            err(f"FAIL: {problem}")
        return FAIL
    out("standards ladder: OK")
    return OK


def cmd_status(layout, args):
    if args.json:
        write_json_stdout(layout.status)
        return OK
    print_table(layout)
    return OK


def cmd_plan(layout, args):
    tier = find_tier(layout, args.tier)
    if not tier:
        err(f"unknown tier {args.tier}")
        return REFUSE
    problems = validate_ladder(layout)
    problems += prereq_problems(layout, tier, args.strict_commits)
    records, values = policy_records(layout)
    ratchet_problems, warnings = check_ratchet(layout, records, False)
    problems += ratchet_problems
    for warning in warnings:
        err(f"warning: {warning}")
    if problems:
        for problem in problems:
            err(f"REFUSED: {problem}")
        return REFUSE
    out(f"{tier['id']}  {tier['name']}")
    out(f"claim: {tier['claim']}")
    for gate in tier["gates"]:
        kind = "manual" if gate.get("manual") else ("external" if gate.get("external") else "local")
        out(f"  {gate['id']:6} [{kind:8}] {gate['title']}")
        if gate.get("cmd"):
            out(f"         $ {gate['cmd']}")
    if values:
        out("policy values: " + ", ".join(f"{k}={v}" for k, v in sorted(values.items())))
    return OK


def cmd_run(layout, args):
    tier = find_tier(layout, args.tier)
    if not tier:
        err(f"unknown tier {args.tier}")
        return REFUSE
    problems = validate_ladder(layout)
    problems += prereq_problems(layout, tier, args.strict_commits)
    if problems:
        for problem in problems:
            err(f"REFUSED: {problem}")
        return REFUSE
    head, commit, dirty, metadata_dirty = git_state(layout.root)
    if dirty and not args.allow_dirty:
        err("REFUSED: working tree is dirty; commit first or pass --allow-dirty for provisional evidence")
        return REFUSE
    if dirty:
        err("warning: code changes outside docs/standards are uncommitted; the result will be provisional")
    elif metadata_dirty:
        out("note: only standards metadata is uncommitted; it does not affect the candidate")

    records, _ = policy_records(layout)
    tier_records, _ = policy_records(layout, tier["id"])
    ratchet_problems, ratchet_warnings = check_ratchet(layout, records, False)
    for warning in ratchet_warnings:
        err(f"warning: {warning}")
    if ratchet_problems:
        for problem in ratchet_problems:
            err(f"REFUSED: {problem}")
        return REFUSE
    stamp = utc_stamp()
    run_dir = layout.artifacts / tier["id"] / stamp
    run_dir.mkdir(parents=True, exist_ok=True)
    started = utc_now()
    results = []
    waived = []
    skipped = []

    for gate in tier["gates"]:
        if args.skip_external and gate.get("external"):
            skipped.append(gate["id"])
            out(f"skip {gate['id']} (external)")
            continue
        waiver = gate_waiver(tier, gate)
        if waiver:
            waived.append({"gate": gate["id"], "reason": waiver["reason"],
                           "expires": waiver["expires"]})
            out(f"waive {gate['id']} until {waiver['expires']}: {waiver['reason']}")
            results.append({"id": gate["id"], "state": "waived", "exit": 0,
                            "detail": waiver["reason"], "seconds": 0})
            continue
        out(f"run  {gate['id']}  {gate['title']}")
        result = check_manual_gate(layout, gate) if gate.get("manual") else run_gate(
            layout, gate, run_dir, args.quiet
        )
        results.append(result)
        out(f"     -> {result['state']} (exit {result['exit']}, {result['seconds']}s)")

    failed = [r for r in results if r["state"] == "failed"]
    if failed:
        state = "regressed"
    elif dirty or skipped:
        state = "provisional"
    else:
        state = "closed"

    report = {
        "schema": 1,
        "tier": tier["id"],
        "state": state,
        "commit": commit,
        "head": head,
        "dirty": dirty,
        "metadata_dirty": metadata_dirty,
        "started": started,
        "finished": utc_now(),
        "environment": environment(layout.root),
        "policy": tier_records,
        "skipped_external": skipped,
        "waived": waived,
        "gates": results,
    }
    report_path = layout.reports / tier["id"] / (stamp + ".json")
    write_json(report_path, report)
    digest = sha_file(report_path)

    entry = layout.status["tiers"][tier["id"]]
    entry.clear()
    entry.update(
        {
            "state": state,
            "commit": commit,
            "head": head,
            "dirty": dirty,
            "metadata_dirty": metadata_dirty,
            "updated": report["finished"],
            "report": display_path(layout, report_path),
            "report_sha256": digest,
            "policy": tier_records,
            "gates": [{"id": r["id"], "state": r["state"], "exit": r["exit"]} for r in results],
        }
    )
    if state == "closed":
        entry["closed_at"] = report["finished"]
    if failed:
        entry["failed_gates"] = [r["id"] for r in failed]
        entry["failure_detail"] = "; ".join(f"{r['id']}: {r['detail'] or r['exit']}" for r in failed)

    index = tier_ids(layout).index(tier["id"])
    if state == "closed":
        for higher in layout.ladder[index + 1:]:
            other = layout.status["tiers"][higher["id"]]
            if other.get("state") == "closed" and other.get("commit") != commit:
                other["state"] = "stale"
                other["stale_reason"] = f"{tier['id']} re-closed at {commit[:12]}"
                other.pop("closed_at", None)
    else:
        demoted = demote(layout, index, f"{tier['id']} is {state} on {commit[:12]}")
        if demoted:
            out("demoted: " + ", ".join(demoted))

    layout.status["policy"] = records
    layout.status["updated"] = report["finished"]
    write_json(layout.status_path, layout.status)

    out(f"report: {report_path}")
    out(f"{tier['id']}: {state}")
    return FAIL if failed else OK


def cmd_invalidate(layout, args):
    tier = find_tier(layout, args.tier)
    if not tier:
        err(f"unknown tier {args.tier}")
        return REFUSE
    entry = layout.status["tiers"][tier["id"]]
    entry["state"] = "stale"
    entry["stale_reason"] = args.reason or "invalidated manually"
    entry.pop("closed_at", None)
    demoted = demote(layout, tier_ids(layout).index(tier["id"]), entry["stale_reason"])
    layout.status["updated"] = utc_now()
    write_json(layout.status_path, layout.status)
    out(f"{tier['id']}: stale ({entry['stale_reason']})")
    if demoted:
        out("demoted: " + ", ".join(demoted))
    return OK


def build_parser():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tiers", help="tiers manifest (default docs/standards/tiers.v1.json)")
    parser.add_argument("--status", help="status manifest (default docs/standards/status.json)")
    parser.add_argument("--artifacts", help="raw log directory (default artifacts/standards)")
    parser.add_argument("--reports", help="compact report directory (default docs/standards/reports)")
    sub = parser.add_subparsers(dest="command", required=True)

    p = sub.add_parser("list", help="list tiers and gates")
    p.add_argument("--json", action="store_true")

    p = sub.add_parser("check", help="validate the ladder, evidence digests and policy ratchet")
    p.add_argument("--strict-policy", action="store_true")

    p = sub.add_parser("status", help="print recorded tier states")
    p.add_argument("--json", action="store_true")

    p = sub.add_parser("plan", help="print the gates for a tier; refuse when a lower tier is not closed")
    p.add_argument("tier")
    p.add_argument("--strict-commits", action="store_true")

    p = sub.add_parser("run", help="run a tier and mint evidence")
    p.add_argument("tier")
    p.add_argument("--allow-dirty", action="store_true")
    p.add_argument("--skip-external", action="store_true")
    p.add_argument("--strict-commits", action="store_true")
    p.add_argument("--quiet", action="store_true")

    p = sub.add_parser("invalidate", help="mark a tier stale and demote the tiers above it")
    p.add_argument("tier")
    p.add_argument("--reason", default="")
    return parser


def main(argv):
    args = build_parser().parse_args(argv)
    try:
        layout = Layout(args)
    except (OSError, json.JSONDecodeError) as exc:
        err(f"cannot load ladder: {exc}")
        return REFUSE
    handlers = {
        "list": cmd_list,
        "check": cmd_check,
        "status": cmd_status,
        "plan": cmd_plan,
        "run": cmd_run,
        "invalidate": cmd_invalidate,
    }
    try:
        return handlers[args.command](layout, args)
    except (OSError, KeyError, ValueError, json.JSONDecodeError) as exc:
        err(f"FAIL: {exc}")
        return FAIL


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
