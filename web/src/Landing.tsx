import { useEffect, useState } from 'react'
import { ArrowRight, AudioLines, Braces, Copy, Github, ImagePlus, MessageSquare, Moon, Sun } from 'lucide-react'
import { notice, report } from './api'
import { Icon } from './ui'
import { imageExample } from './site'
import brand from '../brand.png'
import demo from './landing-demo.webp'

const repository = 'https://github.com/ZaunEkko/chatgpt2api'

const features = [
  {
    icon: MessageSquare,
    title: '聊天',
    text: '多轮对话，支持思考强度、联网搜索和图片输入，回复逐段显示。',
  },
  {
    icon: ImagePlus,
    title: '文生图与改图',
    text: '一次生成多张，可选 PNG、JPEG、WebP 和 GIF 动图，支持透明背景与局部重绘。',
  },
  {
    icon: AudioLines,
    title: '语音',
    text: '把文字合成为语音，或把录音转写成文字。',
  },
  {
    icon: Braces,
    title: 'OpenAI 兼容 API',
    text: '用个人密钥接入自己的应用，常见客户端填上地址即可使用。',
  },
]

export default function Landing({ version, onLogin }: { version: string; onLogin: () => void }) {
  const sample = imageExample(location.origin)
  const [dark, theme] = useState(document.documentElement.dataset.theme === 'dark')
  // Same key as the workspace, so the choice carries over after sign-in.
  function toggle() {
    const next = dark ? 'light' : 'dark'
    localStorage.setItem('appearance', next)
    document.documentElement.dataset.theme = next
    theme(!dark)
  }
  useEffect(() => {
    document.title = 'chatgpt2api · 自托管的 AI 创作台'
  }, [])
  return (
    <div className="landing">
      <header>
        <a href="/" className="landing-brand">
          <img src={brand} alt="" />
          <b>chatgpt2api</b>
        </a>
        <div className="landing-nav">
          <Icon label={dark ? '浅色' : '深色'} onClick={toggle}>
            {dark ? <Sun size={17} /> : <Moon size={17} />}
          </Icon>
          <a href={repository} target="_blank" rel="noreferrer" className="button">
            <Github size={16} /> GitHub
          </a>
          <button className="primary" onClick={onLogin}>
            登录
          </button>
        </div>
      </header>
      <main>
        <section className="landing-hero">
          <h1>自托管的 AI 创作台</h1>
          <p>在浏览器里聊天、画图、转写录音。用同一把密钥，把这些能力接入自己的应用。</p>
          <div className="landing-actions">
            <button className="primary" onClick={onLogin}>
              进入工作台 <ArrowRight size={16} />
            </button>
            <a href={repository + '/blob/main/docs/api.md'} target="_blank" rel="noreferrer" className="button">
              API 文档
            </a>
          </div>
          <img
            className="landing-demo"
            src={demo}
            width={1164}
            height={588}
            alt="创作台生图演示：选择模型、质量和比例，生成雨夜霓虹街头的橘猫"
          />
        </section>
        <section className="landing-features">
          {features.map(({ icon: Icon, title, text }) => (
            <article key={title}>
              <Icon size={20} />
              <h3>{title}</h3>
              <p>{text}</p>
            </article>
          ))}
        </section>
        <section className="landing-api">
          <div>
            <h2>一条请求接入</h2>
            <p>在工作台的「API」页面查看密钥可用的模型，把地址换成本站即可。</p>
          </div>
          <div className="landing-code">
            <button
              className="icon"
              aria-label="复制示例"
              onClick={() =>
                navigator.clipboard
                  .writeText(sample)
                  .then(() => notice('已复制'))
                  .catch(report)
              }
            >
              <Copy size={14} />
            </button>
            <pre>
              <code>{sample}</code>
            </pre>
          </div>
        </section>
      </main>
      <footer>
        <span>chatgpt2api{version && ' · v' + version}</span>
        <a href={repository} target="_blank" rel="noreferrer">
          开源于 GitHub
        </a>
      </footer>
    </div>
  )
}
