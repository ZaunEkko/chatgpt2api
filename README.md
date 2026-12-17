<div align="center">
  <img src="web/brand.png" width="92" height="92" alt="ChatGPT2API">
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

---

你可以只给设计师开放生图，给编辑开放对话和语音转写。两人访问同一个地址，各自登录后只看到获准使用的模型和自己的创作记录。管理员在后台维护账号、分配权限、查看调用情况。

| 创作台 | 开发者 API | 管理后台 |
| --- | --- | --- |
| 上传参考图，调整尺寸与比例，继续编辑历史作品 | 通过 `/v1/models` 查询当前密钥可用的模型 | 为每把密钥选择账号套餐、生图线路和模型 |
| 联网提问、图片问答、语音合成与转写 | 生成图片时可返回 Base64 或可撤销的临时链接 | 查看账号额度、请求耗时、失败记录和磁盘占用 |

## 快速开始

准备好 Git、Docker Compose 和你有权使用的 ChatGPT 账号。下面的命令适用于安装了 OpenSSL 的 Bash 环境。[Windows 和服务器部署](docs/deployment.md) 也有单独说明。

```bash
git clone https://github.com/ZaunEkko/chatgpt2api.git
cd chatgpt2api
cp config.example.yaml config.yaml
umask 077
echo "CHATGPT2API_AUTH_KEY=$(openssl rand -hex 32)" > .env
docker compose up -d --build
curl --retry 10 --retry-connrefused --retry-delay 1 -fsS http://127.0.0.1:3000/health
```

看到 `"status":"ok"` 后，打开 [本地工作台](http://127.0.0.1:3000)。首次启动会自动创建 SQLite 数据库，号池初始为空。

1. **登录后台**　打开 `.env`，复制等号右侧的管理员密钥登录。
2. **接入账号**　进入「号池 → 导入」，选择「登录已有账号」或导入自己的账号文件。在「可用模型」确认能使用哪些模型。
3. **创建个人密钥**　进入「密钥 → 新增密钥」，选择与号池匹配的套餐和线路，勾选模型后保存。自动生成的密钥只展示一次。
4. **开始创作**　用个人密钥登录创作台，或在兼容客户端中填写下方的连接信息。

| 客户端设置 | 填写内容 |
| --- | --- |
| Base URL | `http://127.0.0.1:3000/v1` |
| API Key | 第 3 步保存的个人密钥 |
| Model | 用该密钥请求 `GET /v1/models` 返回的 `id` |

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

## 如何分配权限

- **可用账号套餐** 决定请求可以使用哪些账号。只选 Free 时，即使 Plus 账号有剩余额度也不会被调用。
- **生图线路** 决定图片请求通过 Web 还是 Codex 发送。实际选项取决于账号、线路和剩余额度。
- **可用模型** 决定一把密钥能看到和调用的模型。留空时没有调用权限，新出现的模型需要另行授权。

部署在服务器上时，默认只允许本机访问。需要给其他设备使用，请先配置 [外部地址和 HTTPS](docs/deployment.md#从其他设备访问)。账号凭据和本地数据请妥善保存。对话、图片及语音请求会发送到对应的外部服务处理。

## 致谢与许可

感谢原作者 **kunkun** 和 [basketikun/chatgpt2api](https://github.com/basketikun/chatgpt2api) 的贡献。当前版本由 [ZaunEkko](https://github.com/ZaunEkko) 独立维护，保留原作者的 [MIT 版权和许可声明](LICENSE)。

本项目为非官方实现，面向个人学习和非商业技术研究。请仅使用获授权的账号，遵守相关服务条款。服务接口或账号权限变化可能影响可用性。
