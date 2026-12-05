"""Resume the installed WSL deployment after Docker starts, with fresh mounts."""
import json
import os
from pathlib import Path
import pwd
import shutil
import subprocess
import sys
import time

from wsl_release import Release
from wsl_titles import refresh_override


UNIT_NAME = "sub2api-wsl-resume.service"
UNIT_MARKER = "# Managed by Sub2API WSL deployment."


def systemd_argument(value):
    value = str(value)
    if any(character in value for character in "\r\n\0"):
        raise ValueError("Invalid systemd argument")
    return '"' + value.replace("\\", "\\\\").replace('"', '\\"').replace("%", "%%").replace("$", "$$") + '"'


def enable(runtime, source):
    if os.geteuid() != 0 or not Path("/run/systemd/system").is_dir():
        print("WSL boot recovery needs a root shell with systemd enabled; not installed.", flush=True)
        return
    unit = Path("/etc/systemd/system") / UNIT_NAME
    if unit.exists() and not unit.read_text().startswith(UNIT_MARKER):
        raise RuntimeError("Existing unmanaged Sub2API recovery unit was preserved")
    command = [shutil.which("flock"), "--exclusive", "--wait", "600", runtime / "update.lock",
               sys.executable, source / "deploy/fork-local/wsl_boot.py", "boot", runtime, source]
    owner = pwd.getpwuid(os.getuid())
    text = f"""{UNIT_MARKER}
[Unit]
Description=Resume installed Sub2API with current desktop title mounts
Requires=docker.service
After=docker.service
PartOf=docker.service
StartLimitIntervalSec=0

[Service]
Type=oneshot
User={owner.pw_name}
Environment={systemd_argument('HOME=' + owner.pw_dir)}
ExecStart={' '.join(systemd_argument(argument) for argument in command)}
RemainAfterExit=yes
Restart=on-failure
RestartSec=10
TimeoutStartSec=1800

[Install]
WantedBy=docker.service
"""
    if not unit.exists() or unit.read_text() != text:
        temporary = unit.with_suffix(".tmp")
        temporary.write_text(text)
        temporary.chmod(0o644)
        os.replace(temporary, unit)
        subprocess.run(["systemctl", "daemon-reload"], check=True)
    # Do not start/restart the live application while installing this hook.
    subprocess.run(["systemctl", "enable", UNIT_NAME], check=True)
    Release.write(runtime / "autostart.json", {"enabled": True})
    print("WSL Sub2API boot recovery enabled; installed image retained.", flush=True)


def resume(runtime, source):
    release = Release(runtime, source)
    containers = release.compose("ps", "--all", "--quiet", "sub2api", capture_output=True, text=True).stdout.split()
    if len(containers) > 1:
        raise RuntimeError("Expected one managed application container")
    # The existing container is authoritative, including after an interrupted
    # activation. Never select latest-build.json or roll back to an older image.
    image = (release.output("docker", "inspect", "--format", "{{.Config.Image}}", containers[0]) if containers
             else release.read(release.installed).get("image"))
    if not image:
        raise RuntimeError("No installed WSL image; run start first")
    for attempt in range(3):
        refresh_override(runtime / "desktop-titles.compose.json")
        # Re-read the newly generated override, also for installations which
        # originally had no desktop title mounts.
        release = Release(runtime, source)
        try:
            release.compose("up", "--no-build", "--pull", "never", "--detach", "--wait", "--wait-timeout", "300", image=image)
            return
        except subprocess.CalledProcessError:
            if attempt == 2:
                raise
            # A client can remove a WAL/SHM file between discovery and runc.
            # Retry with newly discovered mounts and the same installed image.
            time.sleep(1)


def main():
    action, runtime, source = sys.argv[1:4]
    runtime, source = Path(runtime).resolve(), Path(source).resolve()
    if action == "enable":
        enable(runtime, source)
    elif action == "disable":
        Release.write(runtime / "autostart.json", {"enabled": False})
    elif action == "resume":
        resume(runtime, source)
    elif action == "boot":
        if Release.read(runtime / "autostart.json").get("enabled") is True:
            resume(runtime, source)
    else:
        raise ValueError("Unknown recovery action")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, RuntimeError, OSError, subprocess.CalledProcessError, json.JSONDecodeError) as error:
        print(f"WSL Sub2API recovery failed: {error}", file=sys.stderr)
        sys.exit(1)
