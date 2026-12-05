import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

from wsl_boot import main, resume
from wsl_release import Release
from wsl_titles import refresh_override


class WSLBootTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.runtime, self.source, self.profile = [self.root / name for name in ["runtime", "source", "profile"]]
        self.runtime.mkdir()
        self.source.mkdir()
        self.override = self.runtime / "desktop-titles.compose.json"
        self.database = self.profile / ".gemini/antigravity/conversation_summaries.db"
        self.database.parent.mkdir(parents=True)
        self.database.write_text("fixture")
        self.auxiliary = self.database.with_name(self.database.name + "-shm")
        self.auxiliary.write_text("temporary client file")
        self.release = Release(self.runtime, self.source)
        self.release.output = Mock(return_value="sub2api-wsl:release-current")
        self.release.read = Mock(return_value={"image": "sub2api-wsl:release-installed"})
        self.release.compose = Mock(return_value=subprocess.CompletedProcess([], 0, "current-container\n"))
        self.environment = patch.dict(os.environ, {}, clear=True)
        self.environment.start()
        self.addCleanup(self.environment.stop)
        with patch.dict(os.environ, {"SUB2API_WINDOWS_PROFILE": str(self.profile)}):
            refresh_override(self.override)

    def mount_sources(self):
        return [volume["source"] for volume in json.loads(self.override.read_text())["services"]["sub2api"]["volumes"]]

    def test_boot_rediscovers_removed_auxiliary_files_and_retains_current_image(self):
        self.assertIn(str(self.auxiliary), self.mount_sources())
        self.auxiliary.rename(self.root / "retired-shm")
        with patch("wsl_boot.Release", return_value=self.release):
            resume(self.runtime, self.source)
        self.assertIn(str(self.database), self.mount_sources())
        self.assertNotIn(str(self.auxiliary), self.mount_sources())
        self.assertEqual(self.release.compose.call_args.kwargs["image"], "sub2api-wsl:release-current")
        self.release.read.assert_not_called()
        self.assertIn("--no-build", self.release.compose.call_args.args)
        self.assertNotIn("--force-recreate", self.release.compose.call_args.args)

    def test_startup_race_refreshes_mounts_before_retrying_same_image(self):
        attempts = []

        def compose(*args, **kwargs):
            if args[0] == "ps":
                return subprocess.CompletedProcess([], 0, "current-container\n")
            attempts.append(kwargs["image"])
            if len(attempts) == 1:
                self.auxiliary.rename(self.root / "retired-shm")
                raise subprocess.CalledProcessError(1, ["docker", "compose", "up"])
            self.assertNotIn(str(self.auxiliary), self.mount_sources())

        self.release.compose.side_effect = compose
        with patch("wsl_boot.Release", return_value=self.release), patch("wsl_boot.time.sleep"):
            resume(self.runtime, self.source)
        self.assertEqual(attempts, ["sub2api-wsl:release-current"] * 2)

    def test_absent_container_uses_installed_manifest_and_leaves_pending_untouched(self):
        pending = self.runtime / "latest-build.json"
        Release.write(pending, {"image": "sub2api-wsl:release-future"})
        before = pending.read_bytes()
        self.release.compose.return_value = subprocess.CompletedProcess([], 0, "")
        with patch("wsl_boot.Release", return_value=self.release):
            resume(self.runtime, self.source)
        self.assertEqual(self.release.compose.call_args.kwargs["image"], "sub2api-wsl:release-installed")
        self.release.read.assert_called_once_with(self.release.installed)
        self.assertEqual(before, pending.read_bytes())

    def test_explicit_stop_suppresses_next_boot_recovery(self):
        Release.write(self.runtime / "autostart.json", {"enabled": True})
        with patch.object(sys, "argv", ["wsl_boot.py", "disable", str(self.runtime), str(self.source)]):
            main()
        with patch.object(sys, "argv", ["wsl_boot.py", "boot", str(self.runtime), str(self.source)]), patch("wsl_boot.resume") as recovery:
            main()
        recovery.assert_not_called()
        self.assertEqual(Release.read(self.runtime / "autostart.json"), {"enabled": False})

    def test_enabled_boot_runs_recovery(self):
        Release.write(self.runtime / "autostart.json", {"enabled": True})
        with patch.object(sys, "argv", ["wsl_boot.py", "boot", str(self.runtime), str(self.source)]), patch("wsl_boot.resume") as recovery:
            main()
        recovery.assert_called_once_with(self.runtime, self.source)

    def test_invalid_saved_paths_do_not_replace_last_valid_override(self):
        original = self.override.read_bytes()
        Release.write(self.runtime / "desktop-titles.sources.json", {"SUB2API_WINDOWS_PROFILE": {"invalid": "object"}})
        with self.assertRaisesRegex(ValueError, "Invalid desktop title source"):
            refresh_override(self.override)
        self.assertEqual(self.override.read_bytes(), original)


if __name__ == "__main__":
    unittest.main(verbosity=2)
