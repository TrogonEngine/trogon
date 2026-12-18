import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import vendors
import waterworks


class VendorTests(unittest.TestCase):
    def test_explicit_pass_required(self):
        names = ["TestA", "TestA/vulkan"]
        ok = "--- PASS: TestA (1s)\n    --- PASS: TestA/vulkan (1s)"
        vendors.validate_tests(ok, names)
        for bad in (
            ok.splitlines()[0],
            ok + "\n" + ok,
            ok.replace("PASS", "SKIP"),
            ok + "\n--- SKIP: TestB",
            ok + "\n--- FAIL: TestB",
        ):
            with self.assertRaises(ValueError):
                vendors.validate_tests(bad, names)

    def test_match_each_route_and_ignore_driver_warning(self):
        caps = dict(Adapter="Example", Driver="Demo 2")
        row = 'backend=vulkan type=cpu adapter="Example" driver="Demo 2"'
        log = f"level=WARN {row}\n    adapter: {row}\n    file.go:24: {row}"
        vendors.identity(log, caps, 2)
        for bad in (
            log.replace("vulkan", "software"),
            log.replace("Example", "Other"),
            log.replace("Demo 2", "Demo 1"),
            log.splitlines()[0],
        ):
            with self.assertRaises(ValueError):
                vendors.identity(bad, caps, 2)

    def test_consumer_reference_bound_to_review(self):
        with tempfile.TemporaryDirectory() as d:
            dest = Path(d)
            directory = dest / "waterworks/testdata/golden"
            directory.mkdir(parents=True)
            source = dest / "fixture.png"
            source.write_bytes(b"source")
            digest = waterworks.sha(source)
            target = directory / source.name
            target.write_bytes(source.read_bytes())
            review = directory / "reviews.json"
            review.write_text(json.dumps({"images": {source.name: digest}}))
            with patch.object(waterworks, "CLUSTERS", source):
                self.assertEqual(waterworks.check_reference(dest), digest)
                for path in (target, source, review):
                    data = path.read_bytes()
                    path.write_bytes(
                        data.replace(digest.encode(), b"bad")
                        if path == review
                        else b"tampered"
                    )
                    with self.assertRaises(ValueError):
                        waterworks.check_reference(dest)
                    path.write_bytes(data)
