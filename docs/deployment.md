# 部署与更新

[返回首页](../README.md) · [API 示例](api.md) · [配置样例](../config.example.yaml)

默认使用一个应用容器、一个本地 SQLite 数据库。首次构建需要访问 Docker Hub、Alpine 软件源和 Go 模块源。浏览器加载界面还需要访问 `cdn.jsdelivr.net`。

## 首次安装

Linux 和 macOS 可直接使用[首页的 Bash 指令](../README.md#快速开始)。Windows 用户启动 Docker Desktop，选择 Linux 容器，在 PowerShell 中执行以下命令。

```powershell
git clone https://github.com/ZaunEkko/chatgpt2api.git
Set-Location chatgpt2api
Copy-Item config.example.yaml config.yaml
$keyBytes = New-Object byte[] 32
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($keyBytes)
"CHATGPT2API_AUTH_KEY=$([BitConverter]::ToString($keyBytes).Replace('-', ''))" | Set-Content -Encoding ascii .env
docker compose up -d --build
Invoke-RestMethod http://127.0.0.1:3000/health
```

首次部署只需生成一次密钥。打开 `.env`，使用等号右侧的值登录 [管理后台](http://127.0.0.1:3000)。添加账号后，打开「号池 → 可用模型」，再为每个用户单独创建密钥。新安装时 `/v1/models` 返回空列表属于正常现象。

启动失败时运行 `docker compose ps` 和 `docker compose logs --tail 80 app`。如果 `config.yaml` 变成了目录，请先确认目录为空，再用配置样例创建同名文件。管理员密钥不能为空。

## 从其他设备访问

默认仅在本机 `127.0.0.1:3000` 提供服务。在服务器上可让反向代理将你的 HTTPS 域名转发至该地址，保留请求头 `Host` 与 `X-Forwarded-Proto`，并为流式响应关闭缓冲。在 `.env` 中追加服务的实际外部地址，不带 `/v1`。

```dotenv
CHATGPT2API_BASE_URL=https://ai.example.com
```

修改 `.env` 后运行 `docker compose up -d`。客户端使用 `https://ai.example.com/v1` 作为 Base URL。把示例域名替换成你自己的域名。若返回的图片链接仍指向本机，检查 `CHATGPT2API_BASE_URL` 或「设置 → 图片生成 → 图片访问地址」。

## 配置与备份

在设置页选择分组，点击「恢复推荐值」即可预览随版本提供的配置。只有当前分组会被重置。点击「保存」应用所有待保存的修改，点击「撤销」还原到上次保存的状态。环境变量覆盖的值仍以环境变量为准。

| 位置 | 用途 |
| --- | --- |
| `.env` | `CHATGPT2API_AUTH_KEY` 覆盖 YAML 中的管理员密钥。`CHATGPT2API_LISTEN` 设置 Compose 的主机监听地址与端口，例如 `127.0.0.1:8300` |
| `config.yaml` | 从样例复制的可写配置。大部分选项可在管理后台调整 |
| `data/` | 默认数据库 `chatgpt2api.db` 和生成图片。图片保留天数为 0 时关闭自动删除 |
| `updates/` | 网页下载的程序和当前启用的版本。挂载目录应可写并允许执行 |
| `DATABASE_URL` | 可选的 PostgreSQL 或 MySQL 连接，留空使用 SQLite。示例见 [.env.example](../.env.example) |

备份时先用 `docker compose stop` 暂停服务，复制上表中的本地文件和目录，再用 `docker compose start` 恢复。使用外部数据库时另行备份该库。账号凭据、创作内容与请求日志属于私有数据，不要把部署目录打包发到公开 Issue。

## 选择运行方式

| 方式 | 启动命令 | 默认端口 |
| --- | --- | --- |
| 常规部署 | `docker compose up -d --build` | 3000 |
| 本地调试 | `docker compose -f docker-compose.local.yml up -d --build` | 8000 |
| 附加代理服务 | `docker compose -f docker-compose.warp.yml up -d --build` | 3000 |
| 本地调试与代理 | `docker compose -f docker-compose.local.warp.yml up -d --build` | 8000 |

四种编排均从本地源码构建并共享同一目录的数据，选择一种运行即可。使用附加代理服务时，在「设置」中启用并测试代理。默认编排无需额外代理容器。

如已安装 [go.mod](../go.mod) 指定版本的 Go，可在仓库根目录执行 `go run .`。请先在 `config.yaml` 中设置 `api-key` 或向进程传入 `CHATGPT2API_AUTH_KEY`。直接运行 Go 程序不会自动读取 `.env`。仅本机使用时设置 `BIND_ADDR=127.0.0.1`。修改前端文件后重新构建程序。

## 网页更新

管理员点击侧栏版本号，选择「检查更新」。有对应平台的发布包时，点击「立即更新」下载并校验。等当前任务结束后，点击「重启并应用」。页面会在新版就绪后刷新。

应用从本仓库的 [Releases](https://github.com/ZaunEkko/chatgpt2api/releases) 获取程序，支持 Linux amd64、Linux arm64 和 Windows amd64。稳定版仅检查稳定版本，测试版也会检查预发布版本。无发布包时可从源码更新。

```bash
git pull --ff-only
docker compose up -d --build
```

网页更新只切换应用程序。新版启动失败时，启动器尝试恢复上一版程序，数据库不会随之回退。基础镜像和系统依赖通过重新构建镜像更新。
