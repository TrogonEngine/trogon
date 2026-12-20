from contextlib import redirect_stdout
import hashlib
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import smoke


class SmokeTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.archive = Path(directory.name) / "private.zip"
        self.archive.write_bytes(b"trusted snapshot")
        self.digest = hashlib.sha256(self.archive.read_bytes()).hexdigest()
        self.manifest = {"name": "screen-play", "package": smoke.PACKAGE, "target": "linux-amd64",
                         "assets": {"assets/screens/hud.screen": "checksum"}}
        self.enterContext(patch("smoke.platform.system", return_value="Linux"))
        self.enterContext(patch("smoke.platform.machine", return_value="x86_64"))
        self.run_game = self.enterContext(patch("smoke.subprocess.run"))

    def cli(self, *args):
        output = io.StringIO()
        with redirect_stdout(output):
            code = smoke.main([str(self.archive), "--sha256", self.digest, *args])
        report = json.loads(output.getvalue())
        self.assertEqual(code, int(report["status"] == "failed"))
        self.assertNotIn("private", output.getvalue())
        return report

    def test_native_verification_only_by_default(self):
        for system, machine, target in [("Windows", "AMD64", "windows-amd64"),
                                        ("Darwin", "arm64", "darwin-arm64"),
                                        ("Linux", "x86_64", "linux-amd64")]:
            with (self.subTest(system=system),
                  patch("smoke.platform.system", return_value=system),
                  patch("smoke.platform.machine", return_value=machine),
                  patch("desktop.verify", return_value=dict(self.manifest, target=target))):
                self.assertEqual(self.cli(), {"target": target, "status": "verified", "sha256": self.digest})
        self.run_game.assert_not_called()

    def test_run_verified_copy_in_empty_directory(self):
        def verify(snapshot, stage):
            self.archive.write_bytes(b"replaced after hashing")
            self.assertEqual(snapshot.read(), b"trusted snapshot")
            stage.mkdir()
            (stage / "screen-play").touch()
            return self.manifest

        def run(args, *, cwd, stdin, capture_output, timeout):
            self.assertTrue(args[0].is_file())
            self.assertTrue(args[0].is_absolute())
            self.assertFalse(args[0].is_relative_to(cwd))
            self.assertEqual(list(cwd.iterdir()), [])
            self.assertEqual((stdin, capture_output, timeout), (subprocess.DEVNULL, True, 30))
            return subprocess.CompletedProcess(args, 0, "Health 80% · Herbs left 1\r\n".encode())

        self.run_game.side_effect = run
        with patch("desktop.verify", side_effect=verify) as checked:
            result = self.cli("--execute")
        self.assertEqual(result["status"], "passed")
        self.assertFalse(checked.call_args.args[1].exists())

    def test_bad_or_missing_trust_blocks_before_verification(self):
        with patch("desktop.verify") as checked:
            for bad in ["", "F" * 64, self.digest + "X"]:
                with self.assertRaises(smoke.SmokeError):
                    smoke.check(self.archive, bad, execute=True)
            checked.assert_not_called()
        self.run_game.assert_not_called()

    def test_failed_checks_never_run(self):
        self.assertEqual(self.cli("--execute")["status"], "failed")  # malformed ZIP
        for change in [dict(target="windows-amd64"), dict(name="demo"), dict(package="other"), dict(assets={})]:
            with self.subTest(change=change), patch("desktop.verify", return_value=self.manifest | change):
                self.assertEqual(self.cli("--execute")["status"], "failed")
        with patch("smoke.platform.machine", return_value="riscv64"):
            self.assertEqual(self.cli("--execute")["error"], "unsupported host")
        self.run_game.assert_not_called()

    def test_launch_failures_are_redacted(self):
        with patch("desktop.verify", return_value=self.manifest):
            for outcome, error in [
                (subprocess.TimeoutExpired("private", 30), "game timed out"),
                (OSError("private"), "game could not start"),
                (subprocess.CompletedProcess([], 1, b"private"), "game exited unsuccessfully"),
                (subprocess.CompletedProcess([], 0, b"private"), "unexpected HUD output"),
            ]:
                with self.subTest(error=error):
                    self.run_game.side_effect = [outcome]
                    self.assertEqual(self.cli("--execute"), {"status": "failed", "error": error})
