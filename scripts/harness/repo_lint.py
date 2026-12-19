#!/usr/bin/env python3
"""repo_lint: configuration sensors (harness v3+). Stdlib only, so it runs on any CI runner.

Every check here exists because a real incident reached CI that a cheap static check would have caught
before the PR was opened. Each finding says WHAT is wrong, WHY it matters and the exact FIX, so an agent
can self-correct from the message alone (sensor output is a prompt).

Checks
  R1 workflow-paths   `working-directory` / `cache-dependency-path` in .github/workflows must exist.
                      (incident: a CI job ran in `warehouse-planning/web`, a directory the repo never had)
  R2 workflow-needs   `needs:` must name jobs that exist in the same workflow.
  R3 dependabot       every update directory exists and has the manifest its ecosystem needs; an npm
                      directory must not depend on a path OUTSIDE the repository (`file:../../x`):
                      Dependabot cannot fetch it, so the job fails on every run.
                      (incident: 7 repos, `npm_and_yarn in /web` red weekly)
  R4 owner-drift      no stale GitHub owner in URLs/registry names in .github/, charts/, docusaurus config.
                      (incident: GHCR pushes to a namespace that no longer exists; docs sitemap on a dead host)
  R5 placeholders     no unsubstituted {{TEMPLATE_PLACEHOLDER}} outside *.template files.
  R6 dependabot-cover a repo with go.mod needs a gomod entry for `/`, one with .github/workflows needs github-actions.
                      (incident: warehouse-planning shipped with no dependabot.yml: Go modules and pinned
                      action SHAs were never updated, and nothing reported it)

  R7 workflow-scripts a `run:` step that invokes a repo script (python3|bash|sh scripts/x, ./scripts/x) must run where
                      that file exists: it must exist, and in a job that checks THIS repo out into a subdirectory
                      the step needs `working-directory: <that dir>`.
                      (incident: e2e-tests' scheduled run went red although the scenario passed: the red_issue
                      steps ran from the workspace root, where scripts/harness/red_issue.py does not exist; a
                      manual dispatch never ran those schedule-only steps, so nobody saw it)

  R8 docs-pr          the docs workflow (docs.yml, or any workflow that deploys GitHub Pages) runs on `pull_request`
                      (build only), and its Pages deploy job is gated off pull requests.
                      (incident: docs built only on push to main in 9 repos; a broken sidebar id / link / MDX
                      reached main and was found after the release, ecosystem gaps 2026-10, D25)
  R9 chart-tests-ci   every chart test (`charts/<c>/tests/test_*.py`, `charts/<c>/tests/*.sh`) is run by a workflow:
                      named in a `run:` step (path or glob), through a `make` target a workflow runs, or by another
                      chart test that is.
                      (incident: Service-selector and render tests existed in 5 repos and no CI job ran them, D25)
  R10 configmap-mount every ConfigMap a chart template renders is referenced by a workload in that chart
                      (`envFrom.configMapRef`, `configMapKeyRef`, or a `configMap` volume).
                      (incident: 8 charts rendered `config.*` values into a ConfigMap no Deployment mounted, so
                      every value silently did nothing, ecosystem gaps 2026-10, D14)
  R11 coverage-scope  the coverage package set (`-coverpkg`) is defined ONLY in the Makefile `coverage` target and CI
                      runs it: no workflow `run:` line may pass `-coverpkg` itself, and when the Makefile has a
                      coverage gate some workflow must run `make coverage` (directly or through a target that has
                      it as a prerequisite). In this template repository `ci.yml.template` counts as a workflow.
                      (incident 16d: process-path-management and warehouse-ops-agent measured a different package
                      set in CI than `make coverage`, so the local gate and the PR gate disagreed silently)
  R12 harness-files   the agent harness entry points exist and cannot drift: CLAUDE.md and AGENTS.md both exist and
                      one is a symlink to the other (two regular files drift apart), INCIDENTS.md and HARNESS.md
                      exist, and the real guide carries a `harness-template: v<N>` marker. In this template repository
                      (`.github/workflows/*.template` exists) it checks the template's own files, plus
                      CLAUDE.md.template (the guide scripts/new-service.sh renders into every scaffold).
                      (incident: new-service.sh only TOLD a human to write the guide; 14 scaffolded services never got
                      a CLAUDE.md/AGENTS.md, and INCIDENTS.md, never template-managed, drifted into 8 variants)
  R13 workflow-pins   every `uses:` is pinned to a 40-hex commit (a tag, a branch, `latest` or no ref is a finding),
                      and no `run:` step installs an unversioned tool: `npm install -g <pkg>` / `npx <pkg>` without a
                      version (a bare `npx <pkg>` that the repository's own package.json / package-lock.json provides
                      is a local binary, not an install), `go install|run <module>@latest|<branch>`, `pip install`
                      without `--require-hashes` / `-r`. In this template repository `*.template` workflows count too.
                      (incident 2026-12-02: 39 services ran CI on tag-pinned actions, an unversioned Spectral install and
                      govulncheck@latest, all rendered from this template; nothing failed a repo for it)

  R14 pbt-fuzz        (always on; `--require-pbt` is a no-op) a Go service (go.mod + internal/domain) has at least one native `Fuzz*`
                      test and at least one pgregory.net/rapid property test (`rapid.Check` / `rapid.MakeCheck` /
                      `rapid.T.Repeat`) in its *_test.go files. A vitest app needs fast-check + @fast-check/vitest and a `*.prop.test.ts(x)`;
                      a Python project with tests/ needs tests/test_properties.py using Hypothesis. Every one of them
                      also needs a `prop-fuzz` job in ci.yml and `.github/workflows/fuzz-nightly.yml`. The template
                      repo itself is exempt.
                      (gap 2026-12: ~46 Go services had no property-based or fuzz test at all; only the GS1 scan
                      parser had one. Schemathesis covers the REST contract, not the domain, projectors or decoders)

  R15 ci-gate         (opt-in: only a workflow that defines a `ci-gate` job) the gate `needs` every job that is not a
                      publish job (an `if:` naming refs/heads/main), and every publish job waits for it, directly or
                      through another publish job. A new sensor left out of the gate would be red while the image
                      still publishes.

Usage: repo_lint.py [--root .] [--stale-owners claudioed,other]   exit 0 clean, 1 findings.
Suppress one line with the text `repo-lint: ignore` on it (use sparingly, say why).
"""
import argparse
import fnmatch
import glob
import json
import os
import re
import sys

STALE_OWNERS_DEFAULT = ["claudioed"]
errors = []


def err(rule, path, line, what, why, fix):
    loc = f"{path}:{line}" if line else path
    errors.append(f"error [{rule}] {loc}: {what}\n  WHY: {why}\n  FIX: {fix}")


def read(p):
    try:
        return open(p, encoding="utf-8", errors="replace").read()
    except OSError:
        return ""


def rel(root, p):
    return os.path.relpath(p, root)


def workflows(root):
    out = []
    for p in sorted(glob.glob(os.path.join(root, ".github", "workflows", "*"))):
        if p.endswith((".yml", ".yaml")):
            out.append(p)
    return out


def workflow_sources(root):
    """Every file that defines CI: the real workflows and, in the template repository, the `*.y*ml.template` they
    are rendered from (ci.yml.template IS the CI every new service gets; R11 and R13 read it, so it cannot rot)."""
    return workflows(root) + sorted(glob.glob(os.path.join(root, ".github", "workflows", "*.y*ml.template")))


