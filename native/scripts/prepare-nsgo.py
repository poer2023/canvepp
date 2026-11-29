"""Stage the pinned NSGo SDK and its Canvepp desktop patches."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

project = Path(__file__).resolve().parents[1]
work = Path(sys.argv[1]).resolve()
work.mkdir(parents=True, exist_ok=True)
module = json.loads(subprocess.check_output(
    ["go", "list", "-m", "-json", "github.com/nsgo-dev/nsgo"],
    cwd=project,
))
if module["Version"] != "v0.4.0" or "Replace" in module:
    raise SystemExit("The NSGo desktop patches require the pinned v0.4.0 SDK.")
sdk = work / "nsgo"
shutil.copytree(module["Dir"], sdk)
for directory, _, _ in os.walk(sdk):
    path = Path(directory)
    path.chmod(path.stat().st_mode | 0o200)
for patch in sorted((project / "patches").glob("nsgo-*.patch")):
    subprocess.run(["git", "apply", str(patch)], cwd=sdk, check=True)

mod = work / "canvepp.mod"
shutil.copyfile(project / "go.mod", mod)
shutil.copyfile(project / "go.sum", mod.with_suffix(".sum"))
subprocess.run(
    ["go", "mod", "edit", f"-modfile={mod}", f"-replace=github.com/nsgo-dev/nsgo={sdk}"],
    cwd=project,
    check=True,
)
print(mod)
