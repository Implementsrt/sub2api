#!/usr/bin/env bash
set -euo pipefail

action="${1:-start}"
version="${2:-}"
if [[ "$version" == auto ]]; then version=''; fi
source_commit="${3:-docker}"
source_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
runtime_root="$HOME/.local/share/sub2api-wsl"
linux_source="$runtime_root/source"
env_file="$runtime_root/.env"

case "$action" in
  start|stop|restart|resume|build|status|logs|sync|credentials) ;;
  *) printf 'Unknown action: %s\n' "$action" >&2; exit 2 ;;
esac

for tool in docker rsync python3 realpath flock; do
  command -v "$tool" >/dev/null || { printf 'Required tool missing: %s\n' "$tool" >&2; exit 1; }
done
docker compose version >/dev/null
docker info >/dev/null

initialize() {
  mkdir -p -- "$runtime_root"
  chmod 700 -- "$runtime_root"
  if [[ ! -f "$env_file" ]]; then
    python3 - "$env_file" <<'PY'
import os
import secrets
import sys
values = {
    'BIND_HOST': '127.0.0.1',
    'SERVER_PORT': '18080',
    'TZ': 'Asia/Shanghai',
    'POSTGRES_PASSWORD': secrets.token_hex(32),
    'REDIS_PASSWORD': secrets.token_hex(32),
    'JWT_SECRET': secrets.token_hex(32),
    'TOTP_ENCRYPTION_KEY': secrets.token_hex(32),
    'ADMIN_EMAIL': 'admin@sub2api.local',
    'ADMIN_PASSWORD': secrets.token_urlsafe(24),
}
with os.fdopen(os.open(sys.argv[1], os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), 'w') as f:
    f.write(''.join(f'{key}={value}\n' for key, value in values.items()))
PY
    printf 'Created private configuration: %s\n' "$env_file"
  fi
}

sync_source() {
  initialize
  # Only this fixed WSL deployment directory is eligible for source replacement.
  local resolved_source resolved_target
  resolved_source="$(realpath -m -- "$source_root")"
  resolved_target="$(realpath -m -- "$linux_source")"
  if [[ "$resolved_target" != "$runtime_root/source" || "$resolved_target" == "$resolved_source" || "$resolved_target" == /mnt/* ]]; then
    printf 'Unsafe WSL destination: %s\n' "$resolved_target" >&2
    exit 1
  fi
  mkdir -p -- "$linux_source"
  printf 'Syncing Windows source to %s\n' "$linux_source"
  rsync -rlt --delete --backup --backup-dir="$runtime_root/source-backup" --omit-dir-times --no-perms --no-owner --no-group \
    --exclude='/.git/' --exclude='/.agents/' --exclude='/.codex/' --exclude='/.aws/' \
    --exclude='/local-runtime/' --exclude='/.gocache/' --exclude='node_modules/' --exclude='.env' --exclude='.env.*' --exclude='*.env' \
    --exclude='config.yaml' --exclude='.installed' --exclude='*.log' \
    --exclude='/backend/bin/' --exclude='/backend/server' --exclude='/backend/sub2api' \
    --exclude='/backend/main' --exclude='/backend/.gocache/' --exclude='/backend/data/' \
    --exclude='/backend/internal/web/dist/' --exclude='/frontend/dist/' \
    --exclude='/deploy/data/' --exclude='/deploy/postgres_data/' --exclude='/deploy/redis_data/' \
    --exclude='/tmp/' --exclude='/temp/' --exclude='/.cache/' --exclude='/.dev/' \
    --exclude='/.idea/' --exclude='/.vscode/' \
    "$source_root/" "$linux_source/"
  # Windows checks out executable scripts without a usable Linux mode bit.
  find "$linux_source/backend/scripts" -type f -name '*.sh' -exec chmod u+x {} +
}

compose() {
  local extra=()
  if [[ -f "$runtime_root/desktop-titles.compose.json" ]]; then
    extra=(--file "$runtime_root/desktop-titles.compose.json")
  fi
  docker compose --project-name sub2api-wsl --env-file "$env_file" \
    --file "$linux_source/deploy/docker-compose.wsl.yml" "${extra[@]}" "$@"
}

if [[ "$action" == start || "$action" == build || "$action" == sync ]]; then
  initialize
elif [[ ! -f "$env_file" ]]; then
  printf 'Deployment is not initialized. Run the start action first.\n' >&2
  exit 1
fi
case "$action" in
  start|build|sync|restart|resume|stop)
    exec 9>"$runtime_root/update.lock"
    flock -n 9 || { printf 'Another WSL build or update is running.\n' >&2; exit 1; }
    ;;
esac
if [[ "$action" == start || "$action" == build || "$action" == sync ]]; then
  sync_source
elif [[ ! -f "$env_file" || ! -f "$linux_source/deploy/docker-compose.wsl.yml" ]]; then
  printf 'Deployment is not initialized. Run the start action first.\n' >&2
  exit 1
fi

case "$action" in
  start|build)
    python3 "$linux_source/deploy/fork-local/wsl_titles.py" "$runtime_root/desktop-titles.compose.json"
    python3 "$linux_source/deploy/fork-local/wsl_release.py" build "$runtime_root" "$linux_source" "$version" "$source_commit"
    if [[ "$action" == start ]]; then
      python3 "$linux_source/deploy/fork-local/wsl_release.py" activate "$runtime_root" "$linux_source"
      python3 "$linux_source/deploy/fork-local/wsl_boot.py" enable "$runtime_root" "$linux_source"
      compose ps
    fi
    ;;
  sync) printf 'Source synchronized. Use build to prepare a pending image.\n' ;;
  stop)
    python3 "$linux_source/deploy/fork-local/wsl_boot.py" disable "$runtime_root" "$linux_source"
    compose stop
    ;;
  resume)
    python3 "$linux_source/deploy/fork-local/wsl_boot.py" resume "$runtime_root" "$linux_source"
    python3 "$linux_source/deploy/fork-local/wsl_boot.py" enable "$runtime_root" "$linux_source"
    ;;
  restart)
    python3 "$linux_source/deploy/fork-local/wsl_titles.py" "$runtime_root/desktop-titles.compose.json"
    python3 "$linux_source/deploy/fork-local/wsl_release.py" activate "$runtime_root" "$linux_source"
    python3 "$linux_source/deploy/fork-local/wsl_boot.py" enable "$runtime_root" "$linux_source"
    ;;
  status)
    compose ps
    python3 - "$runtime_root/latest-build.json" <<'PY_STATUS'
import json, pathlib, sys
p = pathlib.Path(sys.argv[1])
if p.exists():
    print('Latest prepared version:', json.loads(p.read_text())['version'])
PY_STATUS
    ;;
  logs) compose logs --tail 100 --follow sub2api ;;
  credentials)
    python3 - "$env_file" <<'PY'
import sys
values = dict(line.rstrip('\n').split('=', 1) for line in open(sys.argv[1]) if '=' in line)
print(f"URL: http://localhost:{values.get('SERVER_PORT', '18080')}")
print(f"Email: {values['ADMIN_EMAIL']}")
print(f"Initial password: {values['ADMIN_PASSWORD']}")
PY
    ;;
esac