# ---- minimal, indentation-based workflow reader (no PyYAML) -------------------------------------------
def split_jobs(text):
    """-> {job_id: (first_line_no, [lines])} for the top-level `jobs:` mapping (2-space indented ids)."""
    lines = text.splitlines()
    try:
        start = next(i for i, l in enumerate(lines) if re.match(r"^jobs:\s*$", l))
    except StopIteration:
        return {}
    jobs, cur, buf, first = {}, None, [], 0
    for i in range(start + 1, len(lines)):
        l = lines[i]
        m = re.match(r"^  ([A-Za-z0-9_-]+):\s*$", l)
        if m:
            if cur:
                jobs[cur] = (first, buf)
            cur, buf, first = m.group(1), [], i + 2
            continue
        if re.match(r"^\S", l):  # a new top-level key ends `jobs:`
            break
        if cur is not None:
            buf.append(l)
    if cur:
        jobs[cur] = (first, buf)
    return jobs


def steps_of(buf):
    """Split a job body into step blocks (each starts at `      - `)."""
    steps, cur = [], None
    for i, l in enumerate(buf):
        if re.match(r"^      - ", l):
            cur = [i, [l]]
            steps.append(cur)
        elif cur is not None:
            cur[1].append(l)
    return steps


def val(line):
    v = line.split(":", 1)[1].strip()
    v = re.sub(r"\s+#.*$", "", v).strip().strip("\"'")
    return v


SCRIPT_RX = re.compile(
    r"""(?:^|[\s;&|(`"'])(?:(?:python3?|bash|sh)\s+|\./)((?:scripts|tools|hack|ci|\.github/scripts)/[A-Za-z0-9_./-]+\.(?:py|sh|js|mjs))""")


def checkout_paths(buf):
    """-> ({paths THIS repo is checked out to}, {paths OTHER repos are checked out to}) in one job."""
    self_paths, ext_paths = set(), set()
    for _, blk in steps_of(buf):
        body = "\n".join(blk)
        if "uses: actions/checkout" in body:
            p = re.search(r"^\s+path:\s*(\S+)", body, re.M)
            has_repo = re.search(r"^\s+repository:\s*\S+", body, re.M)
            if p:
                (ext_paths if has_repo else self_paths).add(p.group(1).strip("\"'"))
    return self_paths, ext_paths


def job_wd(buf):
    jm = re.search(r"^    defaults:\s*\n(?:\s+.*\n)*?\s+working-directory:\s*(\S+)", "\n".join(buf) + "\n", re.M)
    return jm.group(1).strip("\"'") if jm else ""


def step_wd(blk, jwd):
    """The step's own `working-directory`, else the job's `defaults.run.working-directory` ('' = workspace root)."""
    sm = re.search(r"^\s+working-directory:\s*(\S+)", "\n".join(blk), re.M)
    return (sm.group(1) if sm else jwd).strip("\"'") if (sm or jwd) else ""


def check_scripts(root, rp, jid, first, buf, self_paths, ext_paths):
    """R7: repo scripts invoked from `run:` steps must resolve from the directory the step runs in."""
    jwd = job_wd(buf)
    for off, blk in steps_of(buf):
        body = "\n".join(blk)
        if "repo-lint: ignore" in body:
            continue
        wd = step_wd(blk, jwd)
        if "${{" in wd or (wd.split("/", 1)[0] in ext_paths and wd):
            continue  # an expression or another repo's checkout: cannot judge statically
        for i, line in enumerate(blk):
            if line.lstrip().startswith(("#", "- name:", "name:")):
                continue
            for m in SCRIPT_RX.finditer(line):
                script = m.group(1)
                if "${{" in script:
                    continue
                lineno = first + off + i
                seg = wd.split("/", 1)[0] if wd else ""
                if self_paths and seg not in self_paths:
                    d = sorted(self_paths)[0]
                    err("R7", rp, lineno,
                        f"job `{jid}` runs `{script}` from the workspace root, but this job checks the repository out into `{d}/`",
                        "the file is at `" + d + "/" + script + "`, so the step dies with `can't open file` / `No such file or "
                        "directory`; on a schedule-only step nobody sees it until the weekly run fails (the scenario can pass "
                        "and the job still goes red)",
                        f"add `working-directory: {d}` to the step (or `defaults.run.working-directory` to the job)")
                    continue
                local = wd.split("/", 1)[1] if (seg in self_paths and "/" in wd) else ("" if seg in self_paths else wd)
                if not os.path.exists(os.path.join(root, local, script)):
                    err("R7", rp, lineno, f"job `{jid}` runs `{script}`, which does not exist in this repository"
                        + (f" (relative to `{local}`)" if local else ""),
                        "the step fails at runtime with `No such file or directory`",
                        "ship the file (managed harness scripts: run tools/migrate_v3.py or sync_managed.py), correct the path, "
                        "or delete the step")


def check_workflow(root, path):
    text = read(path)
    jobs = split_jobs(text)
    rp = rel(root, path)
    for jid, (first, buf) in jobs.items():
        # checkouts of THIS repo into a sub-path make `<path>/...` valid prefixes; other repos are external
        self_paths, ext_paths = checkout_paths(buf)
        for off, l in enumerate(buf):
            if "repo-lint: ignore" in l:
                continue
            m = re.match(r"^\s*(?:- )?(working-directory|cache-dependency-path):\s*(.+)$", l)
            if not m:
                continue
            kind, raw = m.group(1), val(l)
            lineno = first + off
            if not raw or "${{" in raw or "*" in raw:
                continue
            targets = [raw]
            if kind == "cache-dependency-path":
                targets = [raw]
            for t in targets:
                first_seg = t.split("/", 1)[0]
                if first_seg in ext_paths:
                    continue  # lives in another repo's checkout
                local = t
                if first_seg in self_paths:
                    local = t.split("/", 1)[1] if "/" in t else "."
                if not os.path.exists(os.path.join(root, local)):
                    prefix_note = (f" (the job checks this repo out into `{first_seg}/`, so the path inside the repo is `{local}`)"
                                   if first_seg in self_paths else "")
                    err("R1", rp, lineno,
                        f"job `{jid}` {kind} `{t}` does not exist in this repository{prefix_note}",
                        "the job fails at runtime (`No such file or directory` / `unable to cache dependencies`) and, "
                        "if it is not a required check, stays red on develop unnoticed",
                        f"create `{local}`, point {kind} at a path that exists, or delete the job/step if this repo "
                        "does not have that component (a backend context has no web/ or docs/ unless you add it)")
        check_scripts(root, rp, jid, first, buf, self_paths, ext_paths)
        # R2: needs
        need_blob = " ".join(buf)
        for off, l in enumerate(buf):
            m = re.match(r"^    needs:\s*(.*)$", l)
            if not m:
                continue
            names = []
            inline = m.group(1).strip()
            if inline.startswith("["):
                names = [n.strip().strip("\"'") for n in inline.strip("[]").split(",") if n.strip()]
            elif inline:
                names = [inline.strip("\"'")]
            else:
                for l2 in buf[off + 1:]:
                    mm = re.match(r"^      - (\S+)", l2)
                    if mm:
                        names.append(mm.group(1).strip("\"'"))
                    else:
                        break
            for n in names:
                if n and n not in jobs:
                    err("R2", rp, first + off, f"job `{jid}` needs `{n}`, which is not a job in this workflow",
                        "GitHub rejects the whole workflow at parse time, so NO job runs",
                        f"rename the reference to an existing job ({', '.join(sorted(jobs))}) or restore the job")


