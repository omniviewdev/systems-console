"""Focused tests for archive reproducibility and local-replacement rejection."""

import hashlib
from pathlib import Path
import tarfile
import tempfile
import unittest
import zipfile

import package


class PackagingTests(unittest.TestCase):
    def test_replaced_module_cannot_enter_release(self):
        with self.assertRaisesRegex(ValueError, "replaced module"):
            package.pinned({"Path": "example.invalid/broker", "Version": "v1.0.0",
                            "Replace": {"Dir": "/developer/worktree"}})

    def test_archives_ignore_source_mtime_and_input_order(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            executable = root / "console"
            license_file = root / "LICENSE"
            executable.write_bytes(b"executable fixture\n")
            license_file.write_bytes(b"license fixture\n")
            files = [("systems-console", executable, True), ("LICENSE", license_file, False)]
            for extension in (".tar.gz", ".zip"):
                first, second = root / ("a" + extension), root / ("b" + extension)
                package.archive(first, files)
                executable.touch()
                package.archive(second, reversed(files))
                self.assertEqual(hashlib.sha256(first.read_bytes()).digest(),
                                 hashlib.sha256(second.read_bytes()).digest())
                if extension == ".zip":
                    with zipfile.ZipFile(first) as archive:
                        self.assertEqual(archive.read("systems-console"), executable.read_bytes())
                        self.assertEqual((archive.getinfo("systems-console").external_attr >> 16) & 0o777, 0o755)
                else:
                    with tarfile.open(first) as archive:
                        self.assertEqual(archive.getmember("systems-console").mode, 0o755)
                        self.assertEqual(archive.getmember("LICENSE").uid, 0)

    def test_publish_refuses_symlink_without_changing_target(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source, target, link = root / "source", root / "target", root / "output"
            source.write_bytes(b"new")
            target.write_bytes(b"keep")
            try:
                link.symlink_to(target)
            except OSError:
                self.skipTest("Host lacks symlink privilege")
            with self.assertRaisesRegex(ValueError, "nonregular output"):
                package.publish_file(source, link)
            self.assertEqual(target.read_bytes(), b"keep")


if __name__ == "__main__":
    unittest.main()
