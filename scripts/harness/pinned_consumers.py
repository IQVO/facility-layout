#!/usr/bin/env python3
"""Name the fleet repos that pin this repo's API specs (spec-breaking job, best effort).

Reads contracts/pinned.json at each sibling repo's develop through `gh api` and writes
`rest=<repo,...>` and `events=<repo,...>` to $GITHUB_OUTPUT, so the breaking-change gate can
say WHICH consumers a change would break. The lookup is advice, never a gate: any failure
prints a notice and writes empty lists, and the gate still runs with its generic message.

Env: PRODUCER (owner/repo of this repo), GITHUB_OUTPUT, GH_TOKEN (for gh).
"""
import concurrent.futures
import json
import os
import re
import subprocess

REPO_NAME = re.compile(r"[A-Za-z0-9._-]+")


def gh(*args):
    return subprocess.run(["gh", "api", *args], capture_output=True, text=True, timeout=60)


def parse_pins(raw, producer):
    """The pins in a consumer's pinned.json that point at `producer`; [] when unreadable."""
    try:
        return [p for p in json.loads(raw).get("pins", []) if p.get("repo") == producer]
    except (ValueError, AttributeError):
        return []


def classify(repo, pins):
    """-> (kind, repo) pairs, kind in {'rest', 'events'}, from the pinned file's basename."""
    found = set()
    if not REPO_NAME.fullmatch(repo):
        return found
    for pin in pins:
        base = os.path.basename(str(pin.get("path", "")))
        if base.startswith("openapi"):
            found.add(("rest", repo))
        elif base.startswith("asyncapi"):
            found.add(("events", repo))
    return found


def pins_of(org, producer, repo):
    out = gh("-H", "Accept: application/vnd.github.raw",
             f"repos/{org}/{repo}/contents/contracts/pinned.json?ref=develop")
    return repo, ([] if out.returncode != 0 else parse_pins(out.stdout, producer))


def lookup(producer):
    org = producer.split("/")[0]
    listing = gh("--paginate", f"orgs/{org}/repos?per_page=100",
                 "--jq", ".[] | select(.archived | not) | .name")
    if listing.returncode != 0:
        raise RuntimeError(listing.stderr.strip() or "repo listing failed")
    rest, events = set(), set()
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        for repo, found in pool.map(lambda r: pins_of(org, producer, r), listing.stdout.split()):
            for kind, name in classify(repo, found):
                (rest if kind == "rest" else events).add(name)
    return rest, events


def main():
    try:
        rest, events = lookup(os.environ["PRODUCER"])
    except Exception as exc:  # the lookup is advice, never a gate
        print(f"::notice::consumer lookup unavailable ({exc}); the gate still runs with a generic message")
        rest, events = set(), set()
    with open(os.environ["GITHUB_OUTPUT"], "a") as out:
        out.write(f"rest={','.join(sorted(rest))}\nevents={','.join(sorted(events))}\n")
    print("REST pinners:", sorted(rest), "| event pinners:", sorted(events))


if __name__ == "__main__":
    main()