def check_dependabot(root):
    cfg = next((p for p in (os.path.join(root, ".github", "dependabot.yml"),
                            os.path.join(root, ".github", "dependabot.yaml")) if os.path.isfile(p)), None)
    need = []
    if os.path.isfile(os.path.join(root, "go.mod")):
        need.append(("gomod", "/"))
    if glob.glob(os.path.join(root, ".github", "workflows", "*.y*ml")):
        need.append(("github-actions", "/"))
    if not cfg:
        if need:
            err("R6", ".github/dependabot.yml", 0,
                "no dependabot.yml, so " + " and ".join(e for e, _ in need) + " are never updated",
                "dependency and action-pin drift (and the CVEs that come with it) goes unnoticed until a scanner shouts",
                "add .github/dependabot.yml with weekly entries for: " + ", ".join(f"{e} `{d}`" for e, d in need))
        return
    rp = rel(root, cfg)
    covered = {(m.group(1), m.group(2)) for m in re.finditer(
        r"package-ecosystem:\s*[\"']?([A-Za-z_-]+)[\"']?\s*\n(?:\s*#[^\n]*\n)*\s*directory:\s*[\"']?([^\"'\s#]+)", read(cfg))}
    for eco, d in need:
        if (eco, d) not in covered:
            err("R6", rp, 0, f"no `{eco}` entry for `{d}`",
                f"{eco} dependencies of this repo are never updated by Dependabot",
                f"add a weekly `{eco}` entry with directory `{d}` (copy the block from a sibling repo's dependabot.yml)")
    text = read(cfg)
    blocks = re.split(r"(?m)^(?=\s*-\s*package-ecosystem:)", text)
    base_line = 1
    for blk in blocks:
        m = re.search(r"package-ecosystem:\s*[\"']?([A-Za-z_-]+)", blk)
        d = re.search(r"^\s*directory:\s*[\"']?([^\"'\s#]+)", blk, re.M)
        n_before = text[:text.find(blk)].count("\n") + 1 if blk and text.find(blk) >= 0 else base_line
        if not m or not d or "repo-lint: ignore" in blk:
            continue
        eco, directory = m.group(1), d.group(1)
        abs_dir = os.path.normpath(os.path.join(root, directory.lstrip("/")))
        if not os.path.isdir(abs_dir):
            err("R3", rp, n_before, f"{eco} entry points at directory `{directory}` that does not exist",
                "Dependabot reports an error for this entry on every run",
                f"fix the directory or delete the `{eco}` entry for `{directory}`")
            continue
        manifest = {"npm": "package.json", "gomod": "go.mod", "pip": "requirements.txt", "docker": "Dockerfile",
                    "terraform": None, "github-actions": None}.get(eco)
        if eco == "npm":
            pj = os.path.join(abs_dir, "package.json")
            if not os.path.isfile(pj):
                err("R3", rp, n_before, f"npm entry `{directory}` has no package.json",
                    "nothing to update; the job fails", "remove the entry or add the manifest")
                continue
            try:
                data = json.loads(read(pj))
            except ValueError:
                continue
            for sect in ("dependencies", "devDependencies", "optionalDependencies", "peerDependencies"):
                for name, spec in (data.get(sect) or {}).items():
                    if isinstance(spec, str) and spec.startswith(("file:", "link:")):
                        target = os.path.normpath(os.path.join(abs_dir, spec.split(":", 1)[1]))
                        if os.path.relpath(target, root).startswith(".."):
                            err("R3", rp, n_before,
                                f"npm entry `{directory}` depends on `{name}` via `{spec}`, a path OUTSIDE this repository",
                                "Dependabot cannot fetch path dependencies outside the repo "
                                "(\"path based dependencies could not be retrieved\"); the update job fails on every run",
                                f"delete the npm entry for `{directory}` (security alerts for it still arrive from the "
                                "dependency graph and are fixed with scoped npm `overrides`), or vendor the dependency "
                                "inside the repo")
        elif manifest and not os.path.isfile(os.path.join(abs_dir, manifest)):
            err("R3", rp, n_before, f"{eco} entry `{directory}` has no {manifest}",
                "nothing to update; the job fails", "remove the entry or add the manifest")


def stale_regex(owners):
    o = "|".join(re.escape(x) for x in owners)
    return re.compile(
        rf"(ghcr\.io/(?:{o})\b|github\.com/(?:{o})\b|(?:{o})\.github\.io|raw\.githubusercontent\.com/(?:{o})\b"
        rf"|repository:\s*(?:{o})/|organizationName:\s*[\"']?(?:{o})\b|oci://[^\s]*(?:{o})\b|\b(?:{o})/[a-z0-9-]+[:@])")


def scan_files(root, patterns):
    seen = set()
    for pat in patterns:
        for p in glob.glob(os.path.join(root, pat), recursive=True):
            if os.path.isfile(p) and p not in seen:
                seen.add(p)
                yield p


def check_owner_drift(root, owners):
    rx = stale_regex(owners)
    pats = [".github/**/*.yml", ".github/**/*.yaml", ".github/**/*.md", "charts/**/*", "docs/docusaurus.config.*",
            "Dockerfile", "Makefile", "terraform/**/*.tf", "terraform/**/*.tftpl", "helm-values/**/*"]
    for p in scan_files(root, pats):
        if p.endswith(("CODEOWNERS", ".template")) or "/node_modules/" in p:
            continue
        for i, l in enumerate(read(p).splitlines(), 1):
            if "repo-lint: ignore" in l:
                continue
            m = rx.search(l)
            if m:
                err("R4", rel(root, p), i, f"stale GitHub owner in `{m.group(0)}`",
                    "the repositories moved to the IQVO organisation: image pushes, chart URLs and docs URLs that "
                    "still name the old owner fail (`installation does not exist`) or point at a host that no longer serves them",
                    "replace the owner with IQVO (registry names lower-case: ghcr.io/iqvo/...)")


def check_placeholders(root):
    if is_template_repo(root):
        return  # the template repository itself ships placeholders by design
    rx = re.compile(r"(?<!\$)\{\{[A-Z][A-Z0-9_]{2,}\}\}")
    pats = [".github/**/*.yml", ".github/**/*.yaml", "Makefile", "Dockerfile", "charts/**/*", "docs/docusaurus.config.*",
            "lefthook.yml", ".golangci.yml", ".gremlins.yaml"]
    for p in scan_files(root, pats):
        if p.endswith(".template") or "/node_modules/" in p:
            continue
        for i, l in enumerate(read(p).splitlines(), 1):
            if "repo-lint: ignore" in l:
                continue
            m = rx.search(l)
            if m:
                err("R5", rel(root, p), i, f"unsubstituted template placeholder `{m.group(0)}`",
                    "the scaffold step that fills placeholders did not run for this file; builds and paths are wrong",
                    "replace it with the real value (see scripts/new-service.sh in warehouse-harness-template)")


# ---- R8: docs built on pull requests --------------------------------------------------------------------
def triggers(text):
    """-> the text of the workflow's top-level `on:` block (inline value or indented mapping)."""
    lines = text.splitlines()
    for i, l in enumerate(lines):
        m = re.match(r"""^(?:on|"on"|'on'|true):\s*(.*)$""", l)
        if not m:
            continue
        block = [m.group(1)]
        for l2 in lines[i + 1:]:
            if re.match(r"^\S", l2):
                break
            block.append(l2)
        return "\n".join(block)
    return ""


def is_docs_workflow(path, text):
    return os.path.basename(path) in ("docs.yml", "docs.yaml") or "actions/deploy-pages" in text


