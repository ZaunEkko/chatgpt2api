# API 示例

[返回项目首页](../README.md) · [部署与更新](deployment.md)

网页与外部客户端共用同一把个人密钥。在「API」里复制 Base URL 和密钥，按当前授权查看示例。管理员在「密钥」中选择模型和外部 API 类别。`/v1/models` 只列出当前可外部调用的模型。

| 类别 | 个人密钥的外部默认值 | 网页与 API 共用的每日用量 |
| --- | --- | --- |
| 聊天 | 关闭 | 每次成功问答计 1 次 |
| 图片 | 开启 | 生成和编辑按实际成功图片张数计数，另有生图并发上限 |
| 语音 | 开启 | 每次成功合成或转写计 1 次，共用一个计数器 |

管理员不受个人额度限制。每日额度按服务器本地时间零点重置，`0` 表示不限制。外部开关只控制 API 类别，不改变网页的模型授权。「API」页的目录、正文和示例只显示本密钥可调用的接口。未开启外部聊天或没有授权文本模型时，不显示聊天补全、Responses 和 Messages，对应请求返回 HTTP 403。原有个人密钥沿用原模型授权；未设外部权限的密钥采用上表默认值，未设用量限制时不限额。

以下示例使用 Bash 和 curl，`BASE` 填服务根地址。反向代理部署时改为实际的 HTTPS 地址。

```bash
BASE=http://127.0.0.1:3000
read -rsp '个人 API Key: ' API_KEY
echo
curl -fsS "$BASE/v1/models" -H "Authorization: Bearer $API_KEY"
```

`data` 中的 `id` 可作为请求的 `model`。图片条目标有 `"type":"image"` 和 `"output_modalities":["image"]`，对话条目标有 `"output_modalities":["text"]`，音频条目标有 `"type":"audio"`。通用客户端可按 `output_modalities` 区分生图模型。列表为空时，请检查号池和密钥授权。模型的名称由账号返回的目录和本服务的线路别名共同决定，不能据此确认远端实际执行的内部版本。

网页聊天展示规范名称，如 `gpt-5.6-luna`，服务会按账号还原请求 ID。图片条目的 `route` 区分 `web` 和 `codex`。`gpt-image-2` 对应网页，`codex-gpt-image-2` 对应 Codex。旧的套餐前缀仍可用于限定账号。

账号目录没有列出具体图片模型时，Plus 和 Pro 的 Codex 线路提供 2.5、2.6 各自的 `-flare` 和 `-sunburst` 预设，例如 `gpt-image-2.6-flare`。这些名称直接请求对应的图片接口，失败不会改用默认版本。管理员需要分别授权，实际可用性取决于账号权限。

## 对话

请先让管理员开启外部聊天，并把 `MODEL` 设为上一步得到的对话模型 ID。要接收增量结果，在请求体中加入 `"stream":true`，curl 可配合 `-N`。

```bash
read -rp '对话模型 ID: ' MODEL
curl -fsS "$BASE/v1/chat/completions" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d "{\"model\":\"$MODEL\",\"messages\":[{\"role\":\"user\",\"content\":\"用一句话描述清晨的海边。\"}]}"
```

也可使用 `POST /v1/responses` 的 `input` 字段，或 `POST /v1/messages` 的 `messages` 数组。各接口只实现兼容字段的子集，「API」页有请求示例。

## 图片

生成时省略 `model` 会从当前密钥可用的生图模型中选择。指定线路时，请完整复制模型列表中的 ID。支持 `n` 为 1 到 10 的整数。默认返回 `b64_json`，改为 `url` 后会收到临时链接及 `asset_id`。

对于 Codex 原生图片请求，`data[].upstream_model` 和 `data[].upstream_size` 分别记录上游回报的模型和尺寸，缺失时省略。上游可能只返回通用名称 `gpt-image-2-codex`，此时无法确认具体版本。请求不会自动换用其他模型；明确返回其他版本时停止重试。

```bash
curl -fsS "$BASE/v1/images/generations" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d '{"prompt":"白底蓝墨水的山脉插画","n":1,"response_format":"url"}'
```

输出选项与官方 Images API 相同，生成和编辑都可使用：

| 字段 | 取值 | 说明 |
| --- | --- | --- |
| `output_format` | `png`（默认）、`jpeg`、`webp`、`gif` | `jpg` 视同 `jpeg`。`gif` 能否返回动图取决于上游模型 |
| `background` | `auto`、`transparent`、`opaque` | 透明背景需要 `png` 或 `webp`，与 `jpeg` 同时传入返回 400 |
| `output_compression` | 0–100 的整数 | 只对 `jpeg`、`webp` 生效，其他格式忽略 |
| `input_fidelity` | `low`、`high` | 仅改图。`high` 更贴近参考图的细节，如人脸和标志 |
| `mask` | 与第一张参考图同尺寸的 PNG | 仅改图。透明区域为要修改的部分 |
| `partial_images` | 0–3 的整数 | 需同时传 `stream: true`，生成中先推送低清预览 |

