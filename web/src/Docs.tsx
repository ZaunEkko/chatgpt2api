import { useEffect, useState } from 'react'
import { Copy, ArrowLeft } from 'lucide-react'
import { api, copy, type Session } from './api'
import type { Model } from './models'
import { Page } from './ui'
export default function Docs({ user }: { user: Session }) {
  const [models, setModels] = useState<Model[]>([])
  const [state, setState] = useState<'loading' | 'ready' | 'error'>('loading')
  useEffect(() => {
    let active = true,
      running = false
    // The web catalog also includes models with external access turned off.
    // Only use the current key's external catalog for examples and navigation.
    const refresh = async () => {
      if (document.hidden || running) return
      running = true
      try {
        const { data } = await api<{ data: Model[] }>('/v1/models')
        if (!active) return
        setModels(data)
        setState('ready')
      } catch {
        if (!active) return
        setModels([])
        setState('error')
      } finally {
        running = false
      }
    }
    refresh()
    const timer = window.setInterval(refresh, 30000)
    window.addEventListener('focus', refresh)
    document.addEventListener('visibilitychange', refresh)
    return () => {
      active = false
      clearInterval(timer)
      window.removeEventListener('focus', refresh)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [user.subjectId, user.role])
  const admin = user.role === 'admin',
    base = location.origin
  const example = (type?: string) =>
    models.find((m) => m.type === type && m.default) ?? models.find((m) => m.type === type)
  const chat = example()
  const image = example('image')
  const audio = (id: string) => models.some((m) => m.type === 'audio' && m.id === id)
  const question = { role: 'user', content: '用一句话描述清晨的海边。' }
  const endpoints: [boolean, string, string, string, object | string, string?][] = [
    [true, '模型列表', '/v1/models', 'data[].id 是调用时填写的模型名称，图片线路见 route。', ''],
    [
      !!image,
      '图片生成',
      '/v1/images/generations',
      'n 为 1–10 张。只传 prompt 时用同一描述生成多张；逐张生成可传 prompts: ["日出", "日落"] 和 n: 2，prompt 作为共同要求。数量不符会拒绝请求。size 为尺寸，quality 为质量。output_format 可选 png（默认）、jpeg、webp、gif，background 可选 auto、transparent、opaque，output_compression 为 jpeg 和 webp 的压缩率 0–100；上游未按要求返回 jpeg 或 webp 时会在本地转码。GIF 只有原生图片模型支持，模型为 auto 时自动选用。改图可传 input_fidelity（low 或 high）和 mask。stream 为 true 时可用 partial_images（0–3）先接收预览。返回的 output_format 和 size 以实际图片为准。上游拒绝的参数以 400 原样返回，上游故障返回 503。返回 data[].url 和 asset_id，链接一小时有效。改用 b64_json 可获取图片内容。部分成功时只返回成功项，index 从 0 开始，failed_count 为失败张数。',
      { model: image?.id, prompt: '白底蓝墨水山脉插画', n: 1, size: '1024x1024', response_format: 'url' },
    ],
    [
      !!image,
      '图片编辑',
      '/v1/images/edits',
      '使用 multipart 表单上传参考图，多个文件可重复传入 image。逐张改图时按顺序重复传入 prompts，条数须等于 n；所有图片共用参考图和 prompt。生成和编辑的结果会同步到你的创作记录。',
      '-F "image=@input.png" -F "model=' +
        (image?.id || 'auto') +
        '" -F "prompt=将天空改成暮色" -F "response_format=url"',
    ],
    [
      !!chat,
      '聊天补全',
      '/v1/chat/completions',
      'messages 为消息数组；可加 stream: true 流式接收。正文见 choices[0].message.content。',
      { model: chat?.id || 'auto', messages: [question] },
    ],
    [
      !!chat,
      'Responses',
      '/v1/responses',
      'input 可传文本或消息数组。支持 web_search。回复在 output 中。',
      { model: chat?.id || 'auto', input: question.content },
    ],
    [
      !!chat,
      'Messages',
      '/v1/messages',
      '传入 messages 数组，返回 content。',
      { model: chat?.id || 'auto', messages: [question], max_tokens: 512 },
    ],
    [
      audio('gpt-tts'),
      '语音合成',
      '/v1/audio/speech',
      '传入 input 和 voice，返回音频文件。',
      { model: 'gpt-tts', input: '早上好。', voice: 'cove', response_format: 'mp3' },
      ' -o speech.mp3',
    ],
    [
      audio('gpt-transcribe'),
      '语音转写',
      '/v1/audio/transcriptions',
      '上传音频文件，结果见 text。未识别到文字时返回 422。',
      '-F "file=@speech.mp3" -F "model=gpt-transcribe"',
    ],
    [admin, '任务状态', '/api/tasks?type=image_generation', '管理员查询自己的网页任务，可用 ids 筛选。', ''],
  ]
  const available = endpoints.filter(([show]) => show || admin)
  return (
    <Page
      title="API 接入"
      actions={
        <a href="/chat">
          <ArrowLeft />
          返回创作台
        </a>
      }
    >
      <div className="layout">
        <nav>
          {[['start', '接入说明'], ['models', '可用模型'], ...available.map((e) => [e[2], e[1]])].map(
            ([id, label]) => (
              <button
                key={id}
                onClick={() => document.getElementById(id)?.scrollIntoView({ behavior: 'smooth' })}
              >
                {label}
              </button>
            ),
          )}
        </nav>
        <article className="stack">
          <section className="stack" id="start">
            <h2>接入说明</h2>
            <p>
              {admin
                ? '管理员可使用全部接口。'
                : '这里只显示当前密钥可调用的外部接口。网页与 API 共用密钥和每日额度。'}
            </p>
            <div className="grid2">
              {[
                ['Base URL', base + '/v1'],
                ['API Key', '••••••••••••••••'],
              ].map(([label, value], i) => (
                <button
                  className="panel between"
                  key={label}
                  onClick={() => copy(i ? user.key : value)}
                  title={'复制 ' + label}
                >
                  <span>
                    <small>{label}</small>
                    <code>{value}</code>
                  </span>
                  <Copy />
                </button>
              ))}
            </div>
            <p>点击上方卡片复制。示例使用 Bash，请先将密钥读入 API_KEY 变量。只在可信客户端使用登录密钥。</p>
            <pre>read -rsp 'API Key: ' API_KEY</pre>
          </section>
          <section id="models">
            <h2>可用模型</h2>
            <div className="row wrap">
              {models.map((m) => (
                <button key={m.id} onClick={() => copy(m.id)}>
                  <code>{m.id}</code>
                  <small>{m.route}</small>
                </button>
              ))}
              {state === 'loading' && <p>正在读取可用模型…</p>}
              {state === 'error' && <p role="alert">暂时无法获取接口权限，请稍后刷新。</p>}
              {state === 'ready' && !models.length && (
                <p>
                  {admin
                    ? '号池暂无可用模型，请先接入账号。'
                    : '当前没有可用于外部调用的模型，请联系管理员检查授权。'}
                </p>
              )}
            </div>
          </section>
          {available.map(([, name, url, desc, body, extra]) => {
            const cmd =
              'curl "' +
              base +
              url +
              '" \\\n  -H "Authorization: Bearer $API_KEY"' +
              (body
                ? ' \\\n  ' +
                  (typeof body === 'string'
                    ? body
                    : '-H "Content-Type: application/json" \\\n  -d \'' + JSON.stringify(body) + "'")
                : '') +
              (extra || '')
            return (
              <section id={url} key={url} className="stack tight">
                <header>
                  <h2>{name}</h2>
                  <button onClick={() => copy(cmd)}>
                    <Copy />
                    复制示例
                  </button>
                </header>
                <div className="row">
                  <span className="badge">{body ? 'POST' : 'GET'}</span>
                  <code>{url}</code>
                </div>
                <p>{desc}</p>
                <pre>{cmd}</pre>
              </section>
            )
          })}
          <p>401：检查密钥。403：检查外部开关、模型和线路。429：检查额度和并发；如有 Retry-After，请等待相应秒数后再试。</p>
        </article>
      </div>
    </Page>
  )
}