def check_docs_pr(root, path):
    text = read(path)
    if not is_docs_workflow(path, text):
        return
    rp = rel(root, path)
    trig = re.sub(r"#.*", "", triggers(text))
    if not re.search(r"\bpull_request\b(?!_target)", trig):
        err("R8", rp, 0, "the docs workflow does not run on `pull_request`",
            "the site is built only after merge (push to main), so a broken sidebar id, link or MDX page is found "
            "after the release instead of in review",
            "add a build-only `pull_request:` trigger with the same `paths:` as `push:`, and gate the Pages deploy "
            "job with `if: github.event_name != 'pull_request'` (copy inventory-storage's docs.yml)")
        return
    for jid, (first, buf) in split_jobs(text).items():
        body = "\n".join(buf)
        if "actions/deploy-pages" not in body or "repo-lint: ignore" in body:
            continue
        cond = re.search(r"^    if:\s*(.+)$", body, re.M)
        if not cond or not re.search(r"pull_request|refs/heads/|event_name\s*==\s*'(?:push|workflow_dispatch)'",
                                     cond.group(1)):
            err("R8", rp, first, f"job `{jid}` deploys GitHub Pages and also runs on pull requests",
                "a pull request would try to publish the site (the github-pages environment rejects non-default "
                "branches, so every docs PR goes red, or worse, publishes unreviewed content)",
                f"add `if: github.event_name != 'pull_request'` to job `{jid}` (and to the upload-pages-artifact step)")


# ---- R9: chart tests run in CI --------------------------------------------------------------------------
CHART_REF_RX = re.compile(r"""(charts/[^\s"';|&()<>`]*tests/[^\s"';|&()<>`]*)""")


def chart_tests(root):
    out = []
    for p in sorted(glob.glob(os.path.join(root, "charts", "*", "tests", "*"))):
        n = os.path.basename(p)
        if not os.path.isfile(p) or not (n.endswith(".sh") or (n.startswith("test_") and n.endswith(".py"))):
            continue
        if "repo-lint: ignore" in "\n".join(read(p).splitlines()[:5]):
            continue
        out.append(rel(root, p))
    return out


def uncommented(text):
    return "\n".join(l for l in text.splitlines() if not l.lstrip().startswith("#"))


def make_recipes(root):
    """-> {target: (prerequisites, recipe text)} from the top-level Makefile (simple rules only)."""
    rules, cur = {}, None
    for l in read(os.path.join(root, "Makefile")).splitlines():
        m = re.match(r"^([A-Za-z0-9_.-]+(?:\s+[A-Za-z0-9_.-]+)*)\s*:(?!=)\s*([^#;]*)", l)
        if m and not l.startswith("\t"):
            names = m.group(1).split()
            for n in names:
                rules.setdefault(n, [[], []])[0].extend(m.group(2).split())
            cur = names
            continue
        if l.startswith("\t") and cur:
            for n in cur:
                rules[n][1].append(l)
        elif l.strip() and not l.startswith("\t"):
            cur = None
    return {k: (v[0], "\n".join(v[1])) for k, v in rules.items()}


def make_targets_run_by(ci_text, recipes):
    """-> [target] for every make target a workflow runs (and their prerequisites, transitively), in visit order."""
    todo = []
    for m in re.finditer(r"\bmake[ \t]+((?:-[A-Za-z][ \t]+\S+[ \t]+|[A-Za-z0-9_.-]+[ \t]*)+)", ci_text):
        todo += [t for t in m.group(1).split() if not t.startswith("-") and "=" not in t]
    seen, out = set(), []
    while todo:
        t = todo.pop()
        if t in seen or t not in recipes:
            continue
        seen.add(t)
        todo += recipes[t][0]
        out.append(t)
    return out


def make_text_run_by(ci_text, recipes):
    """Recipe text of every make target a workflow runs (and their prerequisites, transitively)."""
    return "\n".join(recipes[t][1] for t in make_targets_run_by(ci_text, recipes))


def covered_by(text, test, root):
    if test in text:
        return True
    for ref in CHART_REF_RX.findall(text):
        if "${{" not in ref and fnmatch.fnmatch(test, ref):
            return True
    return False


def check_chart_tests(root):
    tests = chart_tests(root)
    if not tests:
        return
    ci_text = "\n".join(uncommented(read(w)) for w in workflows(root))
    reach = ci_text + "\n" + make_text_run_by(ci_text, make_recipes(root))
    run = {t for t in tests if covered_by(reach, t, root)}
    changed = True
    while changed:  # a test run by an already-covered test (render_test.sh -> render-assertions.sh) is covered
        changed = False
        for t in tests:
            if t in run:
                continue
            for r in list(run):
                body = uncommented(read(os.path.join(root, r)))
                if t in body or re.search(r"(?<![A-Za-z0-9_.-])" + re.escape(os.path.basename(t)) + r"\b", body):
                    run.add(t)
                    changed = True
                    break
    for t in tests:
        if t not in run:
            err("R9", t, 0, "chart test is not run by any workflow",
                "a chart test that CI never runs proves nothing: a broken Service selector or an unmounted ConfigMap "
                "is found after the release (or in the cluster) instead of in review",
                "run it in a `chart-tests` job on every push and PR (copy facility-layout's or inventory-storage's "
                "`chart-tests` job; install PyYAML hash-pinned with `pip install --require-hashes -r "
                ".github/requirements/chart-tests.txt` so a selector test cannot pass by printing SKIP), or put "
                "`repo-lint: ignore <why>` in the first lines of the test if it needs something CI cannot provide")


# ---- R10: chart ConfigMaps are mounted ------------------------------------------------------------------
WORKLOAD_RX = re.compile(r"^kind:\s*(Deployment|StatefulSet|DaemonSet|Job|CronJob)\b", re.M)
CM_REF_RX = re.compile(
    r"(?<![A-Za-z])(?:configMapRef|configMapKeyRef|configMap):[ \t]*"
    r"(?:\{[ \t]*name:[ \t]*(.+?)[ \t]*\}[ \t]*$|\n(?:[ \t]*(?!name:)\S.*\n){0,3}?[ \t]*name:[ \t]*(.+))", re.M)


def yaml_docs(text):
    return re.split(r"(?m)^---\s*$", text)


def norm(expr):
    e = expr.strip().strip("\"'")
    e = re.sub(r"\{\{-?\s*", "{{ ", e)
    e = re.sub(r"\s*-?\}\}", " }}", e)
    return re.sub(r"\s+", " ", e)


def configmaps(root, tpl):
    """-> [(chart-relative path, line, name expression)] for every ConfigMap document in one template."""
    text = read(tpl)
    out, offset = [], 0
    for doc in yaml_docs(text):
        km = re.search(r"^kind:\s*ConfigMap\b.*$", doc, re.M)
        if km and "repo-lint: ignore" not in km.group(0):
            nm = re.search(r"^metadata:\s*\n(?:[ \t]+.*\n)*?  name:\s*(.+)$", doc, re.M)
            if nm:
                line = offset + doc[:km.start()].count("\n") + 1
                out.append((rel(root, tpl), line, norm(nm.group(1))))
        offset += doc.count("\n") + 1
    return out


def cm_referenced(name, refs):
    """A reference matches the same literal name, or the same include helper with the same literal suffix
    (`{{ include "x.fullname" . }}-path-catalogue` == `printf "%s-path-catalogue" (include "x.fullname" .)`)."""
    if name in refs:
        return True
    m = re.match(r'^\{\{ include "([^"]+)" \S+ \}\}(.*)$', name)
    if not m:
        return False
    helper, suffix = m.group(1), m.group(2)
    if not suffix:
        return False  # the bare fullname must be referenced exactly, or a suffixed reference would satisfy it
    return any(f'"{helper}"' in r and (f"%s{suffix}" in r or r.endswith(suffix)) for r in refs)