格式和背景在 Codex 线路由上游生成。上游没有按要求返回 `jpeg` 或 `webp` 时，服务在本地转码：JPEG 把透明区域铺成白色，WebP 为无损编码并保留透明，调用日志会注明。网页线路无法生成 GIF 动图或透明背景，会返回上游原图并在日志中注明。只有原生图片模型（如 `gpt-image-2.6-flare`）能返回 GIF：模型为 `auto` 或省略时自动改用密钥可用的原生模型；明确指定其他模型时，上游拒绝的原因会以 HTTP 400 原样返回。Codex 线路把蒙版和 `input_fidelity` 原样交给上游，网页线路仍按蒙版合成参考图。响应顶层的 `output_format` 和 `size` 读取自实际返回的第一张图，不是请求值，客户端应以它们为准。保存的文件按实际格式命名，例如 `.webp`、`.gif`。

```json
{"prompt":"扁平风格的金币图标","output_format":"webp","background":"transparent","output_compression":80,"response_format":"url"}
```

生成和编辑结果会同步至相同密钥的创作记录，使用 `b64_json` 也会同步。一次请求保留一条记录。历史预览使用登录身份读取，临时链接过期不会影响原图。旧版本的 API 请求不会自动补录。

改图时上传的参考图随记录保存，只有本人和管理员能查看，不进入图库；同一张图重复上传只存一份。删除最后一条用到它的记录时一并删除，图片保留天数对它同样有效。蒙版不保存。

逐张生成时，`prompts` 数组里的每一项对应一张图，`prompt` 可选，用于补充共同要求。例：

```json
{"n":3,"prompt":"水彩风格，柔和暖色","prompts":["海边日出","山顶正午","湖畔日落"],"response_format":"url"}
```

使用 multipart 改图时按顺序重复传入 `prompts` 字段，所有输出共用参考图。省略 `n` 时始终按 1 张处理，描述条数不符或单项为空会在预留额度前返回 400。只传 `prompt` 时每张沿用同一段提示词，接口不会根据文字增加张数。

批量任务先预留 `n` 张额度，按并发上限分批执行。部分成功时，响应中 `partial: true`、`failed_count` 表示失败张数，`data` 只包含成功项，`index` 为从 0 开始的原始位置。例如请求 3 张，返回下标 0、2，表示第 2 张失败，实际扣 2 张。请勿重复提交整个批次。API 改图不会在历史中保存上传的原始文件，重试需重新提供参考图。

设置 `stream: true` 和 `partial_images` 后，响应为事件流。每张图先发送 `image_generation.partial_image`（改图为 `image_edit.partial_image`）预览事件，字段有 `index`（第几张）、`partial_image_index` 和 `b64_json`；完成时发送 `image_generation.completed`，内容与 `data` 中对应项相同。最后仍发送 `object` 为 `image.generation.result` 的汇总事件和 `data: [DONE]`，旧客户端无需修改。流开始后出错时，以 `event: error` 发送与普通响应相同的 `error` 对象。预览需要上游支持：目前 Codex 上游不发送预览事件，其他线路也没有预览，此时直接返回结果。

编辑图片使用表单提交。把 `input.png` 换成自己的参考图。需要多张参考图时可重复使用 `image` 字段。

```bash
curl -fsS "$BASE/v1/images/edits" \
  -H "Authorization: Bearer $API_KEY" \
  -F 'image=@input.png' -F 'prompt=将天空改成暮色' -F 'response_format=url'
```

使用开通外部图片 API 的图片所有者密钥重新签发链接。`ttl_seconds` 可设为 1 到 604800 秒。新签发的链接不会使旧链接立即过期。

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

使用有语音权限的密钥合成 MP3，或把本地录音转为文字。两项共用「合成与转写」开关，可分别授权模型。

```bash
curl -fsS "$BASE/v1/audio/speech" \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"gpt-tts","input":"早上好","voice":"cove","response_format":"mp3"}' \
  -o speech.mp3

curl -fsS "$BASE/v1/audio/transcriptions" \
  -H "Authorization: Bearer $API_KEY" \
  -F 'model=gpt-transcribe' -F 'file=@speech.mp3'
```

转写未识别到文字时返回 HTTP 422，错误说明见 `detail.error`。可先试听录音，确认有清晰的人声后再提交。

## 排查问题

| 现象 | 检查项 |
| --- | --- |
| HTTP 401 | 密钥是否已停用、输入有误或缺少 Bearer 请求头 |
| HTTP 403 | 当前密钥的外部开关、模型、套餐和生图线路是否匹配 |
| HTTP 400 · `invalid_value` 等 | 上游拒绝了请求参数，`error.message` 为上游原文，例如所选模型不支持 GIF。修改参数后再试，服务不会换账号重试 |
| HTTP 503 · `upstream_error` | 上游暂时失败。不再返回 502，避免经过 Cloudflare 等代理时错误说明被替换成网关页面 |
| HTTP 422 · `image_model_mismatch` | 上游明确返回了不匹配的模型，服务已停止自动重试 |
| HTTP 429 · `upstream_rate_limit` | 上游暂时限额，按 `Retry-After` 给出的秒数等待后再试。Codex 生图会暂时跳过受限账号 |
| 其他 HTTP 429 | 每日额度是否用完、请求张数是否超过剩余额度，或是否已有任务占满并发 |
| 图片链接打不开 | 服务外部地址、链接有效期、文件是否仍在或链接是否已撤销 |
| 列表缺少某个模型 | 用管理员身份刷新号池可用模型，检查额度，再核对个人密钥授权 |
