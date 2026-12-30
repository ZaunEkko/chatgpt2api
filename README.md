<div align="center">
  <img src="web/src/logo.png" width="92" height="92" alt="ChatGPT2API">
  <h1>ChatGPT2API</h1>
  <p><strong>自托管的 AI 创作台与 OpenAI 兼容 API</strong></p>
  <p>在浏览器里聊天、画图、转写录音。用同一把个人密钥，把这些能力接入自己的应用。</p>
  <p>
    <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&amp;logo=go&amp;logoColor=white" alt="Go 1.26"></a>
    <a href="docs/deployment.md"><img src="https://img.shields.io/badge/Docker-Compose-2496ED?style=flat-square&amp;logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
    <a href="docs/api.md"><img src="https://img.shields.io/badge/API-OpenAI_compatible-635BFF?style=flat-square" alt="OpenAI compatible"></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-30363D?style=flat-square" alt="MIT"></a>
  </p>
  <p><a href="#快速开始">快速开始</a> · <a href="docs/api.md">API 示例</a> · <a href="docs/deployment.md">部署与更新</a> · <a href="CHANGELOG.md">更新记录</a></p>
</div>

<p align="center">
  <img src="docs/media/studio-image.gif" width="880" alt="创作台生图：选择 gpt-image-2.6-sunburst，设为高质量和 16:9，生成雨夜霓虹街头的橘猫并打开大图">
  <br><sub>生图：选择模型、质量和比例，一句话生成</sub>
</p>

<p align="center">
  <img src="docs/media/studio-chat.gif" width="880" alt="创作台聊天：用 gpt-6.3-astra 生成 PNG、JPEG、WebP、GIF 的对比表格">
  <br><sub>聊天：支持思考、联网搜索和 Markdown 表格</sub>
</p>

---

## 快速开始

### Docker 运行

准备好 Git 和带 Compose 的 Docker。首次安装用下面三条命令下载项目并创建配置，不需要在本机安装 Go、Node.js 或数据库。

```bash
git clone https://github.com/ZaunEkko/chatgpt2api.git
cd chatgpt2api
cp config.example.yaml config.yaml
```

打开 `config.yaml`，在第一项 `api-key: ""` 的引号里填入自己生成的随机长密钥，保存后启动：

```bash
docker compose up -d --build
```

