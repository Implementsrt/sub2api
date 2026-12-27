"""Build a pending WSL image; activate only on an explicit start/restart."""
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import uuid


APP_STOP_TIMEOUT = 25
APP_STOP_COMMAND_TIMEOUT = APP_STOP_TIMEOUT + 15


class Release:
    def __init__(self, runtime, source):
        self.runtime, self.source = Path(runtime), Path(source)
        self.pending = self.runtime / "latest-build.json"
        self.installed = self.runtime / "installed-build.json"
        self.command = ["docker", "compose", "--project-name", "sub2api-wsl", "--env-file", str(self.runtime / ".env"),
                        "--file", str(self.source / "deploy/docker-compose.wsl.yml")]
        override = self.runtime / "desktop-titles.compose.json"
        if override.exists():
            self.command += ["--file", str(override)]

    def compose(self, *args, image=None, **kwargs):
        env = os.environ.copy()
        if image:
            env["SUB2API_IMAGE"] = image
        return subprocess.run(self.command + list(args), env=env, check=True, **kwargs)

    @staticmethod
    def output(*args):
        return subprocess.check_output(list(args), text=True).strip()

    @staticmethod
    def read(path):
        return json.loads(path.read_text(encoding="utf-8")) if path.exists() else {}

    @staticmethod
    def write(path, value):
        temporary = path.with_suffix(".tmp")
        with temporary.open("w", encoding="utf-8") as file:
            json.dump(value, file, indent=2)
            file.flush()
            os.fsync(file.fileno())
        temporary.chmod(0o600)
        os.replace(temporary, path)

    def next_version(self):
        base = (self.source / "backend/cmd/server/VERSION").read_text().strip()
        previous = self.read(self.pending).get("version", "")
        match = re.fullmatch(re.escape(base) + r"-personal\.(10|[1-9])", previous)
        return f"{base}-personal.{int(match[1]) % 10 + 1 if match else 1}"

    def verify(self, manifest):
        if not re.fullmatch(r"[A-Za-z0-9._-]+", manifest.get("version", "")):
            raise ValueError("Invalid pending version")
        if not re.fullmatch(r"sub2api-wsl:release-[A-Za-z0-9._-]+", manifest.get("image", "")):
            raise ValueError("Invalid pending image")
        image_id = self.output("docker", "image", "inspect", "--format", "{{.Id}}", manifest["image"])
        if image_id != manifest.get("image_id") or not re.fullmatch(r"sha256:[a-f0-9]{64}", image_id):
            raise ValueError("Pending image digest mismatch")
        version = self.output("docker", "run", "--rm", "--network", "none", "--entrypoint", "/app/sub2api", image_id, "-version")
        if not re.search(r"\bSub2API\s+" + re.escape(manifest["version"]) + r"\s+\(commit:", version):
            raise ValueError("Pending executable version mismatch")

    def build(self, version="", commit="docker"):
        version = version or self.next_version()
        if not re.fullmatch(r"[A-Za-z0-9._-]+", version):
            raise ValueError("Invalid build version")
        image = f"sub2api-wsl:release-{version}-{uuid.uuid4().hex[:12]}"
        self.compose("build", "--build-arg", f"VERSION={version}", "--build-arg", f"COMMIT={commit}",
                     "--build-arg", f"DATE={datetime.now(timezone.utc).isoformat()}", "sub2api", image=image)
        manifest = {"version": version, "image": image,
                    "image_id": self.output("docker", "image", "inspect", "--format", "{{.Id}}", image),
                    "commit": commit, "published_at": datetime.now(timezone.utc).isoformat()}
        self.verify(manifest)
        self.write(self.pending, manifest)
        print(f"Build {version} is ready. restart-local.cmd will activate it; current service is unchanged.", flush=True)
        self.retain()

    def activate(self):
        manifest = self.read(self.pending)
        if not manifest:
            print(f"Restarting Sub2API with a {APP_STOP_TIMEOUT}s shutdown limit.", flush=True)
            self.compose("restart", "--no-deps", "--timeout", str(APP_STOP_TIMEOUT), "sub2api", timeout=APP_STOP_COMMAND_TIMEOUT)
            return
        self.verify(manifest)
        containers = self.compose("ps", "--all", "--quiet", "sub2api", capture_output=True, text=True).stdout.split()
        if len(containers) > 1:
            raise ValueError("Expected one managed application container")
        old_image = self.output("docker", "inspect", "--format", "{{.Image}}", containers[0]) if containers else ""
        upgrading = old_image != manifest["image_id"]
        backup = None
        if upgrading:
            print("Checking PostgreSQL and Redis before activation.", flush=True)
            self.compose("up", "--detach", "--wait", "--wait-timeout", "300", "postgres", "redis")
        if upgrading and containers:
            backup = self.runtime / "backups" / (datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ-") + uuid.uuid4().hex[:8])
            backup.mkdir(mode=0o700, parents=True)
            shutil.copyfile(self.runtime / ".env", backup / "private.env")
            (backup / "private.env").chmod(0o600)
            self.write(backup / "previous-image.json", {"image_id": old_image})
        if containers:
            print(f"Stopping Sub2API and waiting for active requests (container limit {APP_STOP_TIMEOUT}s).", flush=True)
            self.compose("stop", "--timeout", str(APP_STOP_TIMEOUT), "sub2api", timeout=APP_STOP_COMMAND_TIMEOUT)
        if backup is not None:
            print("Backing up PostgreSQL before activating the new image.", flush=True)
            try:
                with (backup / "database.dump").open("wb") as file:
                    self.compose("exec", "-T", "postgres", "pg_dump", "-U", "sub2api", "-d", "sub2api", "-Fc", stdout=file)
                with (backup / "database.dump").open("rb") as file:
                    self.compose("exec", "-T", "postgres", "pg_restore", "--list", stdin=file, stdout=subprocess.DEVNULL)
            except Exception:
                self.compose("start", "sub2api")
                raise RuntimeError("Database backup failed; previous container restored") from None
        # Recreate to rebind replaced SQLite files and newly present WAL/SHM.
        # Rollback after startup requires checking whether migrations ran.
        print(f"Starting Sub2API {manifest['version']} and waiting for its health check.", flush=True)
        self.compose("up", "--no-build", "--no-deps", "--force-recreate", "--detach", "--wait", "--wait-timeout", "300",
                     "sub2api", image=manifest["image"])
        current = self.compose("ps", "--quiet", "sub2api", capture_output=True, text=True).stdout.strip()
        if not current or self.output("docker", "inspect", "--format", "{{.Image}}", current) != manifest["image_id"]:
            raise RuntimeError("Running image verification failed; backups preserved")
        if upgrading:
            subprocess.run(["docker", "image", "tag", manifest["image_id"], "sub2api-wsl:local"], check=True)
            self.write(self.installed, manifest)
        action = "Activated" if upgrading else "Restarted"
        print(f"{action} {manifest['version']}; health and image digest verified.", flush=True)

    def retain(self):
        # Docker owns its image layers. Remove only our surplus release tags,
        # never force-remove images or touch volumes, configs or database backups.
        try:
            protected = {self.read(p).get("image_id") for p in [self.pending, self.installed]}
            containers = self.output("docker", "ps", "--all", "--quiet").split()
            if containers:
                protected.update(self.output("docker", "inspect", "--format", "{{.Image}}", *containers).split())
            tags = self.output("docker", "image", "ls", "--filter", "reference=sub2api-wsl:release-*", "--format", "{{.Repository}}:{{.Tag}}").split()
            records = []
            for tag in tags:
                info = json.loads(self.output("docker", "image", "inspect", tag))[0]
                records.append((info["Created"], tag, info["Id"]))
            kept = {tag for _, tag, image_id in records if image_id in protected}
            for _, tag, _ in sorted(records, reverse=True):
                if len(kept) < 3:
                    kept.add(tag)
            for _, tag, _ in records:
                if tag not in kept:
                    subprocess.run(["docker", "image", "rm", tag], check=True, stdout=subprocess.DEVNULL)
        except (subprocess.CalledProcessError, ValueError, OSError):
            print("Build published; Docker release cleanup skipped.", flush=True)


def main():
    action, runtime, source = sys.argv[1:4]
    release = Release(runtime, source)
    if action == "build":
        release.build(*(sys.argv[4:] + ["", "docker"])[:2])
    elif action == "activate":
        release.activate()
    else:
        raise ValueError("Unknown release action")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, RuntimeError, OSError, subprocess.SubprocessError) as error:
        print(f"WSL release failed: {error}", file=sys.stderr)
        sys.exit(1)
