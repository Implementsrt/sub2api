import contextlib
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch

from wsl_release import APP_STOP_COMMAND_TIMEOUT, APP_STOP_TIMEOUT, Release
from wsl_titles import title_override


class WSLReleaseTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.runtime = self.root / "runtime"
        self.source = self.root / "source"
        self.runtime.mkdir()
        (self.runtime / ".env").write_text("fixture=true\n")
        (self.source / "backend/cmd/server").mkdir(parents=True)
        (self.source / "backend/cmd/server/VERSION").write_text("0.2.27")
        self.release = Release(self.runtime, self.source)
        self.manifest = {"version": "0.2.27-personal.1", "image": "sub2api-wsl:release-fixture",
                         "image_id": "sha256:" + "a" * 64}

    def test_failed_verification_preserves_pending_release(self):
        Release.write(self.release.pending, self.manifest)
        self.release.compose = Mock()
        self.release.output = Mock(return_value="sha256:" + "b" * 64)
        self.release.verify = Mock(side_effect=ValueError("invalid candidate"))
        with self.assertRaises(ValueError):
            self.release.build("0.2.27-personal.2")
        self.assertEqual(Release.read(self.release.pending), self.manifest)

    def test_bad_digest_cannot_stop_running_container(self):
        Release.write(self.release.pending, self.manifest)
        self.release.output = Mock(return_value="sha256:" + "b" * 64)
        self.release.compose = Mock()
        with self.assertRaisesRegex(ValueError, "digest mismatch"):
            self.release.activate()
        self.release.compose.assert_not_called()

    def activation_fixture(self, fail_backup=False, fail_start=False):
        Release.write(self.release.pending, self.manifest)
        self.release.verify = Mock()
        self.release.output = Mock(return_value="sha256:" + "b" * 64)

        def compose(*args, **kwargs):
            if args[:2] == ("ps", "--all"):
                return subprocess.CompletedProcess([], 0, "fixture-container\n")
            if args[:2] == ("ps", "--quiet"):
                return subprocess.CompletedProcess([], 0, "fixture-container\n")
            if "pg_dump" in args and fail_backup:
                raise subprocess.CalledProcessError(1, ["pg_dump"])
            if "--force-recreate" in args and fail_start:
                raise subprocess.CalledProcessError(1, ["compose", "up"])
            return subprocess.CompletedProcess([], 0, "")

        self.release.compose = Mock(side_effect=compose)

    def test_backup_failure_restarts_previous_container(self):
        self.activation_fixture(fail_backup=True)
        with self.assertRaisesRegex(RuntimeError, "previous container restored"):
            self.release.activate()
        calls = [c.args for c in self.release.compose.call_args_list]
        self.assertIn(("stop", "--timeout", str(APP_STOP_TIMEOUT), "sub2api"), calls)
        self.assertIn(("start", "sub2api"), calls)
        self.assertFalse(any("--force-recreate" in c for c in calls))

    def test_same_image_restart_rebinds_current_title_stores(self):
        self.activation_fixture()
        self.release.output.return_value = self.manifest["image_id"]
        self.release.activate()
        calls = [c.args for c in self.release.compose.call_args_list]
        self.release.compose.assert_any_call("stop", "--timeout", str(APP_STOP_TIMEOUT), "sub2api", timeout=APP_STOP_COMMAND_TIMEOUT)
        stop_index = calls.index(("stop", "--timeout", str(APP_STOP_TIMEOUT), "sub2api"))
        recreate_index = next(i for i, call in enumerate(calls) if "--force-recreate" in call)
        self.assertLess(stop_index, recreate_index)
        self.assertFalse(any("pg_dump" in c for c in calls))

    def test_stop_timeout_aborts_before_recreate(self):
        self.activation_fixture()
        compose = self.release.compose.side_effect

        def time_out_at_stop(*args, **kwargs):
            if args[0] == "stop":
                raise subprocess.TimeoutExpired(args, APP_STOP_COMMAND_TIMEOUT)
            return compose(*args, **kwargs)

        self.release.compose.side_effect = time_out_at_stop
        with self.assertRaises(subprocess.TimeoutExpired):
            self.release.activate()
        calls = [c.args for c in self.release.compose.call_args_list]
        self.assertFalse(any("pg_dump" in c or "--force-recreate" in c for c in calls))
        self.assertFalse(self.release.installed.exists())

    def test_start_failure_after_backup_does_not_restore_old_database(self):
        self.activation_fixture(fail_start=True)
        with self.assertRaises(subprocess.CalledProcessError):
            self.release.activate()
        calls = [c.args for c in self.release.compose.call_args_list]
        self.assertTrue(any("pg_dump" in c for c in calls))
        self.assertTrue(any("pg_restore" in c and "--list" in c for c in calls))
        self.assertNotIn(("start", "sub2api"), calls)
        self.assertFalse(self.release.installed.exists())
        self.assertEqual(len(list((self.runtime / "backups").glob("*/database.dump"))), 1)

    def test_next_version_follows_base_and_cycles(self):
        self.assertEqual(self.release.next_version(), "0.2.27-personal.1")
        Release.write(self.release.pending, {"version": "0.2.27-personal.10"})
        self.assertEqual(self.release.next_version(), "0.2.27-personal.1")

    def test_mounts_are_read_only_and_exclude_credentials(self):
        profile, roaming, local = [self.root / name for name in ["profile", "roaming", "local"]]
        for path in [profile / ".codex/state_5.sqlite", profile / ".gemini/antigravity/conversation_summaries.db",
                     profile / ".claude/projects/fixture/file.jsonl", roaming / "Claude/claude-code-sessions/a/o/file.json",
                     local / "Packages/Claude_fixture/LocalCache/Roaming/Claude/claude-code-sessions/a/o/file.json"]:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("fixture")
        data = title_override(profile, roaming, local)["services"]["sub2api"]
        self.assertEqual(len(data["volumes"]), 5)
        self.assertTrue(all(v["read_only"] and not v["bind"]["create_host_path"] for v in data["volumes"]))
        self.assertEqual(len(data["tmpfs"]), 2)
        self.assertTrue(all("uid=1000,gid=1000,mode=0700,size=16m" in path for path in data["tmpfs"]))
        self.assertNotIn(".env", json.dumps(data))
        self.assertNotIn("Local Storage", json.dumps(data))
        self.assertEqual(len(data["environment"]["CLAUDE_DESKTOP_HOMES"].split(__import__("os").pathsep)), 2)
        self.assertEqual(title_override()["services"]["sub2api"]["volumes"], [])


if __name__ == "__main__":
    with contextlib.redirect_stdout(io.StringIO()):
        unittest.main(verbosity=2)
