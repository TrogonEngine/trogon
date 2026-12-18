from pathlib import Path
import tempfile
import unittest
from unittest import mock

import live


class LiveDemoTest(unittest.TestCase):
    def test_optional_companions_only_edit_the_disposable_game(self):
        root = live.integrate.ROOT/"integrated"
        original = (root/"editor-src/examples/live/main.go").read_bytes()
        for enabled in (False, True):
            with self.subTest(plugins=enabled), tempfile.TemporaryDirectory() as tmp:
                with (mock.patch.object(live.subprocess, "run"),
                      mock.patch.object(live.subprocess, "check_output", return_value="")):
                    _, _, game = live.prepare(root, Path(tmp), {}, enabled)
                self.assertEqual((game/"plugins.go").exists(), enabled)
                self.assertEqual((game/"budgets.go").exists(), enabled)
                self.assertEqual((game/"main.go").read_bytes() == original, not enabled)
                if enabled:
                    self.assertIn("withPlugins(bird)", (game/"main.go").read_text())
                    self.assertIn("preview.Run(app, draw, workers...)", (game/"main.go").read_text())
                    self.assertIn("MaxResidentBytes", (game/"plugins.go").read_text())
                    self.assertEqual((game/"budgets.go").read_text(), live.budget_source(64,32))
                self.assertEqual((root/"editor-src/examples/live/main.go").read_bytes(), original)

    def test_workers_are_independent_go_packages(self):
        root = live.integrate.ROOT / "integrated"
        with tempfile.TemporaryDirectory() as temp:
            folder = Path(temp)
            with (mock.patch.object(live.subprocess, "run") as run,
                  mock.patch.object(live.subprocess, "check_output", return_value="")):
                _, _, game = live.prepare(root, folder, {}, True)
            calls = run.call_args_list[1:]
            self.assertEqual(len(calls), 2)
            for call, name in zip(calls, ("Teal", "Amber"), strict=True):
                worker = folder / name
                self.assertFalse(worker.is_relative_to(game))
                self.assertEqual(call.kwargs["cwd"], worker)
                self.assertIn(folder / (name + "-initial"), call.args[0])
                self.assertIn(str(worker), (game / "go.work").read_text())
                self.assertIn("case restore:", (worker / "main.go").read_text())
            (folder / "Teal/main.go").write_text("fail this build")
            self.assertIn("func main()", (folder / "Amber/main.go").read_text())

    def test_independent_limits(self):
        root = live.integrate.ROOT/"integrated"
        with tempfile.TemporaryDirectory() as tmp:
            with (mock.patch.object(live.subprocess, "run"),
                  mock.patch.object(live.subprocess, "check_output", return_value="")):
                _, _, game = live.prepare(root, Path(tmp), {}, True, (40, 96))
            source = (game/"budgets.go").read_text()
            self.assertIn("const tealMiB = 40", source)
            self.assertIn("const amberMiB = 96", source)
        for invalid in (0, -1, 2049, 2.5, True, "24"):
            with self.assertRaises(ValueError):
                live.budget_source(64, invalid)

    def test_layout_check_does_not_modify_a_changed_source(self):
        with tempfile.TemporaryDirectory() as tmp:
            game = Path(tmp)
            path = game/"main.go"
            path.write_text("package example\n")
            with self.assertRaises(ValueError):
                live.add_plugins(game)
            self.assertEqual(path.read_text(), "package example\n")
            self.assertFalse((game/"plugins.go").exists())

    def test_launcher_independent_virtual_limits(self):
        with mock.patch.object(live.sys, "platform", "linux"), mock.patch.object(live.Path, "exists", return_value=True):
            memory, enabled, budgets, ceilings = live.parse_args([
                "--plugins", "--memory-mib", "1792", "--teal-vm-mib", "1536",
                "--amber-vm-mib", "1792", "--amber-mib", "96",
            ])
        self.assertTrue(enabled)
        self.assertEqual(memory, 1792 << 20)
        self.assertEqual(budgets, (64, 96))
        self.assertEqual(ceilings, (1536, 1792))
        source = live.budget_source(*budgets, *ceilings)
        self.assertIn("const tealVirtualMiB = 1536", source)
        self.assertIn("const amberVirtualMiB = 1792", source)
        self.assertEqual(live.parse_args([])[-1], (2048, 2048))

    def test_reject_invalid_virtual_limits(self):
        cases = [
            ["--teal-vm-mib", "1536"],
            ["--plugins", "--amber-vm-mib", "0"],
            ["--plugins", "--teal-vm-mib", str(1 << 43)],
            ["--plugins", "--teal-vm-mib", "100", "--teal-mib", "101"],
            ["--plugins", "--memory-mib", "1500", "--amber-vm-mib", "1400"],
        ]
        for args in cases:
            with (self.subTest(args=args), mock.patch.object(live.sys, "platform", "linux"),
                  mock.patch.object(live.Path, "exists", return_value=True),
                  mock.patch.object(live.sys, "stderr"), self.assertRaises(SystemExit) as caught):
                live.parse_args(args)
            self.assertEqual(caught.exception.code, 2)