def check_configmaps_mounted(root):
    for chart in sorted(glob.glob(os.path.join(root, "charts", "*"))):
        tpls = sorted(glob.glob(os.path.join(chart, "templates", "**", "*.yaml"), recursive=True))
        refs = set()
        for t in tpls:
            for doc in yaml_docs(read(t)):
                if WORKLOAD_RX.search(doc):
                    refs |= {norm(a or b) for a, b in CM_REF_RX.findall(doc)}
        for t in tpls:
            for rp, line, name in configmaps(root, t):
                if not cm_referenced(name, refs):
                    err("R10", rp, line, f"ConfigMap `{name}` is not referenced by any Deployment/workload in this chart",
                        "values rendered into it (`config.*`) never reach a process: the chart looks configurable and "
                        "silently is not",
                        "mount it where the binary reads those keys: `envFrom: [{configMapRef: {name: <same name>}}]` "
                        "on the Deployment (explicit `env:` still wins), or a `configMap` volume for files; delete keys "
                        "no binary reads; add a render test asserting the mount. A ConfigMap consumed outside the chart's "
                        "workloads (e.g. a Grafana sidecar) takes `# repo-lint: ignore <why>` on its `kind:` line")


# ---- R11: the coverage scope has one source of truth (the Makefile) -------------------------------------
COVERPKG_RX = re.compile(r"(?:^|\s)-coverpkg[=\s]")


def coverage_workflows(root):
    """Workflows that define a service's CI (the real ones and, in the template repository, ci.yml.template)."""
    return workflow_sources(root)


def makefile_line(root, target):
    for i, l in enumerate(read(os.path.join(root, "Makefile")).splitlines(), 1):
        if re.match(rf"^(?:[A-Za-z0-9_.-]+\s+)*{re.escape(target)}(?:\s+[A-Za-z0-9_.-]+)*\s*:(?!=)", l):
            return i
    return 0


def check_coverage_scope(root):
    """R11: the Makefile `coverage` target owns the coverage package set; CI runs it instead of copying it."""
    wfs = coverage_workflows(root)
    for w in wfs:
        rp = rel(root, w)
        for i, l in enumerate(read(w).splitlines(), 1):
            if l.lstrip().startswith("#") or "repo-lint: ignore" in l:
                continue
            if COVERPKG_RX.search(l):
                err("R11", rp, i, "a workflow step defines its own coverage package set (`-coverpkg`)",
                    "the Makefile `coverage` target is the single source of the coverage scope; a second copy here "
                    "drifts (incident 16d: CI and `make coverage` measured different package sets, so the local and "
                    "PR gates disagreed without anyone noticing)",
                    "replace the coverage test + gate steps with `run: make coverage` and change the scope or the "
                    "threshold only in the Makefile")
    recipes = make_recipes(root)
    if not wfs or "coverage" not in recipes or "-coverpkg" not in recipes["coverage"][1]:
        return  # no workflow to compare, or no scoped coverage gate to protect
    ci_text = "\n".join(uncommented(read(w)) for w in wfs)
    if "coverage" in make_targets_run_by(ci_text, recipes):
        return
    err("R11", "Makefile", makefile_line(root, "coverage"),
        "the Makefile defines a coverage gate (`coverage` target with `-coverpkg`) but no workflow runs it",
        "the gate then runs only on laptops, or CI re-implements it with its own package set and drifts (incident 16d)",
        "run the gate in CI with a `run: make coverage` step in the unit-test job (or a `make` target that has "
        "`coverage` as a prerequisite)")


# ---- R12: the harness entry points exist, the two guide names are one file, the guide is versioned ---------
MARKER_RX = re.compile(r"harness-template:\s*v\d+\b")
GUIDE_FIX = ("keep ONE real guide: `CLAUDE.md` as a regular file and `ln -s CLAUDE.md AGENTS.md` (git mode 120000; "
             "the reverse direction, CLAUDE.md -> AGENTS.md, is also accepted)")


def is_template_repo(root):
    return bool(glob.glob(os.path.join(root, ".github", "workflows", "*.template")))


def check_harness_files(root):
    """R12: CLAUDE.md + AGENTS.md (one a symlink to the other), INCIDENTS.md, HARNESS.md, a version marker."""
    template = is_template_repo(root)
    for name, why, fix in (
            ("INCIDENTS.md",
             "the incident protocol (fix + guard + fleet rollout + a row) has nowhere to land, and agents cannot read "
             "which failures the sensors were written for",
             "copy the fleet log byte-identical from warehouse-harness-template's INCIDENTS.md (`python3 "
             "tools/migrate_v4.py --repo <this repo>` in the template does it); add new rows THERE first"),
            ("HARNESS.md",
             "nothing tells an agent which sensors this repo runs, at which lifecycle point, and why",
             "start from warehouse-harness-template's HARNESS.md and make every sensor row describe what THIS repo "
             "really runs (its CI job names and Makefile targets)")):
        if not os.path.isfile(os.path.join(root, name)):
            err("R12", name, 0, f"{name} is missing", why, fix)
    claude, agents = os.path.join(root, "CLAUDE.md"), os.path.join(root, "AGENTS.md")
    missing = [n for n, p in (("CLAUDE.md", claude), ("AGENTS.md", agents)) if not os.path.lexists(p)]
    for n in missing:
        other = os.path.join(root, "AGENTS.md" if n == "CLAUDE.md" else "CLAUDE.md")
        if n == "AGENTS.md" and os.path.isfile(other):
            fix = "`ln -s CLAUDE.md AGENTS.md` (git mode 120000)"
        elif n == "CLAUDE.md" and os.path.isfile(other):
            fix = "`git mv AGENTS.md CLAUDE.md && ln -s CLAUDE.md AGENTS.md` (or `ln -s AGENTS.md CLAUDE.md`)"
        else:
            fix = ("write CLAUDE.md (model it on warehouse-harness-template's CLAUDE.md.template or product-master's "
                   "CLAUDE.md: identity, hard rules, commands, where things are written down, `harness-template: v4`), "
                   "then " + GUIDE_FIX)
        err("R12", n, 0, f"{n} is missing",
            f"Claude Code reads CLAUDE.md and Codex/OpenCode read AGENTS.md: a session in a runtime that looks for "
            f"{n} starts with no repo map, no hard rules and no commands (scripts/new-service.sh used to leave the "
            "guide to a human, and 14 services never got one)", fix)
    guide = None
    if not missing:
        c_link, a_link = os.path.islink(claude), os.path.islink(agents)
        if c_link and a_link:
            err("R12", "CLAUDE.md", 0, "CLAUDE.md and AGENTS.md are both symlinks, so there is no real guide file",
                "a symlink pair resolves to nothing (or loops): every runtime starts without a guide",
                GUIDE_FIX)
        elif not c_link and not a_link:
            err("R12", "AGENTS.md", 0, "CLAUDE.md and AGENTS.md are two separate regular files",
                "two copies of the guide drift apart: Claude Code and Codex/OpenCode sessions then follow different "
                "rules in the same repo", "merge any content unique to AGENTS.md into CLAUDE.md, then " + GUIDE_FIX)
        else:
            link, real = (agents, claude) if a_link else (claude, agents)
            if os.path.realpath(link) != os.path.realpath(real) or not os.path.isfile(real):
                err("R12", os.path.basename(link), 0,
                    f"{os.path.basename(link)} is a symlink to `{os.readlink(link)}`, not to {os.path.basename(real)}",
                    "the two runtimes read different (or no) guides", GUIDE_FIX)
            else:
                guide = real
    elif len(missing) == 1:
        present = agents if missing[0] == "CLAUDE.md" else claude
        if os.path.isfile(present):
            guide = present
    if guide and not MARKER_RX.search(read(guide)):
        err("R12", os.path.basename(guide), 0, "the guide has no `harness-template: v<N>` marker",
            "a fleet audit (scripts/harness-audit.py) cannot tell which harness version this repo is on, so a repo "
            "that is behind the template is never noticed",
            "add the line `harness-template: v4` to the guide (`python3 tools/migrate_v4.py --repo <this repo>` in "
            "warehouse-harness-template writes it)")
    if not template:
        return
    tpl = os.path.join(root, "CLAUDE.md.template")
    if not os.path.isfile(tpl):
        err("R12", "CLAUDE.md.template", 0, "the template ships no CLAUDE.md.template",
            "scripts/new-service.sh renders every new service's CLAUDE.md (and its AGENTS.md symlink) from it; without "
            "it a scaffold starts with no guide, which is how 14 services ended up without one",
            "restore CLAUDE.md.template (git log --follow CLAUDE.md.template) and keep scripts/scaffold-selftest.sh green")
    elif not MARKER_RX.search(read(tpl)):
        err("R12", "CLAUDE.md.template", 0, "CLAUDE.md.template has no `harness-template: v<N>` marker",
            "every scaffold would start unversioned and invisible to the fleet audit",
            "add the line `harness-template: v4` to CLAUDE.md.template")


