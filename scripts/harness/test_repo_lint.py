#!/usr/bin/env python3
"""Tests for repo_lint.py. Run: python3 scripts/harness/test_repo_lint.py

Two cases are the real incidents that motivated the sensor (warehouse-planning's `web` job and the
Dependabot /web entry depending on ../../warehouse-ui-kit); they must keep failing the lint.
"""
import json
import os
import subprocess
import sys
import tempfile
import textwrap
import unittest

LINT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "repo_lint.py")


DEP_GOMOD = """  - package-ecosystem: "gomod"
    directory: "/"
"""
DEP_ACTIONS = """  - package-ecosystem: "github-actions"
    directory: "/"
"""


class Link(str):
    """A fixture value that becomes a symlink to the given target instead of a file."""


GUIDE = "# CLAUDE.md\n\nharness-template: v4\n"
HARNESS_FILES = {"CLAUDE.md": GUIDE, "AGENTS.md": Link("CLAUDE.md"), "INCIDENTS.md": "# Harness incident log\n",
                 "HARNESS.md": "# HARNESS.md\n"}


def make(files, auto_dep=True, harness=True):
    """auto_dep: add a valid dependabot.yml when the fixture has workflows/go.mod and none of its own, so tests of
    the OTHER rules are not tripped by R6 (the R6 tests pass auto_dep=False).
    harness: add the R12 harness files (CLAUDE.md + AGENTS.md symlink, INCIDENTS.md, HARNESS.md and, in a template
    fixture, CLAUDE.md.template) unless the fixture names them itself; the R12 tests pass harness=False."""
    files = dict(files)
    has_dep = any(k.startswith(".github/dependabot") for k in files)
    wf = any(k.startswith(".github/workflows/") and k.endswith((".yml", ".yaml")) for k in files)
    gomod = "go.mod" in files
    if auto_dep and not has_dep and (wf or gomod):
        files[".github/dependabot.yml"] = "version: 2\nupdates:\n" + (DEP_GOMOD if gomod else "") + (DEP_ACTIONS if wf else "")
    if harness:
        for k, v in HARNESS_FILES.items():
            files.setdefault(k, v)
        if any(k.startswith(".github/workflows/") and k.endswith(".template") for k in files):
            files.setdefault("CLAUDE.md.template", GUIDE)
    root = tempfile.mkdtemp(prefix="rl-")
    for rel, body in files.items():
        p = os.path.join(root, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        if isinstance(body, Link):
            os.symlink(str(body), p)
            continue
        with open(p, "w") as f:
            f.write(textwrap.dedent(body).lstrip("\n") if isinstance(body, str) else json.dumps(body))
    return root


def lint(root, *extra):
    r = subprocess.run([sys.executable, LINT, "--root", root, *extra], capture_output=True, text=True)
    return r.returncode, r.stdout


WF_WEB_PREFIXED = """
    name: CI
    on: push
    jobs:
      web:
        runs-on: ubuntu-latest
        defaults:
          run:
            working-directory: "warehouse-planning/web"
        steps:
          - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
            with:
              path: "warehouse-planning"
          - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
            with:
              repository: IQVO/warehouse-ui-kit
              path: warehouse-ui-kit
          - run: npm ci
"""


class RepoLint(unittest.TestCase):
    # ---- R1 ----
    def test_r1_incident_web_dir_missing_behind_checkout_prefix(self):
        root = make({".github/workflows/ci.yml": WF_WEB_PREFIXED, "go.mod": "module x\n"})
        code, out = lint(root)
        self.assertEqual(code, 1, out)
        self.assertIn("[R1]", out)
        self.assertIn("`web`", out)           # the path INSIDE the repo is reported, not the prefixed one
        self.assertIn("WHY:", out)
        self.assertIn("FIX:", out)

    def test_r1_prefixed_web_dir_exists_is_fine(self):
        root = make({".github/workflows/ci.yml": WF_WEB_PREFIXED, "web/package.json": {"name": "w"}})
        self.assertEqual(lint(root)[0], 0, lint(root)[1])

    def test_r1_cache_dependency_path_missing(self):
        wf = """
            name: CI
            on: push
            jobs:
              docs:
                runs-on: ubuntu-latest
                steps:
                  - uses: actions/setup-node@820762786026740c76f36085b0efc47a31fe5020 # v7
                    with:
                      cache: npm
                      cache-dependency-path: docs/package-lock.json
        """
        code, out = lint(make({".github/workflows/ci.yml": wf}))
        self.assertEqual(code, 1)
        self.assertIn("docs/package-lock.json", out)
        code, _ = lint(make({".github/workflows/ci.yml": wf, "docs/package-lock.json": {}}))
        self.assertEqual(code, 0)

    def test_r1_external_checkout_and_expressions_are_skipped(self):
        wf = """
            name: CI
            on: push
            jobs:
              web:
                runs-on: ubuntu-latest
                steps:
                  - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
                    with:
                      repository: IQVO/warehouse-ui-kit
                      path: warehouse-ui-kit
                  - run: npm ci
                    working-directory: warehouse-ui-kit
                  - run: echo
                    working-directory: ${{ matrix.dir }}
        """
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf}))[0], 0)

    def test_ignore_marker(self):
        wf = WF_WEB_PREFIXED.replace('working-directory: "warehouse-planning/web"',
                                     'working-directory: "warehouse-planning/web" # repo-lint: ignore')
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf}))[0], 0)

    # ---- R2 ----
    def test_r2_needs_unknown_job(self):
        wf = """
            name: CI
            on: push
            jobs:
              test:
                runs-on: ubuntu-latest
                steps:
                  - run: true
              publish:
                runs-on: ubuntu-latest
                needs: [test, lnt]
                steps:
                  - run: true
        """
        code, out = lint(make({".github/workflows/ci.yml": wf}))
        self.assertEqual(code, 1)
        self.assertIn("[R2]", out)
        self.assertIn("`lnt`", out)

    def test_r2_needs_ok(self):
        wf = """
            name: CI
            on: push
            jobs:
              test:
                runs-on: ubuntu-latest
                steps:
                  - run: true
              publish:
                runs-on: ubuntu-latest
                needs:
                  - test
                steps:
                  - run: true
        """
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf}))[0], 0)

    # ---- R3 ----
    def test_r3_incident_npm_web_entry_with_outside_path_dependency(self):
        dep = """
            version: 2
            updates:
              - package-ecosystem: "npm"
                directory: "/web"
                schedule:
                  interval: "weekly"
        """
        files = {".github/dependabot.yml": dep,
                 "web/package.json": {"name": "w", "dependencies": {"@warehouse/ui-kit": "file:../../warehouse-ui-kit"}}}
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        self.assertIn("[R3]", out)
        self.assertIn("OUTSIDE", out)
        self.assertIn("overrides", out)       # the FIX tells how security alerts are still handled

    def test_r3_inside_path_dependency_is_fine(self):
        dep = """
            version: 2
            updates:
              - package-ecosystem: "npm"
                directory: "/web"
                schedule:
                  interval: "weekly"
        """
        files = {".github/dependabot.yml": dep,
                 "web/package.json": {"name": "w", "dependencies": {"local": "file:./vendor/local"}}}
        self.assertEqual(lint(make(files))[0], 0)

    def test_r3_missing_directory_and_manifest(self):
        dep = """
            version: 2
            updates:
              - package-ecosystem: "gomod"
                directory: "/"
                schedule:
                  interval: "weekly"
              - package-ecosystem: "npm"
                directory: "/docs"
                schedule:
                  interval: "weekly"
        """
        code, out = lint(make({".github/dependabot.yml": dep}))
        self.assertEqual(code, 1)
        self.assertIn("go.mod", out)
        self.assertIn("`/docs`", out)

    # ---- R4 ----
    def test_r4_stale_owner_in_registry_and_docs(self):
        files = {".github/workflows/ci.yml": """
                    name: CI
                    on: push
                    jobs:
                      pub:
                        runs-on: ubuntu-latest
                        steps:
                          - run: docker push ghcr.io/claudioed/svc:latest
                 """,
                 "docs/docusaurus.config.ts": "export default {\n  url: 'https://claudioed.github.io',\n  organizationName: 'claudioed',\n};\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 1)
        self.assertEqual(out.count("[R4]"), 3, out)  # ghcr, github.io, organizationName

    def test_r4_clean_and_codeowners_and_custom_owner(self):
        files = {".github/CODEOWNERS": "* @claudioed\n",
                 ".github/workflows/ci.yml": "name: CI\non: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: docker push ghcr.io/iqvo/svc\n"}
        self.assertEqual(lint(make(files))[0], 0)
        files[".github/workflows/ci.yml"] += "      - run: echo ghcr.io/oldco/svc\n"
        self.assertEqual(lint(make(files), "--stale-owners", "oldco")[0], 1)

    # ---- R5 ----
    def test_r5_placeholder_found_but_github_expressions_are_not(self):
        files = {"Makefile": "PKG := ./internal/domain/{{RICHEST_AGGREGATE}}\n",
                 ".github/workflows/ci.yml": "name: CI\non: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: echo ${{ github.sha }}\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 1)
        self.assertEqual(out.count("[R5]"), 1, out)
        self.assertIn("RICHEST_AGGREGATE", out)

    def test_r5_skipped_in_the_template_repo(self):
        files = {".github/workflows/ci.yml.template": "x: {{SERVICE}}\n", "Makefile": "PKG := {{RICHEST_AGGREGATE}}\n"}
        self.assertEqual(lint(make(files))[0], 0)

    # ---- R6 ----
    def test_r6_incident_no_dependabot_config_at_all(self):
        files = {"go.mod": "module x\n", ".github/workflows/ci.yml": "name: CI\non: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: true\n"}
        code, out = lint(make(files, auto_dep=False))
        self.assertEqual(code, 1, out)
        self.assertIn("[R6]", out)
        self.assertIn("gomod", out)
        self.assertIn("github-actions", out)

    def test_r6_partial_coverage_reports_only_the_missing_ecosystem(self):
        dep = """
            version: 2
            updates:
              - package-ecosystem: "gomod"
                directory: "/"
                schedule:
                  interval: "weekly"
        """
        files = {"go.mod": "module x\n", ".github/dependabot.yml": dep,
                 ".github/workflows/ci.yml": "name: CI\non: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: true\n"}
        code, out = lint(make(files, auto_dep=False))
        self.assertEqual(code, 1)
        self.assertEqual(out.count("[R6]"), 1, out)
        self.assertIn("github-actions", out)

    def test_r6_full_coverage_and_comment_between_keys(self):
        dep = """
            version: 2
            updates:
              - package-ecosystem: "gomod"
                directory: "/"
              - package-ecosystem: "github-actions"
                # actions are pinned by SHA
                directory: "/"
        """
        files = {"go.mod": "module x\n", ".github/dependabot.yml": dep,
                 ".github/workflows/ci.yml": "name: CI\non: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: true\n"}
        self.assertEqual(lint(make(files))[0], 0, lint(make(files))[1])

    def test_r6_not_required_without_go_or_workflows(self):
        self.assertEqual(lint(make({"README.md": "x\n"}))[0], 0)

    # ---- R7: scripts invoked from workflow steps ------------------------------------------------------
    E2E_WF = """
        name: E2E
        on: schedule
        jobs:
          scenario:
            runs-on: ubuntu-latest
            steps:
              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
                with:
                  path: e2e-tests
              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
                with:
                  repository: IQVO/facility-layout
                  path: facility-layout
              - name: Close the harness:red issue
                if: success()
                run: python3 scripts/harness/red_issue.py bootstrap-scenario --close
    """

    def test_r7_incident_multi_repo_job_runs_repo_script_from_workspace_root(self):
        # e2e-tests: the scenario passed, the job still went red, because the step ran where the script is not
        root = make({".github/workflows/e2e.yml": self.E2E_WF, "scripts/harness/red_issue.py": "print(1)\n"})
        code, out = lint(root)
        self.assertEqual(code, 1, out)
        self.assertIn("[R7]", out)
        self.assertIn("e2e-tests/", out)
        self.assertIn("working-directory: e2e-tests", out)

    def test_r7_working_directory_on_the_step_fixes_it(self):
        wf = self.E2E_WF.replace("                run: python3", "                working-directory: e2e-tests\n                run: python3")
        root = make({".github/workflows/e2e.yml": wf, "scripts/harness/red_issue.py": "print(1)\n"})
        code, out = lint(root)
        self.assertEqual(code, 0, out)

    def test_r7_job_level_default_working_directory_counts(self):
        wf = """
        name: E2E
        on: schedule
        jobs:
          scenario:
            runs-on: ubuntu-latest
            defaults:
              run:
                working-directory: e2e-tests
            steps:
              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
                with:
                  path: e2e-tests
              - run: python3 scripts/harness/red_issue.py x --close
        """
        root = make({".github/workflows/e2e.yml": wf, "scripts/harness/red_issue.py": "print(1)\n"})
        code, out = lint(root)
        self.assertEqual(code, 0, out)

    def test_r7_missing_script_in_a_single_checkout_job(self):
        wf = """
        name: CI
        on: push
        jobs:
          t:
            runs-on: ubuntu-latest
            steps:
              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
              - run: bash scripts/does-not-exist.sh
        """
        root = make({".github/workflows/ci.yml": wf})
        code, out = lint(root)
        self.assertEqual(code, 1, out)
        self.assertIn("[R7]", out)
        self.assertIn("scripts/does-not-exist.sh", out)

    def test_r7_existing_script_expressions_and_ignore_marker_are_fine(self):
        wf = """
        name: CI
        on: push
        jobs:
          t:
            runs-on: ubuntu-latest
            steps:
              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
              - run: python3 scripts/ok.py
              - run: bash scripts/${{ matrix.x }}.sh
              - run: bash scripts/gone.sh # repo-lint: ignore generated at runtime
        """
        root = make({".github/workflows/ci.yml": wf, "scripts/ok.py": "print(1)\n"})
        code, out = lint(root)
        self.assertEqual(code, 0, out)

    def test_empty_repo_is_clean(self):
        self.assertEqual(lint(make({"README.md": "x\n"}))[0], 0)

    # ---- R8: docs built on pull requests ---------------------------------------------------------------
    DOCS_PUSH_ONLY = """
        name: Docs
        on:
          push:
            branches: [main]
            paths: ["docs/**"]
          workflow_dispatch: {}
        jobs:
          build:
            runs-on: ubuntu-latest
            steps:
              - run: npm run build
          deploy:
            needs: build
            runs-on: ubuntu-latest
            steps:
              - uses: actions/deploy-pages@368f82528645a54fb793d4d04e342629a3f51346 # v5
    """
    DOCS_OK = """
        name: Docs
        on:
          push:
            branches: [main]
            paths: ["docs/**"]
          pull_request:
            paths: ["docs/**"]
          workflow_dispatch: {}
        jobs:
          build:
            runs-on: ubuntu-latest
            steps:
              - run: npm run build
          deploy:
            if: github.event_name != 'pull_request'
            needs: build
            runs-on: ubuntu-latest
            steps:
              - uses: actions/deploy-pages@368f82528645a54fb793d4d04e342629a3f51346 # v5
    """

    def test_r8_incident_docs_workflow_runs_only_on_push_to_main(self):
        code, out = lint(make({".github/workflows/docs.yml": self.DOCS_PUSH_ONLY}))
        self.assertEqual(code, 1, out)
        self.assertIn("[R8]", out)
        self.assertIn("pull_request", out)
        self.assertIn("FIX:", out)

    def test_r8_pull_request_trigger_and_gated_deploy_is_fine(self):
        code, out = lint(make({".github/workflows/docs.yml": self.DOCS_OK}))
        self.assertEqual(code, 0, out)

    def test_r8_pull_request_trigger_but_deploy_not_gated(self):
        wf = self.DOCS_OK.replace("            if: github.event_name != 'pull_request'\n", "")
        code, out = lint(make({".github/workflows/docs.yml": wf}))
        self.assertEqual(code, 1, out)
        self.assertEqual(out.count("[R8]"), 1, out)
        self.assertIn("`deploy`", out)

    def test_r8_inline_trigger_list_and_pages_workflow_under_another_name(self):
        wf = self.DOCS_PUSH_ONLY.replace("on:\n          push:\n            branches: [main]\n            paths: [\"docs/**\"]\n"
                                         "          workflow_dispatch: {}\n", "on: [push, pull_request_target]\n")
        code, out = lint(make({".github/workflows/pages.yml": wf}))
        self.assertEqual(code, 1, out)          # pull_request_target is not a build-on-PR trigger
        self.assertIn("[R8]", out)
        wf_ok = wf.replace("on: [push, pull_request_target]", "on: [push, pull_request]").replace(
            "          deploy:\n", "          deploy:\n            if: github.ref == 'refs/heads/main'\n")
        code, out = lint(make({".github/workflows/pages.yml": wf_ok}))
        self.assertEqual(code, 0, out)

    def test_r8_not_a_docs_workflow(self):
        wf = "name: CI\non:\n  push:\n    branches: [main]\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: true\n"
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf}))[0], 0)

    # ---- R9: chart tests run in CI ----------------------------------------------------------------------
    CI_NO_CHART_TESTS = """
        name: CI
        on: push
        jobs:
          test:
            runs-on: ubuntu-latest
            steps:
              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
              - run: go test ./...
    """

    def test_r9_incident_chart_tests_exist_but_no_workflow_runs_them(self):
        files = {".github/workflows/ci.yml": self.CI_NO_CHART_TESTS,
                 "charts/svc/tests/test_service_selectors.py": "print('ok')\n",
                 "charts/svc/tests/render_test.sh": "echo ok\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        self.assertEqual(out.count("[R9]"), 2, out)
        self.assertIn("charts/svc/tests/test_service_selectors.py", out)
        self.assertIn("chart-tests", out)       # the FIX names the job to copy

    def test_r9_tests_named_in_run_steps_are_fine(self):
        wf = self.CI_NO_CHART_TESTS.rstrip(" ") + (
            "          chart-tests:\n"
            "            runs-on: ubuntu-latest\n"
            "            steps:\n"
            "              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7\n"
            "              - run: bash charts/svc/tests/render_test.sh\n"
            "              - run: python3 charts/svc/tests/test_service_selectors.py\n")
        files = {".github/workflows/ci.yml": wf,
                 "charts/svc/tests/test_service_selectors.py": "print('ok')\n",
                 "charts/svc/tests/render_test.sh": "echo ok\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 0, out)

    def test_r9_glob_loop_and_test_run_by_another_test(self):
        wf = self.CI_NO_CHART_TESTS.rstrip(" ") + (
            "          chart-tests:\n"
            "            runs-on: ubuntu-latest\n"
            "            steps:\n"
            "              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7\n"
            "              - run: |\n"
            "                  for t in charts/svc/tests/test_*.py; do python3 \"$t\"; done\n"
            "                  bash charts/svc/tests/render_test.sh\n")
        files = {".github/workflows/ci.yml": wf,
                 "charts/svc/tests/test_a.py": "print('ok')\n",
                 "charts/svc/tests/test_b.py": "print('ok')\n",
                 "charts/svc/tests/render_test.sh": "sh \"$(dirname \"$0\")/render-assertions.sh\"\n",
                 "charts/svc/tests/render-assertions.sh": "echo ok\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 0, out)

    def test_r9_comment_mention_does_not_count_but_make_target_does(self):
        wf = self.CI_NO_CHART_TESTS.rstrip(" ") + "          # chart tests: charts/svc/tests/render_test.sh (not wired yet)\n"
        files = {".github/workflows/ci.yml": wf, "charts/svc/tests/render_test.sh": "echo ok\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        self.assertIn("[R9]", out)
        wf_make = self.CI_NO_CHART_TESTS.replace("go test ./...", "make check chart-test")
        files = {".github/workflows/ci.yml": wf_make, "charts/svc/tests/render_test.sh": "echo ok\n",
                 "Makefile": "check: vet\n\tgo test ./...\n\nvet:\n\tgo vet ./...\n\nchart-test: helm-dep\n\tbash charts/svc/tests/render_test.sh\n\nhelm-dep:\n\ttrue\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 0, out)

    def test_r9_make_target_that_ci_does_not_run_is_not_enough(self):
        files = {".github/workflows/ci.yml": self.CI_NO_CHART_TESTS.replace("go test ./...", "make check"),
                 "charts/svc/tests/render_test.sh": "echo ok\n",
                 "Makefile": "check:\n\tgo test ./...\n\nchart-test:\n\tbash charts/svc/tests/render_test.sh\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        self.assertIn("[R9]", out)

    def test_r9_helpers_and_ignored_files_are_not_tests(self):
        files = {".github/workflows/ci.yml": self.CI_NO_CHART_TESTS,
                 "charts/svc/tests/helpers.py": "def f(): pass\n",
                 "charts/svc/tests/README.md": "x\n",
                 "charts/svc/tests/manual_test.sh": "# repo-lint: ignore needs a live cluster\necho\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 0, out)

    # ---- R10: chart ConfigMaps are mounted --------------------------------------------------------------
    CM = """
        apiVersion: v1
        kind: ConfigMap
        metadata:
          name: {{ include "svc.fullname" . }}
          labels:
            app: svc
        data:
          OUTBOX_RELAY_INTERVAL: {{ .Values.config.outboxRelayInterval | quote }}
    """
    DEPLOY_NO_ENVFROM = """
        apiVersion: apps/v1
        kind: Deployment
        metadata:
          name: {{ include "svc.fullname" . }}
        spec:
          template:
            spec:
              containers:
                - name: api
                  env:
                    - name: PORT
                      value: "8080"
    """

    def test_r10_incident_configmap_no_deployment_mounts(self):
        files = {"charts/svc/templates/configmap.yaml": self.CM,
                 "charts/svc/templates/deployment.yaml": self.DEPLOY_NO_ENVFROM}
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        self.assertIn("[R10]", out)
        self.assertIn("charts/svc/templates/configmap.yaml", out)
        self.assertIn("envFrom", out)

    def test_r10_envfrom_configmapref_mounts_it(self):
        deploy = self.DEPLOY_NO_ENVFROM.replace(
            "                  env:\n",
            "                  envFrom:\n"
            "                    - configMapRef:\n"
            "                        name: {{ include \"svc.fullname\" . }}\n"
            "                  env:\n")
        files = {"charts/svc/templates/configmap.yaml": self.CM, "charts/svc/templates/deployment.yaml": deploy}
        code, out = lint(make(files))
        self.assertEqual(code, 0, out)

    def test_r10_suffix_names_volume_printf_and_no_cross_match(self):
        # base ConfigMap + a -path-catalogue one; only the catalogue is mounted (volume, printf form)
        cat = self.CM.replace('{{ include "svc.fullname" . }}', '{{ include "svc.fullname" . }}-path-catalogue')
        deploy = self.DEPLOY_NO_ENVFROM.rstrip(" ") + (
            "              volumes:\n"
            "                - name: catalogue\n"
            "                  configMap:\n"
            "                    name: {{ .Values.pathCatalogue.existingConfigMap | default (printf \"%s-path-catalogue\" (include \"svc.fullname\" .)) }}\n")
        files = {"charts/svc/templates/configmap.yaml": self.CM,
                 "charts/svc/templates/configmap-pathcatalogue.yaml": cat,
                 "charts/svc/templates/deployment.yaml": deploy}
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        self.assertEqual(out.count("[R10]"), 1, out)              # the base one, not the catalogue
        self.assertIn("charts/svc/templates/configmap.yaml", out)
        self.assertNotIn("configmap-pathcatalogue.yaml", out)

    def test_r10_configmapkeyref_cronjob_and_multi_document(self):
        two = self.CM.rstrip(" ") + "        ---\n" + self.CM.replace('{{ include "svc.fullname" . }}', "{{ include \"svc.fullname\" . }}-jobs")
        cron = """
            apiVersion: batch/v1
            kind: CronJob
            spec:
              jobTemplate:
                spec:
                  template:
                    spec:
                      containers:
                        - name: sweep
                          env:
                            - name: X
                              valueFrom:
                                configMapKeyRef:
                                  name: {{ include "svc.fullname" . }}-jobs
                                  key: X
                          envFrom:
                            - configMapRef: {name: '{{ include "svc.fullname" . }}'}
        """
        files = {"charts/svc/templates/configmap.yaml": two, "charts/svc/templates/cronjob.yaml": cron}
        code, out = lint(make(files))
        self.assertEqual(code, 0, out)

    def test_r10_reference_from_a_non_workload_does_not_count_and_ignore_marker(self):
        # a ConfigMap that only another ConfigMap/Service mentions is still unmounted
        other = "apiVersion: v1\nkind: Service\nmetadata:\n  name: x\n  annotations:\n    configMap:\n      name: {{ include \"svc.fullname\" . }}\n"
        files = {"charts/svc/templates/configmap.yaml": self.CM, "charts/svc/templates/service.yaml": other}
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        dash = self.CM.replace("kind: ConfigMap", "kind: ConfigMap  # repo-lint: ignore Grafana sidecar picks it up by label")
        self.assertEqual(lint(make({"charts/svc/templates/dash.yaml": dash}))[0], 0)

    # ---- R11: coverage scope has one source of truth (the Makefile) ------------------------------------
    MK_COVERAGE = ("COVERAGE_PKGS := ./internal/domain/...,./internal/application/...,./internal/analytics/...\n\n"
                   "coverage:\n\tgo test ./... -race -coverprofile=coverage.out -coverpkg=$(COVERAGE_PKGS)\n\n"
                   "check-all: check coverage\n\ncheck:\n\tgo vet ./...\n")
    CI_INLINE_COVERPKG = """
        name: CI
        on: push
        jobs:
          test:
            runs-on: ubuntu-latest
            steps:
              - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
              - name: Unit tests with coverage
                run: |
                  go test ./... -race \\\\
                    -coverprofile=coverage.out \\\\
                    -coverpkg=./internal/domain/...,./internal/application/...
    """

    def test_r11_incident_ci_defines_its_own_coverpkg_set(self):
        # 16d: CI measured domain+application while `make coverage` also measured analytics
        code, out = lint(make({".github/workflows/ci.yml": self.CI_INLINE_COVERPKG, "Makefile": self.MK_COVERAGE}))
        self.assertEqual(code, 1, out)
        self.assertEqual(out.count("[R11]"), 2, out)   # the -coverpkg line AND the gate CI never calls
        self.assertIn("[R11] .github/workflows/ci.yml:12", out)
        self.assertIn("[R11] Makefile:3", out)
        self.assertIn("make coverage", out)              # the FIX names the step to use

    def test_r11_ci_calling_make_coverage_is_clean(self):
        wf = """
            name: CI
            on: push
            jobs:
              test:
                runs-on: ubuntu-latest
                steps:
                  - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7
                  # the scope lives in the Makefile, never -coverpkg here
                  - run: make coverage
                  - run: go test ./internal/domain/... -coverprofile=/tmp/cov.out -covermode=atomic
        """
        code, out = lint(make({".github/workflows/ci.yml": wf, "Makefile": self.MK_COVERAGE}))
        self.assertEqual(code, 0, out)

    def test_r11_gate_reached_through_a_make_prerequisite_counts(self):
        wf = "name: CI\non: push\njobs:\n  t:\n    runs-on: x\n    steps:\n      - run: make check-all\n"
        code, out = lint(make({".github/workflows/ci.yml": wf, "Makefile": self.MK_COVERAGE}))
        self.assertEqual(code, 0, out)

    def test_r11_makefile_gate_never_run_by_ci(self):
        wf = "name: CI\non: push\njobs:\n  t:\n    runs-on: x\n    steps:\n      - run: make check\n"
        code, out = lint(make({".github/workflows/ci.yml": wf, "Makefile": self.MK_COVERAGE}))
        self.assertEqual(code, 1, out)
        self.assertEqual(out.count("[R11]"), 1, out)
        self.assertIn("[R11] Makefile:3", out)

    def test_r11_no_coverage_target_or_no_makefile_is_not_a_finding(self):
        # a skeleton without a coverage gate (or without a Makefile) must not false-positive
        wf = "name: CI\non: push\njobs:\n  t:\n    runs-on: x\n    steps:\n      - run: go test ./... -race\n"
        mk_no_cov = "test:\n\tgo test ./... -race\n\ncheck: test\n"
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf, "Makefile": mk_no_cov}))[0], 0)
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf}))[0], 0)
        # a coverage target with no package scope is not the gate this rule protects
        mk_plain = "coverage:\n\tgo test ./... -coverprofile=coverage.out\n"
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf, "Makefile": mk_plain}))[0], 0)
        # no workflow at all: nothing to compare
        self.assertEqual(lint(make({"Makefile": self.MK_COVERAGE}))[0], 0)

    def test_r11_template_repo_reads_ci_yml_template(self):
        # warehouse-harness-template: the CI a service gets is ci.yml.template, the Makefile gate lives beside it
        tpl_ok = "name: CI\non: push\njobs:\n  test:\n    runs-on: x\n    steps:\n      - run: make coverage\n"
        files = {".github/workflows/ci.yml.template": tpl_ok, "Makefile": self.MK_COVERAGE,
                 ".github/workflows/selftest.yml": "name: S\non: push\njobs:\n  s:\n    runs-on: x\n    steps:\n      - run: true\n"}
        code, out = lint(make(files))
        self.assertEqual(code, 0, out)
        files[".github/workflows/ci.yml.template"] = self.CI_INLINE_COVERPKG
        code, out = lint(make(files))
        self.assertEqual(code, 1, out)
        self.assertIn("[R11] .github/workflows/ci.yml.template:12", out)

    def test_r11_ignore_marker_and_comments(self):
        wf = ("name: CI\non: push\njobs:\n  t:\n    runs-on: x\n    steps:\n"
              "      # - run: go test ./... -coverpkg=./old/...\n"
              "      - run: go test ./... -coverpkg=./x/... # repo-lint: ignore one-off experiment\n")
        self.assertEqual(lint(make({".github/workflows/ci.yml": wf}))[0], 0)


    # ---- R12 ----
    def r12(self, files, **kw):
        code, out = lint(make(files, harness=False, **kw))
        return code, [l for l in out.splitlines() if l.startswith("error [R12]")], out

    def test_r12_incident_scaffold_without_any_guide(self):
        # the incident: new-service.sh told a human to write the guide; 14 services never got CLAUDE.md/AGENTS.md
        code, found, out = self.r12({"INCIDENTS.md": "x\n", "HARNESS.md": "x\n"})
        self.assertEqual(code, 1, out)
        self.assertEqual(found, ["error [R12] CLAUDE.md: CLAUDE.md is missing", "error [R12] AGENTS.md: AGENTS.md is missing"])
        self.assertIn("WHY:", out)
        self.assertIn("FIX:", out)
        self.assertIn("ln -s CLAUDE.md AGENTS.md", out)

    def test_r12_green_with_symlinked_guide_and_both_logs(self):
        code, found, out = self.r12(dict(HARNESS_FILES))
        self.assertEqual((code, found), (0, []), out)

    def test_r12_reverse_symlink_direction_is_accepted(self):
        files = dict(HARNESS_FILES, **{"AGENTS.md": GUIDE, "CLAUDE.md": Link("AGENTS.md")})
        code, found, out = self.r12(files)
        self.assertEqual((code, found), (0, []), out)

    def test_r12_two_regular_guide_files_drift(self):
        code, found, out = self.r12(dict(HARNESS_FILES, **{"AGENTS.md": GUIDE}))
        self.assertEqual(code, 1, out)
        self.assertEqual(found, ["error [R12] AGENTS.md: CLAUDE.md and AGENTS.md are two separate regular files"])
        self.assertIn("merge any content unique to AGENTS.md into CLAUDE.md", out)

    def test_r12_only_agents_md_missing_names_the_symlink_fix(self):
        files = dict(HARNESS_FILES)
        del files["AGENTS.md"]
        code, found, out = self.r12(files)
        self.assertEqual(found, ["error [R12] AGENTS.md: AGENTS.md is missing"], out)
        self.assertIn("FIX: `ln -s CLAUDE.md AGENTS.md` (git mode 120000)", out)

    def test_r12_symlink_to_another_file_or_symlink_pair(self):
        files = dict(HARNESS_FILES, **{"AGENTS.md": Link("README.md"), "README.md": "x\n"})
        code, found, out = self.r12(files)
        self.assertEqual(found, ["error [R12] AGENTS.md: AGENTS.md is a symlink to `README.md`, not to CLAUDE.md"], out)
        files = dict(HARNESS_FILES, **{"CLAUDE.md": Link("AGENTS.md")})
        code, found, out = self.r12(files)
        self.assertEqual(code, 1, out)
        self.assertIn("both symlinks", found[0])

    def test_r12_incidents_and_harness_md_missing(self):
        files = {k: v for k, v in HARNESS_FILES.items() if k not in ("INCIDENTS.md", "HARNESS.md")}
        code, found, out = self.r12(files)
        self.assertEqual(found, ["error [R12] INCIDENTS.md: INCIDENTS.md is missing",
                                 "error [R12] HARNESS.md: HARNESS.md is missing"], out)

    def test_r12_guide_without_version_marker(self):
        code, found, out = self.r12(dict(HARNESS_FILES, **{"CLAUDE.md": "# CLAUDE.md\nno marker\n"}))
        self.assertEqual(found, ["error [R12] CLAUDE.md: the guide has no `harness-template: v<N>` marker"], out)
        # migrate_v4.py writes an HTML-comment marker when the guide had none: that counts
        code, found, out = self.r12(dict(HARNESS_FILES, **{"CLAUDE.md": "# x\n\n<!-- harness-template: v4 -->\n"}))
        self.assertEqual((code, found), (0, []), out)
        # the marker is read through the symlink, from the real file
        files = dict(HARNESS_FILES, **{"AGENTS.md": "# x\nnothing\n", "CLAUDE.md": Link("AGENTS.md")})
        code, found, out = self.r12(files)
        self.assertEqual(found, ["error [R12] AGENTS.md: the guide has no `harness-template: v<N>` marker"], out)

    TPL_WF = {".github/workflows/ci.yml.template": "name: CI\non: push\njobs:\n  t:\n    runs-on: x\n    steps:\n      - run: true\n"}

    def test_r12_template_mode_checks_the_template_and_its_scaffold_guide(self):
        # red: the template repository with no guide of its own and no CLAUDE.md.template
        code, found, out = self.r12(dict(self.TPL_WF, **{"INCIDENTS.md": "x\n", "HARNESS.md": "x\n"}))
        self.assertEqual(code, 1, out)
        self.assertEqual(found, ["error [R12] CLAUDE.md: CLAUDE.md is missing", "error [R12] AGENTS.md: AGENTS.md is missing",
                                 "error [R12] CLAUDE.md.template: the template ships no CLAUDE.md.template"], out)
        # red: a CLAUDE.md.template without the marker would scaffold unversioned services
        code, found, out = self.r12(dict(self.TPL_WF, **HARNESS_FILES, **{"CLAUDE.md.template": "# {{SERVICE_REPO}}\n"}))
        self.assertEqual(found, ["error [R12] CLAUDE.md.template: CLAUDE.md.template has no `harness-template: v<N>` marker"], out)
        # green
        code, found, out = self.r12(dict(self.TPL_WF, **HARNESS_FILES, **{"CLAUDE.md.template": GUIDE}))
        self.assertEqual((code, found), (0, []), out)

    def test_r12_service_repo_needs_no_claude_md_template(self):
        code, found, out = self.r12(dict(HARNESS_FILES, **{".github/workflows/ci.yml": self.TPL_WF[".github/workflows/ci.yml.template"]}))
        self.assertEqual((code, found), (0, []), out)

    def test_r12_this_template_repository_passes_its_own_rule(self):
        root = os.path.abspath(os.path.join(os.path.dirname(LINT), "..", ".."))
        if not os.path.isfile(os.path.join(root, "CLAUDE.md.template")):
            self.skipTest("not running inside warehouse-harness-template")
        code, out = lint(root)
        self.assertNotIn("[R12]", out)

    # ---- R13: every CI dependency is pinned (actions by SHA, tools by version or hash) ----------------
    CHECKOUT = "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7"

    def r13(self, files, **kw):
        code, out = lint(make(files, **kw))
        return code, [l for l in out.splitlines() if l.startswith("error [R13]")], out

    def wf(self, *steps):
        """A one-job workflow (6-space step layout): the SHA-pinned checkout at line 7, then the given step lines."""
        return ("name: CI\non: push\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n"
                f"      - uses: {self.CHECKOUT}\n" + "".join(s + "\n" for s in steps))

    def test_r13_incident_tag_pinned_actions_spectral_and_govulncheck_latest(self):
        # customer-payments' develop on 2026-12-02: the shapes the template rendered into 39 services
        wf = self.wf("      - uses: actions/setup-go@v7.1.0",
                     "      - uses: golangci/golangci-lint-action@v9",
                     "      - run: npm install -g @stoplight/spectral-cli",
                     "      - run: go install golang.org/x/vuln/cmd/govulncheck@latest")
        code, found, out = self.r13({".github/workflows/ci.yml": wf})
        self.assertEqual(code, 1, out)
        self.assertEqual(found, [
            "error [R13] .github/workflows/ci.yml:8: `actions/setup-go` is pinned to `v7.1.0` (a tag or a branch), "
            "not to a 40-hex commit",
            "error [R13] .github/workflows/ci.yml:9: `golangci/golangci-lint-action` is pinned to `v9` (a tag or a "
            "branch), not to a 40-hex commit",
            "error [R13] .github/workflows/ci.yml:10: `npm install -g @stoplight/spectral-cli` installs "
            "`@stoplight/spectral-cli` without a version",
            "error [R13] .github/workflows/ci.yml:11: `go install golang.org/x/vuln/cmd/govulncheck@latest` installs "
            "`golang.org/x/vuln/cmd/govulncheck` at `latest`, not a release",
        ], out)
        self.assertEqual(out.count("WHY:"), 4, out)
        self.assertIn("FIX:", out)
        self.assertIn("npm ci --prefix apis/tooling", out)      # the FIX names the locked install
        # the same job pinned (order-management's develop): nothing to report
        wf = self.wf("      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7",
                     "      - uses: golangci/golangci-lint-action@ba0d7d2ec06a0ea1cb5fa41b2e4a3ab91d21278a # v9",
                     "      - run: npm ci --prefix apis/tooling",
                     "      - run: go install golang.org/x/vuln/cmd/govulncheck@v1.10.0")
        self.assertEqual(self.r13({".github/workflows/ci.yml": wf})[:2], (0, []))

    def test_r13_uses_ref_shapes(self):
        # no ref, a branch, a short SHA, a tag (with or without a comment): findings. A 40-hex pin (also on a
        # sub-action path), a local action, a container image, an expression, a comment, an ignore marker: not.
        wf = self.wf("      - uses: actions/setup-go",
                     "      - uses: actions/setup-go@main",
                     "      - uses: actions/setup-go@d8cbb80",
                     "      - uses: actions/setup-go@v7.1.0 # the version, for the reader",
                     "      - uses: github/codeql-action/init@915412ff23e8b7659517e607487dbeae018f2934 # v4",
                     "      - uses: ./.github/actions/local",
                     "      - uses: docker://alpine:3.20",
                     "      - uses: actions/setup-go@${{ env.PIN }}",
                     "      # - uses: actions/setup-go@v7   (commented out)",
                     "      - uses: actions/setup-go@v7 # repo-lint: ignore the platform team moves this pin weekly")
        code, found, out = self.r13({".github/workflows/ci.yml": wf})
        self.assertEqual(code, 1, out)
        self.assertEqual(found, [
            "error [R13] .github/workflows/ci.yml:8: `actions/setup-go` has no ref",
            "error [R13] .github/workflows/ci.yml:9: `actions/setup-go` is pinned to `main` (a tag or a branch), "
            "not to a 40-hex commit",
            "error [R13] .github/workflows/ci.yml:10: `actions/setup-go` is pinned to `d8cbb80` (a tag or a branch), "
            "not to a 40-hex commit",
            "error [R13] .github/workflows/ci.yml:11: `actions/setup-go` is pinned to `v7.1.0` (a tag or a branch), "
            "not to a 40-hex commit",
        ], out)

    def test_r13_template_repository_reads_the_yml_template_too(self):
        # ci.yml.template IS the CI every new service gets: a tag pin there is 39 red repos later
        tpl = "name: CI\non: push\njobs:\n  t:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@v7\n      - run: true\n"
        files = {".github/workflows/ci.yml.template": tpl, ".github/workflows/selftest.yml": self.wf("      - run: true")}
        code, found, out = self.r13(files)
        self.assertEqual(found, ["error [R13] .github/workflows/ci.yml.template:7: `actions/checkout` is pinned to "
                                 "`v7` (a tag or a branch), not to a 40-hex commit"], out)

    def test_r13_unversioned_tool_installs_in_run_steps(self):
        wf = self.wf("      - run: npm i -g spectral-cli",
                     "      - run: npm install --global @stoplight/spectral-cli@latest",
                     "      - run: sudo npm install -g spectral-cli@7.0.0 typespec@latest",
                     "      - run: npx -y @stoplight/spectral-cli lint apis/openapi.yaml",
                     "      - run: npx --package=@stoplight/spectral-cli spectral lint",
                     "      - run: go run golang.org/x/vuln/cmd/govulncheck@master",
                     "      - run: pip3 install pyyaml",
                     "      - run: |",
                     "          python3 -m pip install \\",
                     "            --no-cache-dir \\",
                     "            schemathesis")
        code, found, out = self.r13({".github/workflows/ci.yml": wf})
        self.assertEqual(code, 1, out)
        self.assertEqual(found, [
            "error [R13] .github/workflows/ci.yml:8: `npm install -g spectral-cli` installs `spectral-cli` without a version",
            "error [R13] .github/workflows/ci.yml:9: `npm install -g @stoplight/spectral-cli@latest` installs "
            "`@stoplight/spectral-cli` without a version",
            "error [R13] .github/workflows/ci.yml:10: `npm install -g typespec@latest` installs `typespec` without a version",
            "error [R13] .github/workflows/ci.yml:11: `npx @stoplight/spectral-cli` without a version: "
            "`@stoplight/spectral-cli` is in no package.json or package-lock.json of this repository, so npx fetches "
            "whatever the registry serves",
            "error [R13] .github/workflows/ci.yml:12: `npx @stoplight/spectral-cli` without a version: "
            "`@stoplight/spectral-cli` is in no package.json or package-lock.json of this repository, so npx fetches "
            "whatever the registry serves",
            "error [R13] .github/workflows/ci.yml:13: `go run golang.org/x/vuln/cmd/govulncheck@master` installs "
            "`golang.org/x/vuln/cmd/govulncheck` at `master`, not a release",
            "error [R13] .github/workflows/ci.yml:14: `pip install` without hashes or a requirements file",
            "error [R13] .github/workflows/ci.yml:16: `pip install` without hashes or a requirements file",
        ], out)
        # the pinned counterparts: an exact version, a locked `npm ci`, a release, a package path of this module
        # (go.mod pins it), hash-pinned pip, a requirements file
        wf = self.wf("      - run: npm install -g @stoplight/spectral-cli@6.17.1",
                     "      - run: npm ci --prefix apis/tooling",
                     "      - run: npm install",
                     "      - run: npx @stoplight/spectral-cli@6.17.1 lint apis/openapi.yaml",
                     "      - run: go install golang.org/x/vuln/cmd/govulncheck@v1.10.0",
                     "      - run: go install ./cmd/api",
                     "      - run: go run ./tools/gen/main.go",
                     "      - run: python3 -m pip install --require-hashes -r .github/requirements/chart-tests.txt",
                     "      - run: pip install --hash=sha256:0000 pyyaml")
        self.assertEqual(self.r13({".github/workflows/ci.yml": wf})[:2], (0, []))

    def test_r13_npx_local_binary_from_the_lockfile_is_not_an_install(self):
        # order-management's drift/web jobs: `npm ci` in web/, then `npx tsc -b` / `npx knip`. typescript is declared
        # (local binary, fine); knip is in no manifest of the repo, so npx fetches it unversioned: a true finding.
        # A package that only a lockfile provides (webpack) is local too; a step whose working-directory the repo
        # does not have (a frontend created after the scaffold), another repo's checkout or an expression cannot be
        # judged and is skipped.
        web = {"name": "web", "devDependencies": {"typescript": "~6.0.2"}}
        web_lock = {"name": "web", "packages": {"": {}, "node_modules/typescript": {
            "version": "6.0.3", "bin": {"tsc": "bin/tsc", "tsserver": "bin/tsserver"}}}}
        docs_lock = {"name": "docs", "packages": {"": {}, "node_modules/webpack": {"version": "5.0.0"}}}
        wf = self.wf("      - run: npm ci",
                     "        working-directory: web",
                     "      - run: npx tsc -b",
                     "        working-directory: web",
                     "      - run: npx tsserver --diagnostics",
                     "        working-directory: web",
                     "      - run: npx knip --no-exit-code",
                     "        working-directory: web",
                     "      - run: npx vite build",
                     "        working-directory: web",
                     "      - run: npx webpack",
                     "        working-directory: docs",
                     "      - run: npx tsc -b",
                     "        working-directory: ui/web",
                     "      - run: npx prettier --check .",
                     "        working-directory: ${{ matrix.dir }}",
                     "      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7",
                     "        with:",
                     "          repository: IQVO/warehouse-ui-kit",
                     "          path: warehouse-ui-kit",
                     "      - run: npx tsc -b",
                     "        working-directory: warehouse-ui-kit")
        files = {".github/workflows/ci.yml": wf, "web/package.json": web, "web/package-lock.json": web_lock,
                 "docs/package-lock.json": docs_lock}
        code, found, out = self.r13(files)
        self.assertEqual(found, [
            "error [R13] .github/workflows/ci.yml:14: `npx knip` without a version: `knip` is in no package.json or "
            "package-lock.json of this repository, so npx fetches whatever the registry serves",
            "error [R13] .github/workflows/ci.yml:16: `npx vite` without a version: `vite` is in no package.json or "
            "package-lock.json of this repository, so npx fetches whatever the registry serves",
        ], out)
        # knip declared in web/package.json: `npm ci` installs it, npx runs the locked binary
        files["web/package.json"] = {"name": "web", "devDependencies": {"typescript": "~6.0.2", "knip": "6.50.0"}}
        code, found, out = self.r13(files)
        self.assertEqual(found, ["error [R13] .github/workflows/ci.yml:16: `npx vite` without a version: `vite` is in "
                                 "no package.json or package-lock.json of this repository, so npx fetches whatever the "
                                 "registry serves"], out)
        # without the lockfile the bin name `tsc` is not known to be local (only the package `typescript` is declared)
        del files["web/package-lock.json"]
        code, found, out = self.r13(files)
        self.assertEqual([l.split(":")[1] for l in found], ["10", "12", "16"], out)

    def test_r13_comments_names_and_ignore_markers_are_not_installs(self):
        wf = self.wf("      # - run: npm install -g @stoplight/spectral-cli   (the pre-2026-12 shape)",
                     "      - name: Replaces npm install -g @stoplight/spectral-cli with the locked install",
                     "        run: npm ci --prefix apis/tooling",
                     "      - name: Legacy install kept until the next roll-out",
                     "        run: | # repo-lint: ignore removed with the Spectral roll-out",
                     "          npm install -g @stoplight/spectral-cli",
                     "      - run: |",
                     "          set -euo pipefail",
                     "          # npm install -g @stoplight/spectral-cli",
                     "          npm ci --prefix apis/tooling")
        code, out = lint(make({".github/workflows/ci.yml": wf}))
        self.assertEqual((code, out.splitlines()[-1]), (0, "repo-lint: 0 error(s)"), out)

    def test_r13_unknown_layout_still_reads_run_steps(self):
        # a workflow the 6-space job reader does not recognise: the run: steps are still judged from the root
        wf = ("name: CI\non: push\njobs:\n    t:\n        runs-on: x\n        steps:\n"
              "            - uses: actions/checkout@v7\n"
              "            - run: go install golang.org/x/vuln/cmd/govulncheck@latest\n")
        code, found, out = self.r13({".github/workflows/ci.yml": wf})
        self.assertEqual(found, [
            "error [R13] .github/workflows/ci.yml:7: `actions/checkout` is pinned to `v7` (a tag or a branch), not "
            "to a 40-hex commit",
            "error [R13] .github/workflows/ci.yml:8: `go install golang.org/x/vuln/cmd/govulncheck@latest` installs "
            "`golang.org/x/vuln/cmd/govulncheck` at `latest`, not a release",
        ], out)

    def test_r13_this_template_repository_passes_its_own_rule(self):
        # ci.yml.template IS the CI every new service gets: what the template renders must be pinned by construction
        root = os.path.abspath(os.path.join(os.path.dirname(LINT), "..", ".."))
        if not os.path.isfile(os.path.join(root, "CLAUDE.md.template")):
            self.skipTest("not running inside warehouse-harness-template")
        code, out = lint(root)
        self.assertNotIn("[R13]", out)

    # ---- R14 (always on) ----
    GO_BASE = {"go.mod": "module x\n", "internal/domain/a/a.go": "package a\n"}
    GO_FUZZ = {"internal/domain/a/a_fuzz_test.go":
                   "package a\nimport \"testing\"\nfunc FuzzParse(f *testing.F) { f.Fuzz(func(t *testing.T, s string) {}) }\n",
               "internal/domain/a/a_prop_test.go":
                   "package a\nimport (\"testing\"; \"pgregory.net/rapid\")\n"
                   "func TestAProp(t *testing.T) { rapid.Check(t, func(t *rapid.T) {}) }\n"}
    CI_PF = {".github/workflows/ci.yml": "name: CI\non: push\njobs:\n  prop-fuzz:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make prop\n",
             ".github/workflows/fuzz-nightly.yml": "name: n\non: workflow_dispatch\njobs:\n  f:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make prop\n"}

    def test_r14_service_without_fuzz_or_property_tests_fails_without_any_flag(self):
        root = make(dict(self.GO_BASE, **{"internal/domain/a/a_test.go": "package a\nimport \"testing\"\nfunc TestA(t *testing.T) {}\n"}))
        code, out = lint(root)
        self.assertEqual(code, 1)
        self.assertIn("no native fuzz test", out)
        self.assertIn("no property-based test", out)

    def test_r14_fuzz_rapid_and_ci_wiring_satisfy_the_rule(self):
        code, out = lint(make(dict(self.GO_BASE, **self.GO_FUZZ, **self.CI_PF)))
        self.assertNotIn("[R14]", out)

    def test_r14_state_machine_form_counts_as_a_property_test(self):
        files = dict(self.GO_BASE, **self.CI_PF)
        files["internal/domain/a/a_fuzz_test.go"] = "package a\nimport \"testing\"\nfunc FuzzParse(f *testing.F) {}\n"
        files["internal/domain/a/a_prop_test.go"] = ("package a\nfunc x() { t.Repeat(map[string]func(*rapid.T){\"a\": "
                                                       "func(t *rapid.T) {}}) }\n")
        code, out = lint(make(files))
        self.assertNotIn("[R14]", out)

    def test_r14_missing_prop_fuzz_job_and_nightly_are_findings(self):
        files = dict(self.GO_BASE, **self.GO_FUZZ)
        files[".github/workflows/ci.yml"] = "name: CI\non: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"
        code, out = lint(make(files))
        self.assertIn("no `prop-fuzz` job", out)
        self.assertIn("no `fuzz-nightly.yml`", out)

    def test_r14_node_app_needs_fast_check_and_prop_tests(self):
        pj = '{"devDependencies": {"vitest": "1"}}'
        code, out = lint(make(dict({"package.json": pj}, **self.CI_PF)))
        self.assertIn("no fast-check property tests", out)
        pj = '{"devDependencies": {"vitest": "1", "fast-check": "1", "@fast-check/vitest": "1"}}'
        code, out = lint(make(dict({"package.json": pj, "src/a.prop.test.ts": "x"}, **self.CI_PF)))
        self.assertNotIn("[R14]", out)

    def test_r14_python_project_needs_hypothesis_properties(self):
        base = dict({"tests/test_a.py": "x = 1\n"}, **self.CI_PF)
        code, out = lint(make(base))
        self.assertIn("no Hypothesis property tests", out)
        code, out = lint(make(dict(base, **{"tests/test_properties.py": "from hypothesis import given\n"})))
        self.assertNotIn("[R14]", out)

    def test_r14_non_service_repo_is_exempt(self):
        code, out = lint(make({"README.md": "x\n"}))
        self.assertNotIn("[R14]", out)

    def test_r14_require_pbt_flag_is_still_accepted(self):
        code, out = lint(make({"README.md": "x\n"}), "--require-pbt")
        self.assertNotIn("[R14]", out)


    # ---- R15: ci-gate stays honest ----------------------------------------------------------------------
    GATE_WF = """
        name: CI
        on: push
        jobs:
          lint:
            runs-on: x
            steps:
              - run: true
          test:
            runs-on: x
            steps:
              - run: true
          ci-gate:
            runs-on: x
            if: always()
            needs:
              - lint
              - test
            steps:
              - run: true
          docker-publish:
            runs-on: x
            needs: [ci-gate]
            if: github.event_name == 'push' && github.ref == 'refs/heads/main'
            steps:
              - run: true
          release:
            runs-on: x
            needs: [docker-publish]
            if: github.event_name == 'push' && github.ref == 'refs/heads/main'
            steps:
              - run: true
    """

    def r15(self, wf):
        code, out = lint(make({".github/workflows/ci.yml": wf}))
        return code, [l for l in out.splitlines() if l.startswith("error [R15]")], out

    def test_r15_complete_gate_is_green(self):
        code, found, out = self.r15(self.GATE_WF)
        self.assertEqual((code, found), (0, []), out)

    def test_r15_a_job_left_out_of_the_gate(self):
        wf = self.GATE_WF.replace("          test:\n", "          test:\n").replace(
            "              - lint\n              - test\n", "              - lint\n")
        code, found, out = self.r15(wf)
        self.assertEqual(code, 1, out)
        self.assertEqual(len(found), 1, out)
        self.assertIn("does not need `test`", found[0])
        self.assertIn("WHY:", out)
        self.assertIn("FIX:", out)

    def test_r15_publish_job_that_skips_the_gate(self):
        wf = self.GATE_WF.replace("needs: [ci-gate]", "needs: [lint]")
        code, found, out = self.r15(wf)
        self.assertEqual(code, 1, out)
        self.assertIn("publish job `docker-publish` does not wait for `ci-gate`", found[0])

    def test_r15_publish_job_behind_another_publish_job_is_fine(self):
        code, found, out = self.r15(self.GATE_WF)   # release needs docker-publish only
        self.assertEqual(found, [], out)

    def test_r15_without_a_ci_gate_job_nothing_is_checked(self):
        wf = "name: CI\non: push\njobs:\n  lint:\n    runs-on: x\n    steps:\n      - run: true\n"
        code, found, out = self.r15(wf)
        self.assertEqual((code, found), (0, []), out)

    def test_r15_inline_and_scalar_needs_forms(self):
        wf = self.GATE_WF.replace("            needs:\n              - lint\n              - test\n",
                                  "            needs: [lint, test]\n")
        self.assertEqual(self.r15(wf)[1], [])
        wf2 = self.GATE_WF.replace("needs: [ci-gate]", "needs: ci-gate")
        self.assertEqual(self.r15(wf2)[1], [])


if __name__ == "__main__":
    unittest.main(verbosity=1)