class PreviewWorkerTest(unittest.TestCase):
    def observe(self, step, history, caps, preview=10):
        import preview_window
        with (mock.patch.object(preview_window.live_check, "children", side_effect={1: {preview}, preview: set(caps)}.__getitem__),
              mock.patch.object(preview_window.live_check, "virtual_limit", side_effect={preview: 2048, **caps}.__getitem__)):
            preview_window.check_workers(1, step, history)

    def test_monitor_tracks_survivor_and_new_preview(self):
        history = {}
        self.observe("running", history, {2: 1536, 3: 1792})
        self.observe("crash", history, {3: 1792})
        self.observe("resumed", history, {4: 1536, 3: 1792})
        self.observe("over", history, {4: 1536})
        self.observe("restarted", history, {4: 1536, 5: 1792})
        self.observe("raised", history, {6: 1536, 7: 1792}, preview=11)
        self.observe("allocated", history, {6: 1536, 7: 1792}, preview=11)

    def test_monitor_checks_live_reload_and_limit_ownership(self):
        history = {}
        self.observe("running", history, {2: 1536, 3: 1792})
        for step in ("compile-error", "restore-error"):
            self.observe(step, history, {2: 1536, 3: 1792})
            with self.assertRaises(RuntimeError):
                self.observe(step, history, {4: 1536, 3: 1792})
        for caps in ({2: 1536, 3: 1792}, {2: 1536, 4: 1792}, {5: 1536, 4: 1792}):
            with self.assertRaises(RuntimeError):
                self.observe("swapped", history, caps)
        self.observe("swapped", history, {4: 1536, 3: 1792})
        with self.assertRaises(RuntimeError):
            self.observe("live-rss", history, {4: 1536, 3: 1792})
        self.observe("live-rss", history, {4: 1536, 5: 1792})
        self.observe("live-allocation", history, {4: 1536, 5: 1792})
        with self.assertRaises(RuntimeError):
            self.observe("live-vm", history, {4: 1536, 6: 1792})
        self.observe("live-vm", history, {4: 1536, 6: 1664})

    def test_monitor_checks_inspector_commit(self):
        history = {"live-vm": dict(preview=10, workers={2: 1536, 3: 1664})}
        for step in ("panel-draft", "panel-reset"):
            self.observe(step, history, {2: 1536, 3: 1664})
            with self.assertRaises(RuntimeError):
                self.observe(step, history, {2: 1536, 4: 1664})
        with self.assertRaises(RuntimeError):
            self.observe("panel-apply", history, {4: 1536, 5: 1792})
        self.observe("panel-apply", history, {2: 1536, 4: 1792})
        with self.assertRaises(RuntimeError):
            self.observe("panel-rebuild", history, {2: 1536, 4: 1792})
        self.observe("panel-rebuild", history, {2: 1536, 5: 1792})

    def test_monitor_rejects_fake_recovery(self):
        history = {}
        self.observe("running", history, {2: 1536, 3: 1792})
        for caps, preview in [({4: 1792}, 10), ({3: 1536}, 10), ({3: 1792}, 11), ({3: 1792, 5: 1792}, 10)]:
            with self.subTest(caps=caps, preview=preview), self.assertRaises(RuntimeError):
                self.observe("crash", history, caps, preview)
