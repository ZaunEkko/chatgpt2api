# API 示例

[返回项目首页](../README.md) · [部署与更新](deployment.md)

管理员在「密钥」中分配权限。以下示例使用 Bash 和 curl，`BASE` 填服务根地址。反向代理部署时改为实际的 HTTPS 地址。

```bash
BASE=http://127.0.0.1:3000
read -rsp '个人 API Key: ' API_KEY
echo
curl -fsS "$BASE/v1/models" -H "Authorization: Bearer $API_KEY"
```

`data` 中的 `id` 可作为请求的 `model`。图片条目标有 `"type":"image"`，音频条目标有 `"type":"audio"`。列表为空时，请检查号池和密钥授权。模型的名称由账号返回的目录和本服务的线路别名共同决定，不能据此确认远端实际执行的内部版本。

## 对话

把 `MODEL` 设为上一步得到的对话模型 ID。要接收增量结果，在请求体中加入 `"stream":true`，curl 可配合 `-N`。

```bash
read -rp '对话模型 ID: ' MODEL
curl -fsS "$BASE/v1/chat/completions" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d "{\"model\":\"$MODEL\",\"messages\":[{\"role\":\"user\",\"content\":\"用一句话描述清晨的海边。\"}]}"
```

也可使用 `POST /v1/responses` 的 `input` 字段，或 `POST /v1/messages` 的 `messages` 数组。各接口只实现兼容字段的子集，管理后台的「API」页有请求示例。

## 图片

生成时省略 `model` 会从当前密钥可用的生图模型中选择。指定线路时，请完整复制模型列表中的 ID。支持 `n` 为 1 到 10 的整数。默认返回 `b64_json`，改为 `url` 后会收到临时链接及 `asset_id`。

```bash
curl -fsS "$BASE/v1/images/generations" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d '{"prompt":"白底蓝墨水的山脉插画","n":1,"response_format":"url"}'
```

编辑图片使用表单提交。把 `input.png` 换成自己的参考图。需要多张参考图时可重复使用 `image` 字段。

```bash
curl -fsS "$BASE/v1/images/edits" \
  -H "Authorization: Bearer $API_KEY" \
  -F 'image=@input.png' -F 'prompt=将天空改成暮色' -F 'response_format=url'
```

使用图片所有者的密钥重新签发链接。`ttl_seconds` 可设为 1 到 604800 秒。新签发的链接不会使旧链接立即过期。

```bash
read -rp '图片 asset_id: ' ASSET_ID
curl -fsS "$BASE/api/assets/$ASSET_ID/link" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d '{"ttl_seconds":600}'
```

撤销这张图片已签发的全部链接，原图仍然保留。

```bash
curl -fsS -X DELETE "$BASE/api/assets/$ASSET_ID/links" \
  -H "Authorization: Bearer $API_KEY"
```

## 音频

使用有语音权限的密钥合成 MP3，或把本地录音转为文字。两项权限可分别授予。

```bash
curl -fsS "$BASE/v1/audio/speech" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"gpt-tts","input":"早上好","voice":"cove","response_format":"mp3"}' \
  -o speech.mp3

curl -fsS "$BASE/v1/audio/transcriptions" \
  -H "Authorization: Bearer $API_KEY" \
  -F 'model=gpt-transcribe' -F 'file=@speech.mp3'
```

## 排查问题

| 现象 | 检查项 |
| --- | --- |
| HTTP 401 | 密钥是否已停用、输入有误或缺少 Bearer 请求头 |
| HTTP 403 | 当前密钥的模型授权、账号套餐和生图线路是否匹配 |
| 图片链接打不开 | 服务外部地址、链接有效期、文件是否仍在或链接是否已撤销 |
| 列表缺少某个模型 | 用管理员身份刷新号池可用模型，检查额度，再核对个人密钥授权 |
