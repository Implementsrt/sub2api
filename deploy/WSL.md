# Windows 编辑，WSL 构建与运行

Windows 工作区保留原来的源码。在 PowerShell 项目根目录执行：

~~~powershell
.\deploy\wsl.ps1 start
~~~

默认使用 Ubuntu-24.04。首次运行生成独立配置、同步源码到 WSL，然后从源码构建并启动应用、PostgreSQL 和 Redis。再次执行 start 会同步 Windows 上的修改并重新构建，适合修改后验证。可以用 -Distribution 指定其他已经配置好 Docker 的 WSL 发行版。

运行前需要 WSL 内安装并启动 Docker Engine，安装 Docker Compose v2、rsync、python3 和 realpath。无需在 Windows 或 WSL 主机上安装 Go、Node.js、PostgreSQL、Redis，它们由容器提供。

| 组件 | 此部署使用的版本 |
| --- | --- |
| Go | 由根目录 Dockerfile 指定（当前为 1.27.4），与 backend/go.mod 一致 |
| Node.js | 24.22.2，Node 24 LTS，与 CI 主版本一致 |
| pnpm | 9.15.9，由根目录 Dockerfile 的 pnpm@9 安装 |
| PostgreSQL | 18，与镜像内备份客户端一致 |
| Redis | 8 |

默认访问 http://localhost:18080，端口只绑定 WSL 的回环地址。数据库和 Redis 不向宿主机发布端口。

~~~powershell
# 查看初始管理员账号和随机密码
.\deploy\wsl.ps1 credentials

# 查看状态、跟踪日志
.\deploy\wsl.ps1 status
.\deploy\wsl.ps1 logs

# 修改代码后构建待启用版本（保留当前服务运行）
.\deploy\fork-local\build.ps1 -Target WSL

# 下次重启时备份并启用
.\restart-local.cmd

# 显式要求立即构建并部署时
.\deploy\wsl.ps1 start

# 仅同步代码；或启用最新待启用版本
.\deploy\wsl.ps1 sync
.\deploy\wsl.ps1 restart

# 停止服务，保留数据
.\deploy\wsl.ps1 stop
~~~

WSL 内使用固定的独立部署目录：

- 源码副本：~/.local/share/sub2api-wsl/source
- 私有配置和初始管理员密码：~/.local/share/sub2api-wsl/.env（权限 600）
- 持久化数据：Docker 命名卷 sub2api-wsl_app_data、sub2api-wsl_postgres_data、sub2api-wsl_redis_data

源码同步排除 Git、编辑器配置、Windows 依赖目录、本地密钥配置和运行数据，目标仅为上述 WSL 源码副本。请继续在 Windows 工作区修改；副本中的修改可能被下一次同步覆盖。

需要改端口时，在 WSL 的私有配置中修改 SERVER_PORT，然后再次执行 start。更改初始管理员密码配置不会重置数据库内已有账号密码；首次登录后请在界面中修改密码。

此工作流使用 deploy/docker-compose.wsl.yml，与已有开发编排分开。Docker 数据存放在 WSL，停止或重新构建服务会保留数据。start 成功后，Windows 脚本会保持一个隐藏的 WSL 会话，避免关闭终端后 WSL 因空闲退出。stop 会停止本项目并关闭该保持会话。WSL/Docker 停止期间服务不可访问；该脚本不会设置 Windows 开机自动启动。

使用启用 systemd 的 WSL root 用户运行 `start`、`resume` 或 `restart` 成功后，会安装并启用 `sub2api-wsl-resume.service`。每次 WSL 内 Docker 启动后，该服务先扫描当前存在的本地标题文件、重新生成只读挂载，再恢复已安装镜像；不会构建或启用待更新版本。Windows 用户目录路径保存在 WSL 私有 `desktop-titles.sources.json`，不保存客户端凭证。客户端退出时可能删除 SQLite WAL/SHM 文件，因此不能仅依赖 Docker 对旧容器的 `unless-stopped` 重启策略。恢复服务与构建/升级共用独占锁，启动失败会重试。`stop` 会记录停用状态，后续 WSL 启动不会主动恢复已明确停止的部署。可用 `systemctl status sub2api-wsl-resume.service` 查看恢复状态。

## Windows 本地会话名称

构建时生成 WSL 私有 `desktop-titles.compose.json`。只读挂载当前 Windows 用户的 Codex 索引/SQLite 及存在的 WAL/SHM 文件、Antigravity `conversation_summaries.db` 及存在的 WAL/SHM 文件、Claude `projects` 与 Desktop 的 `claude-code-sessions` 目录。支持独立安装和 Microsoft Store 的 Claude。不会挂载整个用户目录、浏览器存储、客户端凭证或配置。容器解析名称时仍仅向当前管理员自己的使用记录提供本地标题。

Antigravity 按 `conversation_id` 查 `title`；Claude Desktop Code 按 `sessionId`、`cliSessionId` 和 `previousCliSessionIds` 读取最新桌面 `title`，回退 Claude Code JSONL 的手动 `custom-title`、自动 `ai-title`。请求头或原始请求元数据必须携带明确会话 ID；缺少 ID 的历史记录继续显示空白，不从提示词、时间或模型猜测对应关系。只有关联 ID 时仍标记“线程未记录”，不据此进行掉缓存比较。

私有挂载配置通过 `CODEX_HOME`、`CLAUDE_CONFIG_DIR`、`ANTIGRAVITY_HOME` 和 `CLAUDE_DESKTOP_HOMES` 指定容器内路径；原生运行可用 `CLAUDE_DESKTOP_HOME` 指定单一桌面目录。`PERSONAL_USAGE_LOCAL_TITLES=false` 关闭查找。挂载文件本身不复制入镜像、仓库或数据库；标题刷新时重读。SQLite 目录使用限额 16 MiB 的容器内存盘，供缺失的 WAL/SHM 辅助文件使用，Windows 源文件仍全部只读。客户端替换 SQLite 文件或新增 WAL/SHM 时，重新构建/重启可重新绑定现有文件。

## 待启用镜像与恢复

`build.ps1 -Target WSL` 仅构建、验证版本和镜像摘要，成功后原子发布 WSL `latest-build.json`；失败保留前一份待启用版本。Windows 忽略目录内的 `deployment-target.json` 记录本机使用 WSL，因此根目录 `start-local.cmd`/`restart-local.cmd` 自动转交对应运行方式。普通启动只启动当前安装镜像，重启才启用待启用版本。

重启先发 `SIGTERM`。应用停止接收新连接，最多等待在途请求 15 秒，Docker 在停机满 25 秒时强制结束仍未退出的容器。同版本重启直接启用原镜像。升级时等旧容器退出后，为 PostgreSQL 生成 `pg_dump -Fc` 并用 `pg_restore --list` 校验，保存私有部署配置及旧镜像摘要到 WSL `backups/`。备份失败重新启动旧容器。新程序一旦启动可能执行迁移，因此启动失败保留备份，不自动覆盖数据库或退回旧程序。新容器健康检查及镜像摘要验证通过后记录已安装版本。

发布镜像默认保留 3 份，保护最新待启用、已安装和被任何容器引用的镜像。Docker 自行管理共享层，清理只移除本项目多余发布标签，不强制删除镜像或数据卷；数据库和配置备份不自动清理。源码同步排除 `local-runtime/`，替换旧源码时保留到固定私有 `source-backup/`，同路径备份随下次替换更新。构建和启用共用独占锁。