# ---- R13: every CI dependency is pinned (actions by commit SHA, tools by version or hash) --------------
SHA_PIN_RX = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*(?:/[^\s@]+)?@[0-9a-fA-F]{40}$")
NPM_GLOBAL_RX = re.compile(r"\bnpm\s+(?:install|i)\b([^;&|]*)")
NPX_RX = re.compile(r"\bnpx\s+([^;&|]+)")
GO_TOOL_RX = re.compile(r"\bgo\s+(?:install|run)\s+(\S+)")
PIP_RX = re.compile(r"\bpip3?\s+install\b")
HASH_PIP_RX = re.compile(r"(?:^|\s)(?:--require-hashes|--hash|-r|--requirement)(?![A-Za-z])")
GO_VERSION_RX = re.compile(r"v\d+\.\d+")
NPM_VALUE_FLAGS = ("--prefix", "--registry", "--cache", "-C")   # npm flags whose argument is not a package
UNPINDED_VERSIONS = ("latest", "*", "x", "next")
WHY_ACTIONS = ("a tag or a branch is a moving pointer: whoever can push to the action's repository can point it at "
               "any commit, and every workflow that names it runs that code on its next run with the job's token "
               "(CVE-2025-30066, March 2025: the tj-actions/changed-files tags were moved to a commit that printed "
               "the runner's secrets into the log; only SHA-pinned workflows were untouched)")
WHY_TOOLS = ("the registry serves whatever `latest` points to at run time, so a hijacked or compromised publish runs "
             "in CI with the workflow's token, and nothing in the repository records what ran (no lockfile, no hash, "
             "nothing to review)")
_LOCAL_NPM = {}


def run_code(lines):
    """-> [(line_no, shell)] for the shell of every `run:` step in `lines`: an inline value, or the lines of its
    block scalar with backslash continuations joined into one logical line. YAML keys and comment lines never count
    as shell (a comment that merely mentions `npm install -g x` is not an install), and a block whose `run:` line
    carries `repo-lint: ignore` is skipped as a whole."""
    out, key_col, ignored, acc = [], None, False, []

    def flush():
        if acc:
            out.append((acc[0][0], " ".join(part for _, part in acc)))
            del acc[:]

    for i, l in enumerate(lines, 1):
        s = l.strip()
        m = re.match(r"^(\s*)(- )?run:\s*(.*)$", l)
        if m:
            flush()
            inline = m.group(3).strip()
            if re.fullmatch(r"[|>][-+]?(?:\s+#.*)?", inline):   # the shell is the indented block below
                key_col = len(m.group(1)) + len(m.group(2) or "")
                ignored = "repo-lint: ignore" in l
            elif inline and not inline.startswith("#"):          # a `defaults.run:` mapping key has no value
                key_col, ignored = None, False
                acc.append((i, re.sub(r"\s#.*$", "", inline)))
                flush()
            continue
        if not s:
            continue   # a blank line does not end a block scalar
        if key_col is None or len(l) - len(l.lstrip()) <= key_col:
            flush()
            key_col = None
            continue
        if ignored or s.startswith("#"):
            continue
        cont = s.endswith("\\")
        acc.append((i, s[:-1].rstrip() if cont else re.sub(r"\s#.*$", "", s)))
        if not cont:
            flush()
    flush()
    return out


def npm_split(spec):
    """-> (package, version or ''): '@scope/name@1.2.3' -> ('@scope/name', '1.2.3'), 'pkg' -> ('pkg', '')."""
    if spec.startswith("@"):
        scope, _, rest = spec.partition("/")
        name, _, ver = rest.partition("@")
        return f"{scope}/{name}", ver
    name, _, ver = spec.partition("@")
    return name, ver


def npm_specs(tokens):
    """The package arguments of an npm command: flags, and the value of the flags that take one, are not packages."""
    specs, takes_value = [], False
    for t in tokens:
        if takes_value:
            takes_value = False
        elif t in NPM_VALUE_FLAGS:
            takes_value = True
        elif not t.startswith("-") and "${{" not in t and not t.startswith(("/", ".", "file:")):
            specs.append(t)
    return specs


def npx_specs(tokens):
    """The packages an npx command would fetch: the `--package=<x>` / `-p <x>` values, else the first non-flag
    argument (the command IS the package); everything after it is that command's own arguments."""
    specs, takes_value = [], False
    for t in tokens:
        if takes_value:
            specs.append(t)
            takes_value = False
        elif t == "--":
            break
        elif t.startswith("--package="):
            specs.append(t[len("--package="):])
        elif t.startswith("-p="):
            specs.append(t[3:])
        elif t in ("--package", "-p"):
            takes_value = True
        elif not t.startswith("-"):
            if not specs:
                specs.append(t)
            break
    return specs


def local_npm_packages(root):
    """Package names and binary names this repository's own manifests and lockfiles provide (a lockfile entry's
    `bin`: `typescript` provides `tsc`): a bare `npx <pkg>` for one of them runs the locked local binary instead of
    fetching the package."""
    if root not in _LOCAL_NPM:
        names = set()
        for dp, dns, fns in os.walk(root):
            dns[:] = [d for d in dns if d not in ("node_modules", ".git")]
            for fn in fns:
                if fn not in ("package.json", "package-lock.json"):
                    continue
                try:
                    data = json.loads(read(os.path.join(dp, fn)))
                except ValueError:
                    continue
                if not isinstance(data, dict):
                    continue
                if fn == "package.json":
                    for sect in ("dependencies", "devDependencies", "optionalDependencies", "peerDependencies"):
                        names |= set(data.get(sect) or {})
                    continue
                locked = data.get("packages")
                if not isinstance(locked, dict):   # lockfile v1: a name -> entry mapping
                    names |= set(data.get("dependencies") or {})
                    continue
                for key, meta in locked.items():
                    names.add(key.rsplit("node_modules/", 1)[-1])
                    bins = meta.get("bin") if isinstance(meta, dict) else None
                    names |= set(bins) if isinstance(bins, dict) else ({bins} if isinstance(bins, str) else set())
        _LOCAL_NPM[root] = names
    return _LOCAL_NPM[root]


