"""Build a private Compose override for local title stores, without copying them."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys


def windows_path(value):
    if not value:
        return None
    if re.match(r"^[A-Za-z]:[\\/]", value):
        value = subprocess.check_output(["wslpath", "-u", value.replace("\\", "/")], text=True).strip()
    return Path(value)


def title_override(profile=None, roaming=None, local=None):
    volumes, environment, temporary_filesystems = [], {}, []

    def mount(source, target):
        if source.exists():
            volumes.append({"type": "bind", "source": str(source), "target": target,
                            "read_only": True, "bind": {"create_host_path": False}})
            return True
        return False

    if profile:
        for directory, filename, target, key in [
            (profile / ".codex", "state_5.sqlite", "/desktop-titles/codex", "CODEX_HOME"),
            (profile / ".gemini/antigravity", "conversation_summaries.db", "/desktop-titles/antigravity", "ANTIGRAVITY_HOME"),
        ]:
            if mount(directory / filename, f"{target}/{filename}"):
                environment[key] = target
                # A WAL-mode database without its auxiliary files still needs a
                # writable parent. Keep those files in container memory while
                # every Windows source remains a read-only bind mount.
                temporary_filesystems.append(f"{target}:rw,nosuid,nodev,noexec,uid=1000,gid=1000,mode=0700,size=16m")
                for suffix in ["-wal", "-shm"]:
                    mount(directory / (filename + suffix), f"{target}/{filename}{suffix}")
        if mount(profile / ".codex/session_index.jsonl", "/desktop-titles/codex/session_index.jsonl"):
            environment["CODEX_HOME"] = "/desktop-titles/codex"
        if mount(profile / ".claude/projects", "/desktop-titles/claude/projects"):
            environment["CLAUDE_CONFIG_DIR"] = "/desktop-titles/claude"

    homes = [roaming / "Claude"] if roaming else []
    if local and (local / "Packages").is_dir():
        homes.extend(sorted((local / "Packages").glob("Claude_*/LocalCache/Roaming/Claude")))
    # Both the Store and standalone installations can exist. Each gets its own
    # root under a trusted server-configured search directory.
    for index, home in enumerate(homes):
        if mount(home / "claude-code-sessions", f"/desktop-titles/desktop-{index}/claude-code-sessions"):
            environment["CLAUDE_DESKTOP_HOME"] = "/desktop-titles/desktop"
    if environment.get("CLAUDE_DESKTOP_HOME"):
        # Resolver accepts a path-list environment variable for multiple installs.
        environment.pop("CLAUDE_DESKTOP_HOME")
        environment["CLAUDE_DESKTOP_HOMES"] = os.pathsep.join(
            sorted({str(Path(v["target"]).parent) for v in volumes if v["target"].endswith("/claude-code-sessions")})
        )
    return {"services": {"sub2api": {"volumes": volumes, "environment": environment, "tmpfs": temporary_filesystems}}}


def main():
    output = Path(sys.argv[1])
    data = title_override(*(windows_path(os.environ.get(key, "")) for key in [
        "SUB2API_WINDOWS_PROFILE", "SUB2API_WINDOWS_APPDATA", "SUB2API_WINDOWS_LOCALAPPDATA",
    ]))
    temporary = output.with_suffix(".tmp")
    with temporary.open("w", encoding="utf-8") as file:
        json.dump(data, file)
    os.chmod(temporary, 0o600)
    os.replace(temporary, output)
    print(f"Local title stores: {len(data['services']['sub2api']['volumes'])} read-only mounts configured.")


if __name__ == "__main__":
    main()