也可以在项目根目录的 `.env` 中用 `CHATGPT2API_AUTH_KEY` 覆盖管理员密钥。首次构建需要下载依赖。[Windows 安装和启动排查](docs/deployment.md#首次安装)

- **网页面板**：[http://127.0.0.1:3000](http://127.0.0.1:3000)
- **API Base URL**：`http://127.0.0.1:3000/v1`
- **数据和更新**：`./data` 保存 SQLite 数据库和本地图片，`./updates` 保存网页下载的版本。

### 第一次使用

1. **登录后台**　用上面设置的管理员密钥登录。首次启动自动建库，号池、个人密钥和创作记录都是空的。
2. **接入账号**　进入「号池 → 导入」，选择「登录已有账号」或导入自己的账号文件。在「可用模型」确认能使用哪些模型。
3. **创建个人密钥**　进入「密钥 → 新增密钥」，选择与号池匹配的套餐和线路，勾选模型并设置外部 API 和个人额度后保存。自动生成的密钥只展示一次。
4. **开始创作**　用个人密钥登录创作台，从「API」复制 Base URL、原密钥和调用示例，也可在兼容客户端中填写下方的连接信息。

| 客户端设置 | 填写内容 |
| --- | --- |
| Base URL | `http://127.0.0.1:3000/v1` |
| API Key | 第 3 步保存的个人密钥 |
| Model | 用该密钥请求 `GET /v1/models` 返回的 `id` |

### 以后怎么更新

管理员点击左侧栏的**版本号 → 检查更新 → 立即更新**。下载并通过校验后，等正在执行的任务完成，再点**重启并应用**。页面自动刷新，确认版本号已变化即可。

日常升级不用重新克隆或编译，也不用重新添加账号。更新前请备份 `config.yaml`、`.env`、`data/` 和 `updates/`。支持的平台、测试版更新规则和恢复方式见[网页更新](docs/deployment.md#网页更新)。

### 本地开发

在已创建 `config.yaml` 并填好管理员密钥的项目目录中，使用 Go 1.26 和 Node.js 22.16+（22.x）：

```bash
npm --prefix web ci
npm --prefix web run build
go run .
```

访问 [http://127.0.0.1:3000](http://127.0.0.1:3000)。直接运行 Go 时请先停掉同端口的 Docker 服务，并确保没有其他实例在使用同一个数据库。前端位于 `web/src`，构建后嵌入 Go 程序。[开发调试和部署](docs/deployment.md#从源码运行)

## 功能

你可以只给设计师开放生图，给编辑开放对话和语音转写。两人访问同一个地址，各自登录后只看到获准使用的模型和自己的创作记录。管理员在后台维护账号、分配权限、查看调用情况。

| 创作台 | 开发者 API | 管理后台 |
| --- | --- | --- |
| 上传参考图，调整尺寸与比例，继续编辑历史作品 | 通过 `/v1/models` 查询当前密钥可用的模型 | 独立设置账号套餐、模型、线路、接口和用量 |
| 联网提问、图片问答、语音合成与转写 | 生成图片时可返回 Base64 或可撤销的临时链接 | 实时监控请求，查看账号额度、失败记录和磁盘占用 |

## 第一次调用

下面用 Bash 读取个人密钥，输入时不会回显。先查模型，再用有生图权限的密钥生成一张图片。

```bash
read -rsp '个人 API Key: ' API_KEY
echo
curl -fsS http://127.0.0.1:3000/v1/models \
  -H "Authorization: Bearer $API_KEY"
```

```bash
curl -fsS http://127.0.0.1:3000/v1/images/generations \
  -H "Authorization: Bearer $API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"prompt":"雨后的山间车站，蓝色铅笔速写","size":"1024x1024","response_format":"url"}'
```

从返回值中打开 `data[0].url`。链接默认有效一小时，持有链接的人在有效期内均可访问。需要指定模型、编辑图片或撤销链接，见 [API 示例](docs/api.md)。

## 图片存储

默认保存到本机。需要远程存储时，在「设置 → 图片存储」选择 S3 兼容服务（含 MinIO）或 WebDAV，也可同时保留本地副本。私有桶无需公开，用户仍通过本站访问自己的图片。详见[配置与同步](docs/deployment.md#图片存储)。

## 如何分配权限

- **可用账号套餐** 决定请求可以使用哪些账号。只选 Free 时，即使 Plus 账号有剩余额度也不会被调用。
- **生图线路** 决定图片请求通过 Web 还是 Codex 发送。实际选项取决于账号、线路和剩余额度。
- **可用模型** 决定一把密钥能看到和调用的模型。留空时没有调用权限，新出现的模型需要另行授权。文本模型按所选套餐从号池即时获取；全站默认值只在当前密钥有权限时生效。
- **外部 API** 单独控制聊天、图片、语音（合成与转写）。默认关闭聊天，开启图片与语音；仍需勾选对应模型。网页可使用已授权的模型。管理员可访问全部接口。
- **个人额度** 分别限制每日成功问答次数、图片张数、语音次数，以及同时生成的图片数量。网页和 API 共用，`0` 表示不限，每日按服务器本地时间零点重新计数。

外部 API 生成或编辑的图片也会出现在同一密钥的创作记录里，改图时上传的参考图一并保留。记录按日期分组，可以搜索标题和描述，也可以放进自己建的文件夹。批量生图部分失败时，保留已完成的图片，只需重试失败项。

部署在服务器上时，默认只允许本机访问。需要给其他设备使用，请先配置 [外部地址和 HTTPS](docs/deployment.md#从其他设备访问)。账号凭据和本地数据请妥善保存。对话、图片及语音请求会发送到对应的外部服务处理。

## 致谢与许可

感谢原作者 **kunkun** 和 [basketikun/chatgpt2api](https://github.com/basketikun/chatgpt2api) 的贡献。当前版本由 [ZaunEkko](https://github.com/ZaunEkko) 独立维护，保留原作者的 [MIT 版权和许可声明](LICENSE)。

本项目为非官方实现，面向个人学习和非商业技术研究。请仅使用获授权的账号，遵守相关服务条款。服务接口或账号权限变化可能影响可用性。
