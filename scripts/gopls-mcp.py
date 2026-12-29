"""Run the project's official gopls stdio server from the actual Go module."""
import os
from pathlib import Path

root = Path(__file__).resolve().parents[1]
binary = root / ".tools" / "bin" / ("gopls.exe" if os.name == "nt" else "gopls")
os.chdir(root / "modules" / "operator")
os.execv(binary, [str(binary), "mcp"])