def wd_in_repo(root, blk, jwd, self_paths, ext_paths):
    """-> the step's working-directory inside this repository ('' = root), or None when it cannot be judged
    statically: an expression, another repository's checkout, or a directory this repository does not have (a
    frontend created after the scaffold), so whether `npx <pkg>` would find a local binary is unknowable."""
    wd = step_wd(blk, jwd)
    if not wd:
        return ""
    if "${{" in wd or "*" in wd:
        return None
    seg = wd.split("/", 1)[0]
    if seg in ext_paths:
        return None
    local = wd.split("/", 1)[1] if (seg in self_paths and "/" in wd) else ("" if seg in self_paths else wd)
    return local if os.path.isdir(os.path.join(root, local)) else None


def check_shell(root, rp, lineno, shell, judge_local):
    """The `run:` half of R13: no unversioned package-manager install. judge_local: whether a bare `npx <pkg>` can
    be checked against the repository's own manifests (the step runs where the repository is checked out)."""
    if "repo-lint: ignore" in shell:
        return
    for m in NPM_GLOBAL_RX.finditer(shell):
        toks = m.group(1).split()
        if "-g" not in toks and "--global" not in toks:
            continue
        for spec in npm_specs(toks):
            name, ver = npm_split(spec)
            if not ver or ver in UNPINDED_VERSIONS:
                err("R13", rp, lineno, f"`npm install -g {spec}` installs `{name}` without a version", WHY_TOOLS,
                    "install it from a committed lockfile instead (an exact devDependency in `apis/tooling/package.json` "
                    "and `npm ci --prefix apis/tooling`, the `api-lint` job shape), or name the exact version: "
                    f"`npm install -g {name}@<version>`")
    for m in NPX_RX.finditer(shell):
        for spec in npx_specs(m.group(1).split()):
            name, ver = npm_split(spec)
            if ver and ver not in UNPINDED_VERSIONS:
                continue
            if not ver and (not judge_local or name in local_npm_packages(root)):
                continue   # a local binary the repository's own lockfile provides: npx installs nothing
            what = (f"`npx {name}` without a version: `{name}` is in no package.json or package-lock.json of this "
                    f"repository, so npx fetches whatever the registry serves" if not ver else
                    f"`npx {name}@{ver}` runs `{name}` without a fixed version")
            err("R13", rp, lineno, what, WHY_TOOLS,
                f"name the exact version (`npx {name}@<version>`), or make sure the package that provides `{name}` is "
                "declared in the nearest package.json and locked in its package-lock.json (`npm ci` installs it), so "
                "npx runs the local binary")
    for m in GO_TOOL_RX.finditer(shell):
        mod = m.group(1)
        name, _, ref = mod.partition("@")
        if "${{" in mod or not ref:
            continue   # a package path of this module: pinned by go.mod / go.sum
        if not GO_VERSION_RX.match(ref):
            err("R13", rp, lineno, f"`{m.group(0).strip()}` installs `{name}` at `{ref}`, not a release", WHY_TOOLS,
                f"pin the release: `go install {name}@v<major.minor.patch>` (the current release; nothing bumps a "
                "`run:` line automatically, so raise it with the release notes)")
    if PIP_RX.search(shell) and not HASH_PIP_RX.search(shell):
        err("R13", rp, lineno, "`pip install` without hashes or a requirements file", WHY_TOOLS,
            "install hash-pinned: `pip install --require-hashes -r .github/requirements/<name>.txt` with a `--hash=` "
            "on every line (the `chart-tests` job), so a tampered wheel or a swapped release cannot be installed")


def check_pins(root, path):
    """R13: every `uses:` is a 40-hex commit pin, and no `run:` step installs an unversioned tool."""
    text = read(path)
    rp = rel(root, path)
    lines = text.splitlines()
    for i, l in enumerate(lines, 1):
        if l.lstrip().startswith("#") or "repo-lint: ignore" in l:
            continue
        m = re.match(r"^\s*(?:- )?uses:\s*(.+)$", l)
        if not m:
            continue
        ref = re.sub(r"\s+#.*$", "", m.group(1)).strip("\"'")
        if ref.startswith((".", "docker://")) or "${{" in ref or SHA_PIN_RX.match(ref):
            continue   # a local action, a container image, an expression, or a commit pin
        name, _, ver = ref.partition("@")
        err("R13", rp, i,
            f"`{ref}` has no ref" if not ver else
            f"`{name}` is pinned to `{ver}` (a tag or a branch), not to a 40-hex commit",
            WHY_ACTIONS,
            f"pin the commit the tag resolves to today: `{name}@<40 hex> # {ver or 'vX'}` (the trailing comment keeps "
            "the version readable; copy the line from a sibling repo's workflow that is already pinned)")
    jobs = split_jobs(text)
    steps = []
    if jobs:
        for first, buf in jobs.values():
            self_paths, ext_paths = checkout_paths(buf)
            jwd = job_wd(buf)
            for off, blk in steps_of(buf):
                steps.append((first + off, blk, wd_in_repo(root, blk, jwd, self_paths, ext_paths)))
    else:   # a layout the indentation reader does not know: judge the whole file from the workspace root
        steps.append((1, lines, ""))
    for first, blk, wd in steps:
        for n, shell in run_code(blk):
            check_shell(root, rp, first + n - 1, shell, wd is not None)


# ---- R14: property-based and fuzz tests exist (opt-in) ------------------------------------------------
FUZZ_RX = re.compile(r"^func\s+Fuzz[A-Za-z0-9_]*\s*\(\s*\w+\s+\*testing\.F\s*\)", re.M)
RAPID_RX = re.compile(r"\brapid\.(?:Check|MakeCheck)\s*\(|\.Repeat\s*\(\s*map\[string\]func\(\*rapid\.T\)")



def _job_needs(buf):
    """The `needs:` of one job body (inline list, single name or block list)."""
    for i, l in enumerate(buf):
        m = re.match(r"^    needs:\s*(.*)$", l)
        if not m:
            continue
        inline = m.group(1).strip()
        if inline.startswith("["):
            return [n.strip().strip("\"'") for n in inline.strip("[]").split(",") if n.strip()]
        if inline:
            return [inline.strip("\"'")]
        names = []
        for l2 in buf[i + 1:]:
            mm = re.match(r"^      - (\S+)", l2)
            if not mm:
                break
            names.append(mm.group(1).strip("\"'"))
        return names
    return []


def check_ci_gate(root, path):
    """R15: a workflow that defines `ci-gate` keeps it honest. The gate must `needs` every job that is not a
    publish job (an `if:` naming refs/heads/main), and every publish job must sit behind it, directly or through
    another publish job. Opt-in: a workflow without a `ci-gate` job is not checked."""
    jobs = split_jobs(read(path))
    if "ci-gate" not in jobs:
        return
    rp = rel(root, path)
    publish = {j for j, (_, buf) in jobs.items() if any(re.match(r"^    if:.*refs/heads/main", l) for l in buf)}
    gate_first, gate_buf = jobs["ci-gate"]
    gate_needs = set(_job_needs(gate_buf))
    missing = sorted(j for j in jobs if j != "ci-gate" and j not in publish and j not in gate_needs)
    if missing:
        err("R15", rp, gate_first, f"`ci-gate` does not need {', '.join('`' + j + '`' for j in missing)}",
            "a job outside the gate can be red while the publish jobs (which wait on the gate alone) still run, "
            "and the gate is the one check a protected branch requires",
            f"add {', '.join(missing)} to the `needs:` of `ci-gate`, or give the job an `if:` on refs/heads/main "
            "when it is a publish step")
    for j in sorted(publish):
        first, buf = jobs[j]
        if not ({"ci-gate"} | (publish - {j})) & set(_job_needs(buf)):
            err("R15", rp, first, f"publish job `{j}` does not wait for `ci-gate`",
                "it would publish an image while a sensor is red",
                f"`needs: [ci-gate]` on `{j}` (or on the publish job it follows)")


