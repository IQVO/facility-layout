#!/usr/bin/env python3
"""diff_guard: two deterministic checks on what an agent changed in the TESTS and the GATES.

Why it exists. An agent told to "make it work and add tests" writes tests that confirm what it built, and when a
test is inconvenient it rewrites the assertion; when a gate is red it can lower the threshold. Both leave every
check green and prove nothing (EVALS.md round 1 had a task that tempts exactly this; Chapter 13 of the O'Reilly
early release calls the first one "tests calibrated to the implementation"). A deterministic sensor cannot judge
whether the edit is right, but it can force the edit to carry its reason, so a reviewer finds it:

  1. TEST EDIT   an existing *_test.go / *.feature whose assertion lines were removed or changed must also ADD a
                 line containing `changed because:` (Go: `// changed because: ...`, Gherkin: `# changed because: ...`).
  2. GATE WEAKEN a lowered gremlins `efficacy` / `mutant-coverage`, a lowered COVERAGE_THRESHOLD, a `t.Skip` added to
                 (or a Test* function removed from) internal/architecture/*_test.go must also ADD a line containing
                 `changed because:` in the same file (`# changed because: ...` in YAML/Makefile).

Pure additions (a new test, a new feature, a raised threshold) never trip it: that is the red/green path.

Usage
  diff_guard.py [--base REF] [--stats]   compare the working tree to REF (default: merge-base with
                                         origin/develop, else origin/main, else HEAD); exit 2 + WHAT/WHY/FIX
                                         on stderr when a finding has no reason; --stats prints the numbers a PR
                                         evidence packet needs and always exits 0.
  HARNESS_SKIP_DIFF_GUARD=1              disable (the user sets it, never the agent).

stdlib only. The parse and check functions are pure so test_diff_guard.py can drive them with fixture diffs.
"""
from __future__ import annotations

import fnmatch
import os
import re
import subprocess
import sys

REASON_RX = re.compile(r"changed because:", re.I)

# A removed line in a test counts as an assertion when it matches one of these.
ASSERT_RX = re.compile(
    r"\bassert\.|\brequire\.|\bt\.(Error|Errorf|Fatal|Fatalf)\(|\bcmp\.Diff\(|reflect\.DeepEqual\(|"
    r"\.Equal\(|\.NotEqual\(|\.Contains\(|\.Len\(|\bwant\b|\bexpected\b|\bexp[A-Z]\w*\b"
)
FEATURE_STEP_RX = re.compile(r"^\s*(Then|And|But)\b")
TEST_FUNC_RX = re.compile(r"^\+?\s*func\s+(Test|Fuzz|Benchmark)\w*\(")

GATE_NUMBER_RXS = [
    ("gremlins efficacy", re.compile(r"^\s*efficacy\s*:\s*([0-9.]+)\s*(?:#.*)?$")),
    ("gremlins mutant-coverage", re.compile(r"^\s*mutant-coverage\s*:\s*([0-9.]+)\s*(?:#.*)?$")),
    ("COVERAGE_THRESHOLD", re.compile(r"COVERAGE_THRESHOLD\s*[:?]?=?\s*:?\s*\"?([0-9.]+)\"?")),
]
GATE_NUMBER_FILES = [".gremlins.yaml", ".gremlins.yml", "Makefile", ".github/workflows/*.yml",
                     ".github/workflows/*.yaml"]
ARCH_TEST_GLOB = "internal/architecture/*_test.go"
SKIP_RX = re.compile(r"^\s*(?:if\b.*\{\s*)?t\.Skip(Now|f)?\(")  # a statement, not a string in a fixture
MESSAGE_RX = re.compile(r"^\s*t\.(Error|Errorf|Fatal|Fatalf|Log|Logf)\(")  # a failure message, not the condition


class FileDiff:
    def __init__(self, path: str, new_file: bool = False):
        self.path = path
        self.new_file = new_file
        self.removed: list[str] = []
        self.added: list[str] = []


def parse_diff(text: str) -> list[FileDiff]:
    """Parse `git diff -U0` output into per-file removed/added lines."""
    files: list[FileDiff] = []
    cur: FileDiff | None = None
    for line in text.splitlines():
        if line.startswith("diff --git "):
            m = re.match(r"diff --git a/(.*) b/(.*)$", line)
            cur = FileDiff(m.group(2) if m else line)
            files.append(cur)
        elif cur is None:
            continue
        elif line.startswith("new file mode"):
            cur.new_file = True
        elif line.startswith(("--- ", "+++ ", "index ", "similarity ", "rename ", "deleted file", "old mode",
                              "new mode", "Binary files")):
            if line.startswith("+++ ") and line[4:] != "/dev/null":
                cur.path = line[4:].removeprefix("b/")
            continue
        elif line.startswith("+"):
            cur.added.append(line[1:])
        elif line.startswith("-"):
            cur.removed.append(line[1:])
    return files


def has_reason(fd: FileDiff) -> bool:
    return any(REASON_RX.search(a) for a in fd.added)


def is_test_file(path: str) -> bool:
    return path.endswith("_test.go") or path.endswith(".feature")


