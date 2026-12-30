# 部署与更新

[返回首页](../README.md) · [API 示例](api.md) · [配置样例](../config.example.yaml)

默认使用一个应用容器、一个本地 SQLite 数据库。首次构建需要访问 Docker Hub、Alpine 软件源、Go 模块源和 npm 仓库。React 前端由 Vite 构建并嵌入 Go 程序，运行时无需 Node.js 或前端 CDN。

## 首次安装

Linux 和 macOS 可直接使用[首页的 Docker 指令](../README.md#快速开始)。Windows 用户启动 Docker Desktop，选择 Linux 容器，在 PowerShell 中执行以下命令。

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

首次部署只需生成一次密钥。按上面的 PowerShell 步骤安装时，打开 `.env`，使用等号右侧的值登录 [管理后台](http://127.0.0.1:3000)。添加账号后，打开「号池 → 可用模型」，再为每个用户单独创建密钥。新安装时 `/v1/models` 返回空列表属于正常现象。

启动失败时运行 `docker compose ps` 和 `docker compose logs --tail 80 app`。如果 `config.yaml` 变成了目录，请先确认目录为空，再用配置样例创建同名文件。管理员密钥不能为空。

## 从其他设备访问

默认仅在本机 `127.0.0.1:3000` 提供服务。在服务器上可让反向代理将你的 HTTPS 域名转发至该地址，保留请求头 `Host` 与 `X-Forwarded-Proto`，并为流式响应关闭缓冲。在 `.env` 中追加服务的实际外部地址，不带 `/v1`。

```dotenv
CHATGPT2API_BASE_URL=https://ai.example.com
```

修改 `.env` 后运行 `docker compose up -d`。客户端使用 `https://ai.example.com/v1` 作为 Base URL。把示例域名替换成你自己的域名。若返回的图片链接仍指向本机，检查 `CHATGPT2API_BASE_URL` 或「设置 → 图片生成 → 图片访问地址」。

## 配置与备份

在设置页选择分组，点击「恢复推荐值」即可预览随版本提供的配置。只有当前分组会被重置。点击「保存」应用所有待保存的修改，点击「撤销」还原到上次保存的状态。环境变量覆盖的值仍以环境变量为准。

对外开放的站点可以在「设置 → 全局设置」打开「公开首页」，也可以在 `config.yaml` 中设置 `landing_page: true`。开启后，未登录访问根地址时显示站点介绍和登录入口，不展示任何账号或图片数据；其他页面仍需登录。默认关闭。

| 位置 | 用途 |
| --- | --- |
| `.env` | `CHATGPT2API_AUTH_KEY` 覆盖 YAML 中的管理员密钥。`CHATGPT2API_LISTEN` 设置 Compose 的主机监听地址与端口，例如 `127.0.0.1:8300` |
| `config.yaml` | 从样例复制的可写配置。按首页步骤安装时，用其中的 `api-key` 登录。大部分选项可在管理后台调整 |
| `data/` | 默认数据库 `chatgpt2api.db`、生成图片和 API 改图的参考图（`data/images/references/`）。图片保留天数为 0 时关闭自动删除 |
| `updates/` | 网页下载的程序和当前启用的版本。挂载目录应可写并允许执行 |
| `DATABASE_URL` | 可选的 PostgreSQL 或 MySQL 连接，留空使用 SQLite。示例见 [.env.example](../.env.example) |

备份时先用 `docker compose stop` 暂停服务，复制上表中的本地文件和目录，再用 `docker compose start` 恢复。使用外部数据库时另行备份该库。账号凭据、创作内容与请求日志属于私有数据，不要把部署目录打包发到公开 Issue。

## 图片存储

默认仅存本机，不需要准备远程服务。管理员可以在「设置 → 图片存储」选择仅远程，或同时保留本地副本。保留原有 WebDAV 的 `webdav` 和 `both` 配置。新图片在远程写入失败时会报错。

1. 使用 S3 或 MinIO 时，先创建私有桶，准备对目标前缀有读、写、删除权限的凭据。选择「S3 兼容存储（含 MinIO）」或「本机及 S3」。
2. Endpoint 填服务端能访问的 S3 API 地址，如 `https://s3.example.com`，桶名单独填写。不要使用管理控制台地址。区域按服务要求填写；默认 `us-east-1`。默认前缀为 `chatgpt2api/images`。不支持桶名子域名时可开启「强制路径式访问」。
3. 填入 Access Key 和 Secret Key。点击「测试连接」，写入、读回并删除一个临时对象。测试不保存设置，通过后点击「保存」。凭据保存在服务端配置文件中，表单留空沿用已保存值。更换服务地址需要重新填写密钥。
4. 「同步本地图片」将尚未同步到该类存储的本地原图复制到远程，保留本地副本。切换模式不会搬迁历史图片，仍需保留旧服务的访问配置。更换服务地址或迁移桶前请另行备份与迁移；同步按钮不会在远程桶之间搬运对象。

站内预览和临时链接由应用校验权限。按天清理和磁盘空间清理只处理本地副本；远程对象的保留时间由存储服务配置。在图库手动删除图片会同时删除对应远程对象。备份远程存储时请一并保留数据库和配置。

## 选择运行方式

| 方式 | 启动命令 | 默认端口 |
| --- | --- | --- |
| 常规部署 | `docker compose up -d --build` | 3000 |
| 本地调试 | `docker compose -f docker-compose.local.yml up -d --build` | 8000 |
| 附加代理服务 | `docker compose -f docker-compose.warp.yml up -d --build` | 3000 |
| 本地调试与代理 | `docker compose -f docker-compose.local.warp.yml up -d --build` | 8000 |

四种编排均从本地源码构建并共享同一目录的数据，选择一种运行即可。使用附加代理服务时，在「设置 → 网络代理」中启用高级代理并保存，然后测试出口。账号单独指定的代理优先；出口模式为「跟随全局」时使用基础代理，留空则直连。网页验证默认折叠。默认编排无需额外代理容器。

## 从源码运行

安装 [go.mod](../go.mod) 指定的 Go 版本和 Node.js 22.16 或更高的 22.x。在仓库根目录复制 `config.example.yaml` 为 `config.yaml`，设置 `api-key` 或向进程传入 `CHATGPT2API_AUTH_KEY`。直接运行 Go 程序不会自动读取 `.env`。

```bash
npm --prefix web ci
npm --prefix web test
npm --prefix web run build
go test ./...
go build -o chatgpt2api .
BIND_ADDR=127.0.0.1 PORT=18000 ./chatgpt2api
```

访问 http://127.0.0.1:18000 。前端源文件位于 `web/src`。开发时可在另一个终端执行 `npm --prefix web run dev`，Vite 会把请求转发到本机 18000 端口。编译 Go 程序前须先生成 `web/dist`，修改前端后需要重新构建并嵌入。

## 网页更新

更新前请备份配置和数据库。旧密钥仍用原来的值和模型授权，个人额度默认不限；外部聊天默认关闭，已有聊天客户端需要管理员为相应密钥开启。创作台按模型授权正常使用。每日额度按应用进程所在时区重置；单实例运行时使用进程内并发限制，请勿让多个实例共用同一个数据库。

管理员点击侧栏版本号，选择「检查更新」。有对应平台的发布包时，点击「立即更新」下载并校验。等当前任务结束后，点击「重启并应用」。页面会在新版就绪后刷新。

应用从本仓库的 [Releases](https://github.com/ZaunEkko/chatgpt2api/releases) 获取程序，支持 Linux amd64、Linux arm64 和 Windows amd64。稳定版仅检查稳定版本，测试版也会检查预发布版本。正常更新不需要运行 Git 或 Docker 命令。请保留原来的 `data/`、`updates/` 和配置挂载，启动程序时不要手动添加 `serve` 参数，否则无法自动重启切换版本。

如果目标平台没有发布包，或者需要更新基础镜像、启动器与编排文件，在项目目录中执行：

```bash
git pull --ff-only
docker compose up -d --build
```

网页更新只切换应用程序。新版启动失败时，启动器尝试恢复上一版程序，数据库不会随之回退。如需手动恢复，请先停止服务，保留当前数据副本，恢复升级前的配置、数据库、图片和 `updates/` 备份，再使用原版本镜像或程序启动。不要把旧程序直接连到未经验证的新数据库。
