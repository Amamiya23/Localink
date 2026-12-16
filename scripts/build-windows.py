# /// script
# dependencies = ["resvg-py==0.5.0"]
# ///
"""Build with size-specific Windows resources using the pinned MyGo CLI."""

import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

from resvg_py import svg_to_bytes


BRAND = Path("assets/brand")
SIZES = (16, 20, 24, 30, 32, 36, 40, 48, 64, 80, 96, 128, 256)


def render_icons(work):
    for size in SIZES:
        source = BRAND / "localink-app-icon.svg"
        if size <= 48:
            variant = size if size <= 24 else 32
            source = BRAND / "windows" / f"{variant}.svg"
        png = svg_to_bytes(svg_path=str(source), width=size, height=size)
        (work / f"{size}.png").write_bytes(png)


def build(work):
    # MyGo beta.13 shares iconImages between PE resources and NSIS.
    # Use a temporary workspace to leave the read-only module cache intact.
    directory = subprocess.check_output(
        ["go", "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo"], text=True
    )
    module = work / "mygo"
    shutil.copytree(directory.strip(), module, copy_function=shutil.copyfile)
    original = module / "cmd/mygo/icon.go"
    code = original.read_text(encoding="utf-8")
    sizes = "var windowsIconSizes = []int{16, 24, 32, 48, 64, 128, 256}"
    start = code.index("img, err := png.Decode", code.index("func iconImages("))
    end = code.index("renderedIcon.sum, renderedIcon.images =", start)
    if sizes not in code:
        raise RuntimeError("MyGo icon sizes changed. Review Windows resource generation.")
    code = code[:start] + '''images := make([][]byte, len(windowsIconSizes))
    for i, size := range windowsIconSizes {
        data, err := os.ReadFile(os.Getenv("LOCALINK_ICONS") + fmt.Sprintf("/%d.png", size))
        if err != nil { return nil, err }
        images[i] = data
    }
    ''' + code[end:]
    code = code.replace(sizes, "var windowsIconSizes = []int{" + ", ".join(map(str, SIZES)) + "}")
    code = code.replace('import (', 'import (\n\t"os"', 1)
    original.write_text(code, encoding="utf-8")
    subprocess.run(["go", "work", "init", Path.cwd(), module], cwd=work, check=True)
    os.environ["GOWORK"] = str(work / "go.work")
    os.environ["LOCALINK_ICONS"] = str(work)
    return subprocess.call(["go", "tool", "mygo", "build", *sys.argv[1:]])


if __name__ == "__main__":
    os.environ["CGO_ENABLED"] = "0"
    with tempfile.TemporaryDirectory() as temp:
        render_icons(Path(temp))
        sys.exit(build(Path(temp)))