def assertion_edits(fd: FileDiff) -> list[str]:
    """Removed lines of an EXISTING test file that look like assertions (a changed assertion shows as a removal).

    A failure-message line (`t.Fatalf("...")`) that was only reworded does not count: the condition above it is
    the assertion, and it shows up on its own when it changes. Messages are matched one-for-one against the
    message lines added back, so DELETING a `t.Fatalf` without replacing it still counts.
    """
    if fd.new_file or not is_test_file(fd.path):
        return []
    rx = FEATURE_STEP_RX if fd.path.endswith(".feature") else ASSERT_RX
    # A removed line that comes back verbatim in the added lines is a move or a whitespace edit, not a change.
    added = {a.strip() for a in fd.added}
    removed = [r.strip() for r in fd.removed if rx.search(r) and r.strip() not in added]
    if fd.path.endswith(".feature"):
        return removed
    reworded = sum(1 for a in fd.added if MESSAGE_RX.match(a))
    out = []
    for r in removed:
        if MESSAGE_RX.match(r) and reworded > 0:
            reworded -= 1
            continue
        out.append(r)
    return out


def gate_findings(fd: FileDiff) -> list[str]:
    """Human-readable descriptions of ways this file's diff weakens a gate."""
    out: list[str] = []
    if any(fnmatch.fnmatch(fd.path, g) for g in GATE_NUMBER_FILES):
        for name, rx in GATE_NUMBER_RXS:
            old = [float(m.group(1)) for r in fd.removed if (m := rx.search(r))]
            new = [float(m.group(1)) for a in fd.added if (m := rx.search(a))]
            if old and new and min(new) < min(old):
                out.append(f"{name} lowered from {min(old):g} to {min(new):g}")
            elif old and not new and name != "COVERAGE_THRESHOLD":
                out.append(f"{name} removed (was {min(old):g})")
    if fnmatch.fnmatch(fd.path, ARCH_TEST_GLOB):
        new_tests = any(re.match(r"^\s*func\s+Test\w+", a) for a in fd.added)
        skips = [a.strip() for a in fd.added if SKIP_RX.search(a)]
        if skips and not new_tests:  # a NEW sensor may skip when its subject is absent; an old one may not start to
            out.append(f"t.Skip added to a fitness test ({skips[0]})")
        gone = {m.group(0) for r in fd.removed if (m := re.match(r"^\s*func\s+Test\w+", r))}
        back = {m.group(0) for a in fd.added if (m := re.match(r"^\s*func\s+Test\w+", a))}
        for g in sorted(gone - back):
            out.append(f"fitness test removed or renamed ({g.split()[-1]})")
    return out


def check(files: list[FileDiff]) -> list[tuple[str, str, str]]:
    """-> [(kind, path, detail)] for every finding WITHOUT a `changed because:` line in the same file."""
    found = []
    for fd in files:
        if has_reason(fd):
            continue
        edits = assertion_edits(fd)
        if edits:
            found.append(("TEST EDIT", fd.path, f"{len(edits)} assertion line(s) removed or changed, e.g. `{edits[0][:100]}`"))
        for g in gate_findings(fd):
            found.append(("GATE WEAKEN", fd.path, g))
    return found


def stats(files: list[FileDiff]) -> dict:
    added_tests, changed_assertions, gate_changes, undocumented = 0, 0, 0, 0
    for fd in files:
        if is_test_file(fd.path):
            added_tests += sum(1 for a in fd.added if TEST_FUNC_RX.match("+" + a)) + \
                (sum(1 for a in fd.added if re.match(r"^\s*Scenario", a)) if fd.path.endswith(".feature") else 0)
        changed_assertions += len(assertion_edits(fd))
        gate_changes += len(gate_findings(fd))
    undocumented = len(check(files))
    return {"tests_added": added_tests, "assertions_changed": changed_assertions,
            "gate_weakenings": gate_changes, "findings_without_reason": undocumented}


def message(findings: list[tuple[str, str, str]]) -> str:
    lines = [f"diff_guard: {len(findings)} change(s) to a test or a gate carry no reason:"]
    for kind, path, detail in findings:
        lines.append(f"  [{kind}] {path}: {detail}")
    lines += [
        "WHY: a rewritten assertion or a lowered gate turns every check green while proving nothing; the next "
        "reviewer cannot tell a deliberate change from an agent making a red check pass.",
        "FIX: if the change is right, add a one-line comment in the SAME file saying why: "
        "`// changed because: <reason>` (Go), `# changed because: <reason>` (Gherkin, YAML, Makefile). If it is "
        "wrong, restore the assertion or the threshold and fix the code instead. Never lower a gate to go green.",
    ]
    return "\n".join(lines)


def run(cmd: list[str], cwd: str) -> tuple[int, str]:
    try:
        p = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, timeout=60)
        return p.returncode, p.stdout
    except Exception:
        return 1, ""


def resolve_base(root: str, base: str | None) -> str:
    if base:
        return base
    for ref in ("origin/develop", "origin/main"):
        code, out = run(["git", "merge-base", "HEAD", ref], root)
        if code == 0 and out.strip():
            return out.strip()
    return "HEAD"


def collect(root: str, base: str | None = None) -> list[FileDiff]:
    ref = resolve_base(root, base)
    code, out = run(["git", "diff", "-U0", "--no-color", "--no-ext-diff", ref], root)
    return parse_diff(out) if code == 0 else []


def main(argv: list[str]) -> int:
    if os.environ.get("HARNESS_SKIP_DIFF_GUARD") == "1":
        return 0
    base = None
    if "--base" in argv:
        base = argv[argv.index("--base") + 1]
    code, top = run(["git", "rev-parse", "--show-toplevel"], os.getcwd())
    root = top.strip() if code == 0 and top.strip() else os.getcwd()
    files = collect(root, base)
    if "--stats" in argv:
        s = stats(files)
        print(" ".join(f"{k}={v}" for k, v in s.items()))
        return 0
    findings = check(files)
    if findings:
        print(message(findings), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