def go_test_files(root):
    for dp, dns, fns in os.walk(root):
        dns[:] = [d for d in dns if d not in (".git", "node_modules", "vendor", ".claude", "web")]
        for fn in fns:
            if fn.endswith("_test.go"):
                yield os.path.join(dp, fn)


def _has_file(root, rel):
    return os.path.isfile(os.path.join(root, rel))


def _pbt_ci_wiring(root, how):
    """R14: the CI job that RUNS the property/fuzz tests and the nightly that runs them deeper must exist."""
    ci = os.path.join(root, ".github", "workflows", "ci.yml")
    if os.path.isfile(ci) and not re.search(r"^  prop-fuzz:\s*$", read(ci), re.M):
        err("R14", ".github/workflows/ci.yml", 0, "ci.yml has no `prop-fuzz` job",
            "property and fuzz tests that only run inside the generic test job are skipped the day someone narrows "
            "that job; a dedicated job runs them at depth and is the step a reviewer can see",
            f"add the `prop-fuzz` job ({how}) from the fleet rule .claude/rules/fleet/property-and-fuzz-testing.md")
    if not _has_file(root, ".github/workflows/fuzz-nightly.yml"):
        err("R14", ".github/workflows/fuzz-nightly.yml", 0, "no `fuzz-nightly.yml` workflow",
            "a 10-second smoke finds shallow crashes only; the deep run is the nightly, and a red nightly opens the "
            "`harness:red` issue instead of blocking a PR",
            "add .github/workflows/fuzz-nightly.yml (daily cron + workflow_dispatch) as in the fleet rule")


def _node_service(root):
    pj = os.path.join(root, "package.json")
    if not os.path.isfile(pj) or os.path.isfile(os.path.join(root, "go.mod")):
        return False
    try:
        d = json.loads(read(pj))
    except ValueError:
        return False
    return "vitest" in {**d.get("dependencies", {}), **d.get("devDependencies", {})}


def _py_service(root):
    if os.path.isfile(os.path.join(root, "go.mod")) or os.path.isfile(os.path.join(root, "package.json")):
        return False
    tests = os.path.join(root, "tests")
    return os.path.isdir(tests) and any(f.startswith("test_") and f.endswith(".py") for f in os.listdir(tests))


def check_pbt_fuzz(root):
    """R14: every service carries property-based and fuzz tests, a `prop-fuzz` CI job and a nightly.
    Go: >= 1 Fuzz* and >= 1 rapid test. Node (vitest): fast-check + a *.prop.test.ts(x). Python: Hypothesis."""
    if is_template_repo(root):
        return
    if os.path.isfile(os.path.join(root, "go.mod")) and os.path.isdir(os.path.join(root, "internal", "domain")):
        fuzz = prop = False
        for f in go_test_files(root):
            text = read(f)
            fuzz = fuzz or bool(FUZZ_RX.search(text))
            prop = prop or bool(RAPID_RX.search(text))
            if fuzz and prop:
                break
        if not fuzz:
            err("R14", "go.mod", 0, "the service has no native fuzz test (`func FuzzXxx(f *testing.F)` in a _test.go file)",
                "request DTOs, CloudEvents envelopes and MCP/A2A arguments are decoded from untrusted bytes; with no fuzz "
                "target nothing proves a malformed input cannot panic a handler or a consumer",
                "add `*_fuzz_test.go` targets with a committed seed corpus (see .claude/rules/fleet/property-and-fuzz-testing.md); "
                "`make fuzz-smoke` runs them")
        if not prop:
            err("R14", "go.mod", 0, "the service has no property-based test (pgregory.net/rapid: `rapid.Check`, `rapid.T.Repeat`)",
                "example-based tests only pin the cases someone thought of; aggregate invariants (never negative, "
                "only legal transitions, replay is idempotent) must hold for every command sequence",
                "add `*_prop_test.go` with a rapid state machine for the richest aggregate (see "
                ".claude/rules/fleet/property-and-fuzz-testing.md); `make prop` runs them")
        _pbt_ci_wiring(root, "`make prop` + `make fuzz-smoke`, uploads fuzz-crashers on failure")
    elif _node_service(root):
        pj = json.loads(read(os.path.join(root, "package.json")))
        deps = {**pj.get("dependencies", {}), **pj.get("devDependencies", {})}
        has_tests = False
        for dp, dns, fns in os.walk(root):
            dns[:] = [d for d in dns if d not in (".git", "node_modules", "dist", "build", ".claude")]
            if any(".prop.test." in fn for fn in fns):
                has_tests = True
                break
        if "fast-check" not in deps or "@fast-check/vitest" not in deps or not has_tests:
            err("R14", "package.json", 0, "the app has no fast-check property tests (`fast-check` + `@fast-check/vitest` and a `*.prop.test.ts(x)`)",
                "parsers, formatters, mappers and client state are fed arbitrary input in production; example tests pin "
                "only the cases someone thought of",
                "add `*.prop.test.ts(x)` files and the `test:prop` script (see .claude/rules/fleet/property-and-fuzz-testing.md)")
        _pbt_ci_wiring(root, "`FC_RUNS=2000 npm run test:prop`")
    elif _py_service(root):
        props = os.path.join(root, "tests", "test_properties.py")
        if not (os.path.isfile(props) and "hypothesis" in read(props)):
            err("R14", "tests/test_properties.py", 0, "the project has no Hypothesis property tests (tests/test_properties.py)",
                "builders, parsers and the HTTP client are fed arbitrary input; example tests pin only the cases someone thought of",
                "add tests/test_properties.py and tests/test_fuzz.py with Hypothesis (see .claude/rules/fleet/property-and-fuzz-testing.md)")
        _pbt_ci_wiring(root, "`make prop` with HYPOTHESIS_PROFILE=ci")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--root", default=".")
    ap.add_argument("--require-pbt", action="store_true",
                    help="accepted for compatibility: R14 (property/fuzz tests + prop-fuzz job + nightly) is always on")
    ap.add_argument("--stale-owners", default=os.environ.get("HARNESS_STALE_OWNERS", ",".join(STALE_OWNERS_DEFAULT)))
    a = ap.parse_args()
    root = os.path.abspath(a.root)
    owners = [o for o in a.stale_owners.split(",") if o]
    for w in workflows(root):
        check_workflow(root, w)
        check_docs_pr(root, w)
    check_dependabot(root)
    check_owner_drift(root, owners)
    check_placeholders(root)
    check_chart_tests(root)
    check_configmaps_mounted(root)
    check_coverage_scope(root)
    check_harness_files(root)
    check_pbt_fuzz(root)
    for w in workflow_sources(root):
        check_pins(root, w)
        check_ci_gate(root, w)
    for e in errors:
        print(e)
    print(f"repo-lint: {len(errors)} error(s)")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
