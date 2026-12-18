# Copyright Trifork 2025, 2026

import unittest
from pathlib import Path
import subprocess
import sys
import tempfile

from release_changelog import prepare, release_notes


class ReleaseChangelogTests(unittest.TestCase):
    def test_cli_prepares_and_extracts_notes_without_mutating_on_error(self):
        script = Path(__file__).with_name("release_changelog.py")
        with tempfile.TemporaryDirectory() as directory:
            changelog = Path(directory) / "CHANGELOG.md"
            output = Path(directory) / "notes.md"
            original = "## 1.10.0 (Unreleased)\n\n- Service accounts.\n"
            changelog.write_text(original, encoding="utf-8")
            command = [sys.executable, "-B", str(script)]
            result = subprocess.run(command + ["prepare", "v1.9.1", "--changelog", str(changelog)], capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(changelog.read_text(encoding="utf-8"), original)
            subprocess.run(command + ["prepare", "v1.10.0", "--changelog", str(changelog)], check=True)
            updated = changelog.read_text(encoding="utf-8")
            self.assertRegex(updated, r"## Unreleased\n\n## 1.10.0 \([0-9]{4}-[0-9]{2}-[0-9]{2}\)")
            subprocess.run(command + ["notes", "v1.10.0", "--changelog", str(changelog), "--output", str(output)], check=True)
            self.assertEqual(output.read_text(encoding="utf-8"), "- Service accounts.\n")
            self.assertEqual(changelog.read_text(encoding="utf-8"), updated)

    def test_prepare_preserves_history_and_adds_future_section(self):
        history = "## 1.9.0 (2026-11-23)\n\n- Previous release.\n"
        text = "# Changelog\n\n## 1.10.0 (Unreleased)\n\nFEATURES:\n\n- Service accounts.\n\n" + history
        updated = prepare(text, "v1.10.0", "2026-12-17")
        self.assertEqual(updated, "# Changelog\n\n## Unreleased\n\n## 1.10.0 (2026-12-17)\n\nFEATURES:\n\n- Service accounts.\n\n" + history)
        self.assertEqual(release_notes(updated, "v1.10.0"), "FEATURES:\n\n- Service accounts.\n")
        self.assertEqual(release_notes(updated, "v1.9.0"), "- Previous release.\n")

    def test_generic_unreleased_works_for_every_bump(self):
        for tag in ("v1.10.1", "v1.11.0", "v2.0.0"):
            with self.subTest(tag=tag):
                updated = prepare("## Unreleased\n\n- A change.\n", tag, "2026-12-17")
                self.assertIn(f"## {tag[1:]} (2026-12-17)", updated)
                self.assertEqual(release_notes(updated, tag), "- A change.\n")

    def test_prevent_wrong_version_empty_or_duplicate_releases(self):
        for text, tag in (
            ("## 1.10.0 (Unreleased)\n\n- A change.\n", "v1.9.1"),
            ("## Unreleased\n\n", "v1.10.0"),
            ("## Unreleased\n\n## 1.9.0 (2026-11-23)\n\n- Old.\n", "v1.10.0"),
            ("## Unreleased\n\n- A change.\n\n## 1.10.0 (2026-12-17)\n\n- Old.\n", "v1.10.0"),
            ("## 1.9.0 (2026-11-23)\n\n- Old.\n", "v1.10.0"),
            ("", "v1.10.0"),
        ):
            with self.subTest(text=text, tag=tag):
                with self.assertRaises(ValueError):
                    prepare(text, tag, "2026-12-17")

    def test_reject_invalid_tags(self):
        for tag in ("", "1.10.0", "v01.10.0", "v1.10.0-rc.1", "v1.10.0\n"):
            with self.subTest(tag=tag):
                with self.assertRaises(ValueError):
                    prepare("## Unreleased\n\n- A change.\n", tag, "2026-12-17")
                with self.assertRaises(ValueError):
                    release_notes("## 1.10.0 (2026-12-17)\n\n- A change.\n", tag)

    def test_notes_require_a_dated_nonempty_matching_section(self):
        for text in (
            "## 1.10.0 (Unreleased)\n\n- Pending.\n",
            "## 1.9.0 (2026-11-23)\n\n- Old.\n",
            "## 1.10.0 (2026-12-17)\n\n",
        ):
            with self.subTest(text=text):
                with self.assertRaises(ValueError):
                    release_notes(text, "v1.10.0")


if __name__ == "__main__":
    unittest.main()
