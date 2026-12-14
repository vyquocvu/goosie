import argparse
import hashlib
import importlib.metadata
import json
import os
import re
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent.parent
FIXTURES = ROOT / "testdata/dev-loop"
WIDTH, HEIGHT = 400, 300
JOURNEYS = (
    "TestE2ECoreBrowserJourney", "TestE2ESearchEngineSettingsJourney",
    "TestE2EFilePickerSelectionReachesScript", "TestE2EFindJourney",
    "TestE2ETabIsolationJourney", "TestE2EClosingBrowserWaitsForDeferredFontCompletion",
    "TestWheelProjectsAccessibilityByFirstScrolledFrame",
)
ARCH = ("./internal/archtest",)


def run(command, log, env, timeout=140):
    with log.open("w") as out:
        try:
            return subprocess.run(command, cwd=ROOT, stdout=out, stderr=subprocess.STDOUT,
                                  env=env, timeout=timeout, check=False).returncode
        except subprocess.TimeoutExpired:
            out.write("\nTimed out.\n")
            return 124
        except OSError as err:
            out.write(str(err) + "\n")
            return 127


def digest(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()


def git_state():
    def git(*args):
        return subprocess.check_output(["git", *args], cwd=ROOT)
    return {"head": git("rev-parse", "HEAD").decode().strip(),
            "tracked_delta_sha256": hashlib.sha256(git("diff", "HEAD", "--binary")).hexdigest(),
            "status": git("status", "--short", "--untracked-files=all").decode().splitlines()}


def build_env(out):
    env = os.environ.copy()
    original_home = Path.home()
    env.setdefault("GOPATH", str(original_home / "go"))
    env.setdefault("GOMODCACHE", str(original_home / "go/pkg/mod"))
    env.setdefault("PLAYWRIGHT_BROWSERS_PATH", str(
        original_home / ("Library/Caches/ms-playwright" if sys.platform == "darwin" else ".cache/ms-playwright")
    ))
    for key, name in (("HOME", "home"), ("TMPDIR", "tmp"), ("XDG_CACHE_HOME", "cache"),
                      ("XDG_CONFIG_HOME", "config"), ("XDG_DATA_HOME", "data")):
        path = out / name
        path.mkdir()
        env[key] = str(path)
    return env


def pixels(path, points):
    from PIL import Image
    with Image.open(path) as src:
        if src.size != (WIDTH, HEIGHT):
            raise ValueError(f"unexpected screenshot dimensions {src.size}")
        rgba = src.convert("RGB")
        return [list(rgba.getpixel(tuple(point))) for point in points]


def checks(args, binary, out, env, report):
    saved = {k: os.environ.get(k) for k in env if os.environ.get(k) != env[k]}
    os.environ.update(env)
    try:
        from playwright.sync_api import sync_playwright
        with sync_playwright() as pw:
            options = {"headless": True}
            if args.chromium_executable:
                options["executable_path"] = str(args.chromium_executable.resolve())
            exe = Path(options.get("executable_path", pw.chromium.executable_path))
            browser = pw.chromium.launch(**options)
            report["oracle"] = {"browser": browser.version,
                                "playwright": importlib.metadata.version("playwright"),
                                "executable_sha256": digest(exe) if exe.is_file() else None,
                                "viewport": [WIDTH, HEIGHT], "dpr": 1, "color_scheme": "light"}
            cases = json.loads((FIXTURES / "cases.json").read_text())
            if not cases or len({c["id"] for c in cases}) != len(cases):
                raise ValueError("case list is empty or IDs are not unique")
            action = {"id": "ACTION-001", "status": "ERROR"}
            report["cases"].append(action)
            action["expected"] = "flag|true|button:click,flag:focus,flag:change"
            fixture = FIXTURES / "html-interaction.html"
            action["fixture_sha256"] = digest(fixture)
            context = browser.new_context(viewport={"width": 640, "height": 480},
                                          color_scheme="light", device_scale_factor=1)
            try:
                page = context.new_page()
                page.goto(fixture.as_uri(), wait_until="load", timeout=12000)
                page.mouse.click(32, 16)
                page.keyboard.press("Tab")
                page.keyboard.press("Space")
                action["chromium"] = page.evaluate("qaState()")
            finally:
                context.close()
            action_log = out / "interaction.log"
            action["goosie_exit"] = run([report["go"], "test", "-mod=readonly", "-count=1",
                                        "-timeout=40s", "-v", "-run", "^TestDevLoopInteractionOracle$",
                                        "./cmd/goosie"], action_log, env)
            logs = action_log.read_text()
            matches = re.findall(r"DEV_LOOP_INTERACTION_STATE=(.+)", logs)
            if action["chromium"] != action["expected"]:
                action["status"] = "ORACLE_MISMATCH"
            elif not action["goosie_exit"] and len(matches)==1:
                action["goosie"] = matches[0].strip()
                action["status"] = "PASS" if action["goosie"] == action["chromium"] else "FAIL"
            elif "timed out waiting for interaction input processed" in logs:
                action["status"] = "FAIL"
            scroll = {"id": "ACTION-002", "status": "ERROR", "viewport": [400, 300]}
            report["cases"].append(scroll)
            scroll["expected"] = [
                "0|0|upper|fixed-child|",
                "300|0|lower|fixed-child|nested-upper",
                "300|124|lower|fixed-child|nested-lower",
            ]
            fixture = FIXTURES / "js-scroll-hit.html"
            scroll["fixture_sha256"] = digest(fixture)
            context = browser.new_context(viewport={"width": 400, "height": 300},
                                          color_scheme="light", device_scale_factor=1)
            try:
                page = context.new_page()
                page.goto(fixture.as_uri(), wait_until="load", timeout=12000)
                scroll["chromium"] = [page.evaluate(query) for query in (
                    "qaHitState(0,0)", "qaHitState(300,0)", "qaHitState(300,124)",
                )]
            finally:
                context.close()
            scroll_log = out / "scroll-hit.log"
            scroll["goosie_exit"] = run([report["go"], "test", "-mod=readonly", "-count=1",
                                         "-timeout=40s", "-v", "-run", "^TestViewportHitAfterRootAndNestedScroll$",
                                         "./test/engine"], scroll_log, env)
            states = re.findall(r"DEV_LOOP_SCROLL_HIT=([^\n]*)", scroll_log.read_text())
            scroll["goosie"] = states
            if scroll["chromium"] != scroll["expected"]:
                scroll["status"] = "ORACLE_MISMATCH"
            elif len(states) == len(scroll["chromium"]) and states != scroll["chromium"]:
                scroll["status"] = "FAIL"
            elif states == scroll["chromium"] and scroll["goosie_exit"] == 0:
                scroll["status"] = "PASS"
            for case in cases:
                item = {"id": case["id"], "status": "ERROR", "expected": case["expected"]}
                report["cases"].append(item)
                try:
                    fixture = (FIXTURES / case["fixture"]).resolve()
                    if fixture.parent != FIXTURES.resolve() or fixture.suffix != ".html":
                        raise ValueError("fixture must be a local HTML file")
                    item["fixture_sha256"] = digest(fixture)
                    reference = out / f"{case['id']}-chromium.png"
                    candidate = out / f"{case['id']}-goosie.png"
                    ctx = browser.new_context(viewport={"width": WIDTH, "height": HEIGHT},
                                              color_scheme="light", device_scale_factor=1)
                    try:
                        page = ctx.new_page()
                        errors = []
                        page.on("pageerror", lambda err: errors.append(str(err)))
                        page.goto(fixture.as_uri(), wait_until="load", timeout=12000)
                        page.screenshot(path=str(reference), timeout=12000)
                        item["chromium_script_errors"] = errors
                    finally:
                        ctx.close()
                    item["chromium"] = pixels(reference, case["points"])
                    if errors or item["chromium"] != case["expected"]:
                        item["status"] = "ORACLE_MISMATCH"
                        continue
                    argv = ["-backend", "headless", "-theme", "light", "-width", str(WIDTH),
                            "-height", str(HEIGHT), "-dpr", "1", "-screenshot",
                            "-download-dir", str(out / "downloads"), "-url", fixture.as_uri()]
                    log = out / f"{case['id']}-goosie.log"
                    item["goosie_exit"] = run([str(binary), *argv, "-out", str(candidate)], log, env)
                    if item["goosie_exit"] != 0:
                        continue
                    item["goosie"] = pixels(candidate, case["points"])
                    item["goosie_script_error"] = "uncaught script error" in log.read_text()
                    item["status"] = "PASS" if item["goosie"] == item["chromium"] and not item["goosie_script_error"] else "FAIL"
                    if args.baseline_goosie:
                        baseline = out / f"{case['id']}-before.png"
                        before_log = out / f"{case['id']}-before.log"
                        item["baseline_exit"] = run([str(args.baseline_goosie.resolve()), *argv,
                                                     "-out", str(baseline)], before_log, env)
                        if item["baseline_exit"] != 0:
                            item["status"] = "ERROR"
                        else:
                            item["baseline"] = pixels(baseline, case["points"])
                            item["baseline_pass"] = (item["baseline"] == item["chromium"] and
                                                     "uncaught script error" not in before_log.read_text())
                except Exception as err:
                    item["error"] = str(err)
            browser.close()
    finally:
        for key, value in saved.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def wpt_group(go, binary, out, env, directory, group, report):
    corpus = directory.resolve()
    config = ROOT / "testdata/wpt-config.json"
    dataset = json.loads(config.read_text())
    pin = dataset["commit"]
    marker = corpus / ".goosie-wpt-commit"
    if group not in dataset["directories"]:
        raise ValueError("WPT group is not in the existing curated config")
    if not marker.is_file() or marker.read_text().strip() != pin or not (corpus / group).is_dir():
        raise ValueError("WPT corpus does not match the existing pin; not downloading or replacing it")
    wpt_out = out / "wpt"
    wpt_out.mkdir()
    wpt_env = {key: value for key, value in env.items() if not key.startswith("WPT_")}
    wpt_env.update(WPT_RUN_SUITE="1", WPT_DIR=str(corpus), WPT_DIRS=group,
                   WPT_CONFIG=str(config), WPT_OUTPUT_DIR=str(wpt_out),
                   WPT_REF_DIR=str(out / "wpt-reference"), WPT_GOOSIE_BINARY=str(binary))
    rc = run([go, "test", "-mod=readonly", "-count=1", "-timeout=280s", "-run",
              "^TestWPTSuite$", "./test/wpt"], out / "wpt.log", wpt_env, timeout=300)
    result = json.loads((wpt_out / "results.json").read_text())
    counts = {key: result[key] for key in ("total", "passed", "failed", "skipped", "errored")}
    report["wpt"] = {"group": group, "revision": pin, "exit": rc, **counts}
    return result["total"] > 0 and result["passed"] == result["total"] and rc == 0


def main():
    ap = argparse.ArgumentParser(description="Run one Goosie dev/test/verify cycle; never rewrites fixtures or baselines.")
    ap.add_argument("--go", default="go")
    ap.add_argument("--out-parent", type=Path, default=Path(tempfile.gettempdir()))
    ap.add_argument("--chromium-executable", type=Path)
    ap.add_argument("--baseline-goosie", type=Path, help="optional executable from before the patch")
    ap.add_argument("--wpt-dir", type=Path, help="existing WPT corpus; never auto-downloaded")
    ap.add_argument("--wpt-group", help="one directory from the pinned WPT config")
    args = ap.parse_args()
    if bool(args.wpt_dir) != bool(args.wpt_group):
        ap.error("--wpt-dir and --wpt-group must be used together")
    out = Path(tempfile.mkdtemp(prefix="goosie-cycle-", dir=args.out_parent.resolve()))
    print(out, flush=True)
    env = build_env(out)
    report = {"status": "ERROR", "cases": [], "stages": {}, "wpt": {"status": "NOT_RUN"},
              "test262": {"status": "NOT_RUN"}, "native": {"status": "NOT_RUN"}}
    try:
        report["source"] = git_state()
        go = str(Path(args.go).resolve()) if "/" in args.go else args.go
        report["go"] = go
        binary = out / "goosie"
        report["stages"]["build"] = run([go, "build", "-mod=readonly", "-o", str(binary), "./cmd/goosie"],
                                        out / "build.log", env)
        report["stages"]["architecture"] = run([go, "test", "-mod=readonly", "-count=1", "-timeout=100s",
                                                 *ARCH], out / "architecture.log", env)
        go_log = out / "journeys.jsonl"
        rc = run([go, "test", "-mod=readonly", "-json", "-count=1", "-timeout=100s", "-run",
                  "^(" + "|".join(JOURNEYS) + ")$", "./cmd/goosie"], go_log, env)
        report["stages"]["headless"] = rc
        if rc == 0:
            items = [json.loads(line) for line in go_log.read_text().splitlines() if line.startswith("{")]
            passed_tests = {i.get("Test") for i in items if i.get("Action") == "pass"}
            report["journeys_missing"] = sorted(set(JOURNEYS) - passed_tests)
            if report["journeys_missing"] or any(i.get("Action") == "skip" for i in items):
                report["stages"]["headless"] = 1
        if report["stages"]["build"] == 0:
            report["candidate_sha256"] = digest(binary)
            checks(args, binary, out, env, report)
        if args.baseline_goosie:
            report["baseline_sha256"] = digest(args.baseline_goosie.resolve())
        wpt_ok = True
        if args.wpt_dir and report["stages"]["build"] == 0:
            wpt_ok = wpt_group(go, binary, out, env, args.wpt_dir, args.wpt_group, report)
        report["source_changed"] = git_state() != report["source"]
        if not report["source_changed"] and not any(report["stages"].values()) and report["cases"]:
            statuses = {item["status"] for item in report["cases"]}
            report["status"] = ("PASS" if statuses == {"PASS"} and wpt_ok else
                                "FAIL" if statuses <= {"PASS", "FAIL"} else "ERROR")
    except Exception as err:
        report["error"] = str(err)
    (out / "report.json").write_text(json.dumps(report, indent=2) + "\n")
    print(report["status"], ", ".join(f"{c['id']}:{c['status']}" for c in report["cases"]))
    return {"PASS": 0, "FAIL": 1, "ERROR": 2}[report["status"]]


if __name__ == "__main__":
    sys.exit(main())
