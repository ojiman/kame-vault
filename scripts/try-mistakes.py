#!/usr/bin/env python3
"""Try deliberate mistakes: does a test notice each of them?

    python3 scripts/try-mistakes.py <repo> <mistakes.json> <package>...

<repo> has working code. mistakes.json is a list of
    {"name": "...", "file": "internal/x/y.go", "old": "...", "new": "..."}
where "old" is in the file exactly once. Each mistake is made in its own copy of <repo> in
the temporary folder, so <repo> itself does not change. Packages are as for go test.
"""
import concurrent.futures as futures
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

WORKERS = 6


def go_test(folder, packages):
    env = dict(os.environ, GOMAXPROCS="2")
    r = subprocess.run(["go", "test", "-failfast", "-timeout=120s", *packages], cwd=folder, env=env, capture_output=True, text=True)
    return r.returncode, r.stdout + r.stderr


def attempt(repo, packages, mistake):
    """Returns the result, and which tests failed or why the mistake was not tried."""
    with tempfile.TemporaryDirectory(prefix="mistake-") as tmp:
        copy = Path(tmp) / "repo"
        shutil.copytree(repo, copy, ignore=shutil.ignore_patterns(".git", ".claude"))
        file = copy / mistake["file"]
        text = file.read_text()
        if (n := text.count(mistake["old"])) != 1:
            return "NOT TRIED", f'"old" is there {n} times'
        file.write_text(text.replace(mistake["old"], mistake["new"]))
        code, out = go_test(copy, packages)
    if code == 0:
        return "SURVIVES", ""
    failed = sorted(set(re.findall(r"^--- FAIL: (\S+)", out, re.M)))
    if "[build failed]" in out or "[setup failed]" in out or not failed:
        return "NOT TRIED", "\n".join(out.splitlines()[:5])
    return "noticed", " ".join(failed)


def main():
    if len(sys.argv) < 4:
        sys.exit(__doc__)
    repo, packages = Path(sys.argv[1]), sys.argv[3:]
    mistakes = json.loads(Path(sys.argv[2]).read_text())
    code, out = go_test(repo, packages)
    if code != 0:
        sys.exit("The tests have to pass before any mistake:\n" + out)
    bad = 0
    with futures.ThreadPoolExecutor(WORKERS) as pool:
        for m, (result, why) in zip(mistakes, pool.map(lambda m: attempt(repo, packages, m), mistakes)):
            bad += result != "noticed"
            print(f"{result:9} {m['name']}: {why}", flush=True)
    print(f"{len(mistakes) - bad} of {len(mistakes)} noticed")
    sys.exit(bad > 0)


if __name__ == "__main__":
    main()
