#!/usr/bin/env python3
"""Try deliberate mistakes: does a test notice each of them?

    python3 scripts/try-mistakes.py <repo> <mistakes.json> <package>...

<repo> has working code. mistakes.json is a list of
    {"name": "...", "file": "internal/x/y.go", "old": "...", "new": "..."}
where "old" is in the file exactly once. Packages are as for go test.

Nothing runs in <repo> itself: each mistake is made in a copy of its own in the temporary
folder, and first the tests have to pass in such a copy without any mistake. A copy has no .git,
no .claude, and no symbolic link.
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


def go(folder, *args):
    # No setting from outside of the copy: a workspace or a flag could lead back to <repo>.
    env = dict(os.environ, GOMAXPROCS="2", GOWORK="off", GOFLAGS="", GOENV="off")
    return subprocess.run(["go", *args], cwd=folder, env=env, capture_output=True, text=True)


def outside(copy, packages):
    """Returns what is wrong if go would test something that is not in the copy."""
    r = go(copy, "list", "-f", "{{.Dir}}", *packages)
    if r.returncode != 0:
        return r.stderr
    folders = r.stdout.splitlines()
    return "\n".join(f for f in folders if not Path(f).resolve().is_relative_to(copy)) or ("" if folders else "no package")


def go_test(copy, packages):
    """Tests only what is in the copy. A mistake can change where a package is, so this looks each time."""
    if why := outside(copy, packages):
        return None, "These packages are not in the copy:\n" + why
    r = go(copy, "test", "-failfast", "-timeout=120s", *packages)
    return r.returncode, r.stdout + r.stderr


def copy_of(repo, tmp):
    def left_out(folder, names):
        return [n for n in names if n in (".git", ".claude") or (Path(folder) / n).is_symlink()]

    copy = Path(tmp).resolve() / "repo"
    shutil.copytree(repo, copy, ignore=left_out)
    return copy


def attempt(repo, packages, mistake):
    """Returns the result, and which tests failed or why the mistake was not tried."""
    with tempfile.TemporaryDirectory(prefix="mistake-") as tmp:
        copy = copy_of(repo, tmp)
        file = (copy / mistake["file"]).resolve()
        if not file.is_relative_to(copy) or not file.is_file():
            return "NOT TRIED", f"there is no file {mistake['file']} in the copy"
        text = file.read_text()
        if (n := text.count(mistake["old"])) != 1:
            return "NOT TRIED", f'"old" is there {n} times'
        file.write_text(text.replace(mistake["old"], mistake["new"]))
        code, out = go_test(copy, packages)
    if code is None:
        return "NOT TRIED", out
    if code == 0:
        return "SURVIVES", ""
    failed = sorted(set(re.findall(r"^--- FAIL: (\S+)", out, re.M)))
    if "[build failed]" in out or "[setup failed]" in out or not failed:
        return "NOT TRIED", "\n".join(out.splitlines()[:5])
    return "noticed", " ".join(failed)


def main():
    if len(sys.argv) < 4:
        sys.exit(__doc__)
    repo, packages = Path(sys.argv[1]).resolve(), sys.argv[3:]
    mistakes = json.loads(Path(sys.argv[2]).read_text())
    with tempfile.TemporaryDirectory(prefix="mistake-") as tmp:
        code, out = go_test(copy_of(repo, tmp), packages)
    if code is None:
        sys.exit(out)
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
