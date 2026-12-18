"""Run Studio's real project panel with Pineford controls, without editing Studio."""
import json
from pathlib import Path
import subprocess
import tempfile

root = Path(__file__).resolve().parent
if __name__ == "__main__":
    studio = Path(subprocess.check_output(
        ["go", "list", "-f", "{{.Dir}}", "github.com/trogonengine/editor/studio"],
        text=True, cwd=root).strip())
    with tempfile.TemporaryDirectory() as folder:
        overlay = Path(folder) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {
            str(studio / "pineford_test.go"): str(root / "testdata/panel_test.go")}}))
        subprocess.run(["go", "test", "-overlay=" + str(overlay), "-v", "-count=1",
                        "-run", "^TestPinefordPanel$", "github.com/trogonengine/editor/studio"],
                       check=True, cwd=root)
