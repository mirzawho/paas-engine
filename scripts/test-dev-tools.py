"""Exercise the optional installer with real Go metadata and no network installs."""
from pathlib import Path
import shlex
import subprocess
import sys
import tempfile
import unittest


MODULE = Path(__file__).resolve().parents[1] / "modules" / "operator"
KIND = "sigs.k8s.io/kind@v0.33.0"
OTHER = "golang.org/x/tools/gopls@v0.25.0"


class InstallerTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(prefix="installer path ")
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        # Keep Go's metadata inspection real. Replace only the download and install.
        self.driver = self.root / "go.py"
        self.driver.write_text("""import os, pathlib, subprocess, sys
args = sys.argv[1:]
if args[0] == "install":
    package = args[1].split("@")[0]
    (pathlib.Path(os.environ["GOBIN"]) / package.split("/")[-1]).write_text(args[1])
else:
    sys.exit(subprocess.call(["go", *args]))
""")

    def install(self):
        driver = shlex.join([sys.executable, str(self.driver)])
        return subprocess.run(
            ["make", "dev-tools", f"DEV_BIN={self.bin}", f"GO={driver}",
             f"DEV_TOOLS={KIND} {OTHER}"],
            cwd=MODULE, capture_output=True, text=True, timeout=90,
        )

    def test_collisions_preserve_entries_and_continue(self):
        source = self.root / "main.go"
        source.write_text("package main\nfunc main() {}\n")
        executable = self.root / "unrelated"
        subprocess.run(["go", "build", "-o", executable, source], cwd=MODULE, check=True)
        for case in ("Go binary", "script", "file", "directory", "link", "dangling link"):
            with self.subTest(case=case):
                self.bin = self.root / case
                self.bin.mkdir()
                self.target = self.bin / "kind"
                if case == "Go binary":
                    self.target.write_bytes(executable.read_bytes())
                    self.target.chmod(0o700)
                elif case in ("script", "file"):
                    self.target.write_text("unrelated content\n")
                    if case == "script":
                        self.target.chmod(0o700)
                elif case == "directory":
                    self.target.mkdir()
                    (self.target / "keep").write_text("unchanged")
                else:
                    self.target.symlink_to(executable if case == "link" else self.root / "absent")
                before = self.target.lstat()
                original = (self.target.read_bytes()
                            if not self.target.is_symlink() and self.target.is_file() else None)
                result = self.install()
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(str(self.target), result.stderr)
                self.assertIn("collision", result.stderr)
                self.assertEqual((self.bin / "gopls").read_text(), OTHER)
                after = self.target.lstat()
                self.assertEqual((before.st_ino, before.st_mode), (after.st_ino, after.st_mode))
                if original is not None:
                    self.assertEqual(self.target.read_bytes(), original)
                elif case == "directory":
                    self.assertEqual([p.name for p in self.target.iterdir()], ["keep"])
                    self.assertEqual((self.target / "keep").read_text(), "unchanged")
                else:
                    self.assertEqual(self.target.readlink(), executable if case == "link" else self.root / "absent")

    def test_tool_directory_link_is_refused(self):
        self.bin = self.root / "linked"
        self.bin.symlink_to(self.root / "bin", target_is_directory=True)
        result = self.install()
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue(self.bin.is_symlink())
        self.assertEqual(list(self.bin.iterdir()), [])


if __name__ == "__main__":
    unittest.main()
