import { useEffect, useMemo, useRef, useState } from 'react'
import {
  SlidersHorizontal,
  SquarePen,
  Trash2,
  PanelLeft,
  RefreshCw,
  Plus,
  ArrowUp,
  MessageSquare,
  Image,
  AudioLines,
  Globe,
  Download,
  ImagePlus,
  X,
  Copy,
  RotateCcw,
  History,
} from 'lucide-react'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { api, request, respond, copy, report, asData, notice, type Session } from './api'
import { studioAsset, previewUrl, settingsKey, preferred, imageLabel, type Model } from './models'
import { Icon, Select, Tabs, Preview, Modal } from './ui'
import { imagePlan, imagePayload, type Batch } from './imagePlan'
import { Parameters, RecordAudio, initial, type Params } from './Composer'
import brand from './logo.png'
type Mode = 'chat' | 'image' | 'speech' | 'transcription'
type Ref = { name: string; url: string }
type Turn = {
  batch?: Batch
  model: string
  prompt: string
  references: Ref[]
  settings: Params
  source?: string
  failed_count?: number
}
type Part = {
  type: string
  url?: string
  image_url?: { url: string }
  text?: string
  task_id?: string
  status?: string
  error?: string
  name?: string
  index?: number
  format?: string
}
type Message = {
  role: string
  content: string | Part[]
  image_turn?: Turn
  interrupted?: boolean
  pending_chat?: string
}
type Row = { id: number; type: Mode; title: string; model?: string }
type Entry = Row & { messages: Message[] }
type Task = {
  id: number
  history_id: number
  model?: string
  status: string
  error?: string
  results: { url: string; position: number }[]
}
type Usage = {
  used: number
  reserved?: number
  daily_images: number
  chats: number
  daily_chats: number
  audio: number
  daily_audio: number
  quota?: number
}
const parts = (msg: Message): Part[] => (Array.isArray(msg.content) ? msg.content : [])
const running = (p: Part) => p.status === 'running' || p.status === 'queued'
const text = (m: Message) =>
  typeof m.content === 'string' ? m.content : parts(m).find((p) => p.type === 'text')?.text || ''
const render = (value: string) =>
  DOMPurify.sanitize(marked.parse(value, { async: false }), {
    FORBID_TAGS: ['img', 'video', 'audio', 'form', 'style', 'input'],
  })
const photo = (p: Part) =>
  studioAsset((p.type === 'image_url' ? p.image_url?.url : p.type === 'image_task' ? p.url : '') || '')
const icons = {
  chat: MessageSquare,
  image: Image,
  speech: AudioLines,
  transcription: AudioLines,
}
const titles = {
  chat: '今天想聊点什么？',
  image: '把想法变成画面',
  speech: '文字转语音',
  transcription: '把语音转成文字',
}
const prompts = {
  chat: '输入问题',
  image: '描述想要生成的画面',
  speech: '输入要朗读的文字',
  transcription: '',
}
function taskParts(task: Task, n: number): Part[] {
  return Array.from({ length: n }, (_, index) => {
    const url = task.results?.find((item) => item.position === index)?.url
    return {
      type: 'image_task',
      index: index + 1,
      task_id: String(task.id),
      url: studioAsset(url || ''),
      status: url ? 'success' : task.status === 'partial' ? 'error' : task.status,
      error: url ? '' : task.error,
    }
  })
}
function updateImages(m: Message, tasks: Task[]): Message {
  if (!parts(m).some(running)) return m
  const content = parts(m).map((p) => {
    if (!running(p)) return p
    const task = tasks.find((t) => String(t.id) === p.task_id)
    if (!task) return { ...p, status: 'error', error: '任务不存在或已过期' }
    if (task.status === 'queued' || task.status === 'running') return p
    const pos = parts(m)
      .filter((x) => x.task_id === p.task_id)
      .indexOf(p)
    return { ...taskParts(task, pos + 1)[pos], index: p.index }
  })
  return { ...m, content }
}
function Waiting({ label }: { label: string }) {
  const [seconds, elapsed] = useState(0)
  useEffect(() => {
    const start = Date.now()
    const timer = window.setInterval(() => elapsed(Math.floor((Date.now() - start) / 1000)), 1000)
    return () => window.clearInterval(timer)
  }, [])
  return (
    <div className="waiting row">
      <span aria-hidden="true" className="pulse" />
      <span role="status">{label}</span>
      {seconds > 0 && <span aria-hidden="true">· {seconds} 秒</span>}
    </div>
  )
}

export default function Studio({ user }: { user: Session }) {
  const admin = user.role === 'admin',
    subject = user.role + ':' + user.subjectId
  const [list, rows] = useState<Row[]>([]),
    [entry, show] = useState<Entry>(),
    [mode, switchMode] = useState<Mode>('chat'),
    [model, choose] = useState(''),
    [catalog, models] = useState<Model[]>([]),
    [ready, loaded] = useState(false)
  const [usage, budget] = useState<Usage>(),
    [input, write] = useState(''),
    [refs, images] = useState<Ref[]>([]),
    [audio, file] = useState<File | null>(null),
    [params, set] = useState(initial),
    [effort, think] = useState(''),
    [search, web] = useState(false),
    [voice, speak] = useState('cove'),
    [format, encode] = useState('mp3')
  const [busy, lock] = useState(false),
    [whole, setWhole] = useState(false),
    [stage, setStage] = useState(''),
    [review, showReview] = useState(false),
    [side, toggle] = useState(false),
    [preview, zoom] = useState<{ images: string[]; start: number }>()
  const scroll = useRef<HTMLDivElement>(null),
    upload = useRef<HTMLInputElement>(null),
    current = useRef<number | undefined>(undefined),
    alive = useRef(true),
    chat = useRef<AbortController | null>(null),
    revision = useRef(0),
    selection = useRef(0),
    follow = useRef(true)
  const audioMode = mode === 'speech' || mode === 'transcription',
    trans = mode === 'transcription',
    isImage = mode === 'image'
  const plan = useMemo(() => (isImage ? imagePlan(input) : {}), [isImage, input])
  const batch = whole ? undefined : plan.batch
  const mismatch = batch && batch.items.length !== params.count
  const available =
    !admin && usage?.daily_images
      ? Math.max(0, usage.daily_images - usage.used - (usage.reserved || 0))
      : undefined
  const options = (type: Mode, all = catalog) =>
    all.filter((m) =>
      type === 'chat'
        ? !m.type
        : type === 'image'
          ? m.type === 'image'
          : m.id === (type === 'speech' ? 'gpt-tts' : 'gpt-transcribe'),
    )
  const choices = options(mode)
  const pick = (m: Mode, all = catalog) =>
    preferred(options(m, all), localStorage.getItem(settingsKey(subject, m)))
  function remember(kind: Mode, id: string) {
    models((all) => {
      const choices = options(kind, all)
      return all.map((m) => (choices.includes(m) ? { ...m, recent: m.id === id } : m))
    })
    localStorage.removeItem(settingsKey(subject, kind))
  }
  function change(m: Mode, all = catalog) {
    selection.current++
    switchMode(m)
    choose(pick(m, all))
    web(false)
    think('')
    if (m === 'speech' || m === 'transcription') images([])
  }
  const activeKey = 'studio:open:' + subject
  function activate(id?: number) {
    current.current = id
    if (id) sessionStorage.setItem(activeKey, String(id))
    else sessionStorage.removeItem(activeKey)
  }
  async function refresh() {
    const id = ++revision.current
    const data = await api<Row[]>('/api/conversations')
    if (id === revision.current) rows(data)
    return data
  }
  async function updateBudget() {
    budget(await api<Usage>(admin ? '/api/accounts/summary' : '/api/studio/usage'))
  }
  async function load(first = false) {
    const version = selection.current
    const all = (await api<{ data: Model[] }>('/api/studio/models')).data
    if (!alive.current) return
    models(all)
    loaded(true)
    if (version !== selection.current) return
    const next = first
      ? (['chat', 'image', 'speech', 'transcription'] as Mode[]).find((m) => options(m, all).length) || 'chat'
      : mode
    change(next, all)
    return all
  }
  useEffect(() => {
    alive.current = true
    const saved = Number(sessionStorage.getItem(activeKey))
    const version = selection.current
    refresh().catch(report)
    const loading = load(true)
    if (saved) {
      // Start reading the active conversation without waiting for the catalog.
      const thread = api<Entry>('/api/conversations/' + saved, undefined, 'GET', AbortSignal.timeout(25000))
      thread
        .then((e) => {
          if (!alive.current || selection.current !== version || current.current) return
          activate(e.id)
          show(e)
        })
        .catch(() => {})
      Promise.all([loading, thread])
        .then(([all, e]) => {
          if (
            !alive.current ||
            !all ||
            selection.current !== version + 1 ||
            (current.current && current.current !== saved)
          )
            return
          if (!current.current) {
            activate(e.id)
            show(e)
          }
          restoreMode(e, all)
        })
        .catch(report)
    } else loading.catch(report)
    const sync = () => {
      if (!document.hidden) {
        refresh().catch(report)
        updateBudget().catch(report)
      }
    }
    updateBudget().catch(report)
    const timer = setInterval(sync, 20000)
    window.addEventListener('focus', sync)
    return () => {
      alive.current = false
      clearInterval(timer)
      window.removeEventListener('focus', sync)
    }
  }, [])
  useEffect(() => {
    if (follow.current && scroll.current) scroll.current.scrollTop = scroll.current.scrollHeight
  }, [entry, busy])
  function display(e: Entry) {
    if (current.current !== e.id) return
    // Keep any images resolved while a new reply was streaming.
    const offset = entry?.messages.length ?? 0
    show((prev) =>
      prev?.id === e.id && e.messages.length > offset
        ? { ...e, messages: [...prev.messages.slice(0, offset), ...e.messages.slice(offset)] }
        : e,
    )
  }
  async function save(e: Entry) {
    display(e)
    await api('/api/conversations/' + e.id, { messages: e.messages, model: e.model, type: e.type }, 'PATCH')
  }
  const pendingIds = [
    ...new Set(
      entry?.messages
        .flatMap(parts)
        .filter(running)
        .map((p) => p.task_id)
        .filter(Boolean),
    ),
  ].join(',')
  const pendingChat = entry?.messages.some((m) => m.pending_chat)
  useEffect(() => {
    const id = entry?.id
    if (!id || (!pendingIds && !pendingChat)) return
    let stopped = false,
      timer: number,
      failures = 0
    const started = Date.now()
    async function tick() {
      try {
        if (pendingChat && !busy) {
          const latest = await api<Entry>(
            '/api/conversations/' + id,
            undefined,
            'GET',
            AbortSignal.timeout(15000),
          )
          if (!stopped && current.current === id) show(latest)
        } else if (pendingIds) {
          const { items } = await api<{ items: Task[] }>(
            '/api/tasks?ids=' + pendingIds,
            undefined,
            'GET',
            AbortSignal.timeout(15000),
          )
          if (stopped) return
          if (
            items.some((t) => t.status !== 'queued' && t.status !== 'running') ||
            items.length !== pendingIds.split(',').length
          ) {
            updateBudget().catch(report)
            const last = items.find((t) => t.status === 'success' || t.status === 'partial')
            if (last?.model) remember('image', last.model)
            show((prev) =>
              prev && prev.id === id
                ? { ...prev, messages: prev.messages.map((m) => updateImages(m, items)) }
                : prev,
            )
          }
        }
        failures = 0
      } catch (e) {
        if (!stopped && ++failures === 2) notice('暂时无法获取进度，正在重新连接。')
      }
      if (stopped) return
      if (Date.now() - started > 15 * 60_000) {
        notice('进度更新已暂停，请重新打开记录查看结果。')
        return
      }
      timer = window.setTimeout(tick, failures ? 5000 : 2000)
    }
    timer = window.setTimeout(tick, 300)
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [entry?.id, pendingIds, pendingChat, busy])
  async function select(row?: Row, all = catalog) {
    if (busy) return
    setWhole(false)
    selection.current++
    activate(row?.id)
    toggle(false)
    follow.current = true
    show(undefined)
    write('')
    images([])
    file(null)
    if (!row) {
      change(mode)
      load().catch(report)
      return
    }
    const e = await api<Entry>('/api/conversations/' + row.id, undefined, 'GET', AbortSignal.timeout(25000))
    if (current.current !== e.id) return
    restoreMode(e, all)
    show(e)
  }
  function restoreMode(e: Entry, all: Model[]) {
    const last = e.messages.at(-1)?.image_turn
    const next = last ? 'image' : e.type
    if (options(next, all).length) {
      change(next, all)
      const saved = last?.model || e.model
      if (saved && options(next, all).some((m) => m.id === saved)) choose(saved)
      if (last?.settings) set({ ...initial, ...last.settings })
    }
  }
  async function remove(row?: Row) {
    if (!confirm(row ? '确定删除这条创作记录？' : '清空全部创作记录？')) return
    await api('/api/conversations' + (row ? '/' + row.id : ''), undefined, 'DELETE')
    if (!row || current.current === row.id) {
      activate()
      show(undefined)
    }
    await refresh()
  }
  async function attach(files: File[]) {
    const items = await Promise.all(
      files.map(async (f) => {
        if (!f.type.startsWith('image/') || f.size > 10485760) throw Error('请使用 10 MB 以内的图片')
        return { url: await asData(f), name: f.name }
      }),
    )
    images((old) => [...old, ...items])
  }
  function reuse(turn: Turn) {
    change('image')
    setWhole(!turn.batch && !!imagePlan(turn.prompt).batch)
    if (options('image').some((m) => m.id === turn.model)) choose(turn.model)
    write(turn.prompt)
    images(turn.references || [])
    set({ ...initial, ...turn.settings })
  }
  function turnMeta(prompt: string) {
    return {
      id: entry?.id || 0,
      offset: entry?.messages.length || 0,
      title: (prompt || '图片提问').slice(0, 30),
    }
  }
  async function generate(turn: Turn, retryIndex?: number, retryMessage?: number) {
    const studio = {
      ...turnMeta(turn.prompt),
      prompt: turn.prompt,
      settings: turn.settings,
      retry_index: retryIndex,
      retry_message: retryMessage,
      references: turn.references.map((r) => (r.url.startsWith('/assets/') ? r.url : '')),
    }
    const signal = AbortSignal.timeout(90000)
    const { ratio, width, height, quality, format, background } = {
      ...initial,
      ...turn.settings,
    }
    const body = {
      model: turn.model,
      ...imagePayload(turn.prompt, turn.settings.count, turn.batch, retryIndex),
      size: ratio === 'auto' ? 'auto' : width + 'x' + height,
      quality,
      // Send only non-default output options so older turns replay unchanged.
      ...(format !== 'png' && { output_format: format }),
      ...(background !== 'auto' && { background }),
    }
    if (!turn.references.length)
      return api<Task>('/api/tasks/image-generation', { ...body, studio }, 'POST', signal)
    const form = new FormData()
    form.append('studio', JSON.stringify(studio))
    for (const [key, value] of Object.entries(body)) {
      if (Array.isArray(value)) value.forEach((item) => form.append(key, item))
      else form.append(key, String(value))
    }
    for (const ref of turn.references) {
      const r = await fetch(studioAsset(ref.url), { signal })
      if (!r.ok) throw Error('无法读取参考图')
      form.append('image', await r.blob(), ref.name)
    }
    return api<Task>('/api/tasks/image-edit', form, 'POST', signal)
  }
  async function retry(i: number, p: Part, turn: Turn) {
    if (!entry || busy) return
    lock(true)
    try {
      const task = await generate(turn, p.index ?? 1, i)
      const next = {
        ...entry,
        messages: entry.messages.map((m, j) =>
          i !== j
            ? m
            : {
                ...m,
                content: parts(m).map((x) => (x !== p ? x : { ...taskParts(task, 1)[0], index: p.index })),
              },
        ),
      }
      display(next)
      updateBudget().catch(report)
    } finally {
      lock(false)
    }
  }
  const enabled =
    !busy &&
    !(audioMode && (pendingIds || pendingChat)) &&
    choices.some((m) => m.id === model) &&
    (trans ? !!audio : !!input.trim() || (!isImage && refs.length > 0)) &&
    (!isImage || params.ratio === 'auto' || (params.width > 0 && params.height > 0))
  async function send(confirmed = false) {
    if (!enabled) return
    if (isImage && !whole && plan.error) {
      notice(plan.error)
      return
    }
    if (mismatch && !confirmed) {
      showReview(true)
      updateBudget().catch(report)
      return
    }
    const count = batch?.items.length ?? params.count
    if (isImage && available !== undefined && count > available) {
      notice('本次需要 ' + count + ' 张额度，当前可用 ' + available + ' 张。请减少数量或修改描述。')
      updateBudget().catch(report)
      return
    }
    showReview(false)
    selection.current++
    lock(true)
    setStage(isImage ? '正在提交图片任务' : trans ? '正在转写' : audioMode ? '正在合成语音' : '正在发送')
    follow.current = true
    let base: Entry | undefined
    let result = ''
    let submitted = false
    const prompt = trans ? audio!.name : input.trim()
    const content: Message['content'] = trans
      ? [{ type: 'audio_file', name: prompt }]
      : refs.length
        ? [
            { type: 'text', text: prompt },
            ...refs.map((r) => ({
              type: 'image_url',
              image_url: { url: r.url },
            })),
          ]
        : prompt
    const question = { role: 'user', content }
    const reply = (answer: Message) => ({
      ...base!,
      messages: [...base!.messages, answer],
    })
    try {
      if (!audioMode) {
        base = {
          id: entry?.id || 0,
          title: entry?.title || turnMeta(prompt).title,
          model,
          type: mode,
          messages: [...(entry?.messages || []), question],
        }
        show(base)
      } else if (entry) {
        base = {
          ...entry,
          model,
          type: mode,
          messages: [...entry.messages, question],
        }
        await save(base)
      } else {
        base = await api<Entry>('/api/conversations', {
          type: mode,
          title: (prompt || '图片提问').slice(0, 30),
          model,
          messages: [question],
          extra: {},
        })
        activate(base.id)
        show(base)
        refresh().catch(report)
      }
      write('')
      images([])
      if (isImage) {
        const turn = {
          model,
          prompt,
          batch,
          references: refs,
          settings: { ...params, count },
        }
        const task = await generate(turn)
        submitted = true
        setWhole(false)
        base.id = task.history_id
        activate(base.id)
        const record = reply({
          role: 'assistant',
          content: taskParts(task, count),
          image_turn: turn,
        })
        display(record)
        refresh().catch(report)
      } else if (trans) {
        const form = new FormData()
        form.append('file', audio!)
        form.append('model', 'gpt-transcribe')
        const { text } = await api('/api/studio/audio/transcriptions', form)
        if (!text?.trim()) throw Error('没有识别到语音，请重新录制。')
        await save(reply({ role: 'assistant', content: text }))
        file(null)
      } else if (mode === 'speech') {
        const result = await request('/api/studio/audio/speech', {
          input: prompt,
          voice,
          response_format: format,
        })
        await save(
          reply({
            role: 'assistant',
            content: [{ type: 'audio', url: await asData(await result.blob()), format }],
          }),
        )
      } else {
        const answer = () => reply({ role: 'assistant', content: result })
        const context: Message[] = []
        const previous = entry?.messages || []
        for (let i = 0; i + 1 < previous.length; i++) {
          const a = previous[i],
            b = previous[i + 1]
          if (
            a.role !== 'user' ||
            b.role !== 'assistant' ||
            b.image_turn ||
            b.interrupted ||
            !text(a) ||
            typeof b.content !== 'string' ||
            !b.content.trim() ||
            /^(请求未完成：|ChatGPT SSE completed without assistant text:)/.test(b.content)
          )
            continue
          context.push({ role: 'user', content: text(a) }, { role: 'assistant', content: b.content })
        }
        const controller = new AbortController()
        chat.current = controller
        await respond(
          {
            studio: turnMeta(prompt),
            stream: true,
            model,
            input: [...context, question],
            ...(effort && { reasoning: { effort } }),
            ...(search && { tools: [{ type: 'web_search' }] }),
          },
          (d) => {
            if (!d) return
            if (!result) setStage('正在回复')
            result += d
            display(answer())
          },
          setStage,
          controller,
          (id) => {
            base!.id = id
            activate(id)
            submitted = true
            display({ ...base! })
            refresh().catch(report)
          },
        )
        if (!result.trim()) throw Error('没有收到模型回复，请重试或切换模型。')
        setStage('')
        submitted = true
        display(answer())
        remember('chat', model)
      }
    } catch (e) {
      const err = (e as Error).message
      if (!audioMode) {
        if (!submitted) {
          show(entry)
          write(prompt)
          images(refs)
          refresh().catch(report)
        } else if (base)
          display(
            reply({
              role: 'assistant',
              content: result || '请求未完成：' + err,
              interrupted: true,
            }),
          )
        notice(err)
      } else if (!base) notice(err)
      else {
        if (!trans) {
          write(prompt)
          images(refs)
        }
        await save(reply({ role: 'assistant', content: '请求未完成：' + err })).catch(report)
      }
    } finally {
      chat.current = null
      setStage('')
      lock(false)
      updateBudget().catch(report)
    }
  }
  const remaining =
    usage &&
    (admin
      ? isImage
        ? usage.quota
        : undefined
      : isImage
        ? available
        : audioMode
          ? usage.daily_audio
            ? usage.daily_audio - usage.audio
            : undefined
          : usage.daily_chats
            ? usage.daily_chats - usage.chats
            : undefined)
  return (
    <div className={'studio' + (side ? ' sideopen' : '')}>
      {side && <div className="scrim" onClick={() => toggle(false)} />}
      <aside className="history">
        <button className="new" disabled={busy} onClick={() => select()}>
          <SquarePen />
          新建
        </button>
        <header>
          <small>记录 {list.length}</small>
          <div className="row">
            <Icon label="刷新记录" onClick={() => refresh().catch(report)}>
              <RefreshCw />
            </Icon>
            <Icon label="清空" disabled={busy || !list.length} onClick={() => remove().catch(report)}>
              <Trash2 />
            </Icon>
          </div>
        </header>
        <div className="records">
          {list.map((row) => {
            const I = icons[row.type] || MessageSquare
            return (
              <div key={row.id} className="row" aria-current={row.id === entry?.id ? 'true' : undefined}>
                <button className="plain grow" disabled={busy} onClick={() => select(row).catch(report)}>
                  <I />
                  <span className="truncate">{row.title}</span>
                </button>
                <Icon label="删除" disabled={busy} onClick={() => remove(row).catch(report)}>
                  <X />
                </Icon>
              </div>
            )
          })}
          {!list.length && (
            <div className="empty">
              <History />
              暂无记录
            </div>
          )}
        </div>
      </aside>
      <div
        className={'canvas' + (entry ? '' : ' blank')}
        onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => {
          e.preventDefault()
          if (!audioMode) attach(Array.from(e.dataTransfer.files)).catch(report)
        }}
      >
        <Icon className="history-toggle icon" label="创作记录" onClick={() => toggle(!side)}>
          <PanelLeft />
        </Icon>
        {entry ? (
          <div
            className="scroll"
            ref={scroll}
            onScroll={(e) => {
              const t = e.currentTarget
              follow.current = t.scrollHeight - t.clientHeight - t.scrollTop < 120
            }}
          >
            <div className="thread">
              {entry.messages.map((m, i) => {
                const content = text(m),
                  pics = parts(m).map(photo).filter(Boolean),
                  turn = m.image_turn
                return (
                  <div key={i} className={'msg ' + m.role}>
                    {turn && (
                      <div className="row wrap">
                        <small>
                          {turn.source} {turn.model} · {turn.settings.ratio} · {turn.settings.count} 张{' '}
                          {turn.batch ? ' · 逐张生成' : ''}
                          {parts(m).some((p) => p.status === 'error')
                            ? ' · ' + parts(m).filter((p) => p.status === 'error').length + ' 张失败'
                            : ''}
                        </small>
                        <button className="plain" disabled={busy} onClick={() => reuse(turn)}>
                          <SlidersHorizontal />
                          复用配置
                        </button>
                      </div>
                    )}
                    {content &&
                      (m.role === 'user' ? (
                        <span className="bubble">{content}</span>
                      ) : content.startsWith('ChatGPT SSE completed without assistant text:') ? (
                        <p>这次对话在收到回复前中断，请重新发送。</p>
                      ) : (
                        <div
                          className={
                            'markdown' +
                            (stage === '正在回复' && i === entry.messages.length - 1 ? ' streaming' : '')
                          }
                          dangerouslySetInnerHTML={{ __html: render(content) }}
                        />
                      ))}
                    {parts(m).length > 0 && (
                      <div className="media">
                        {parts(m).map((p, j) => {
                          const url = photo(p)
                          if (url)
                            return (
                              <div key={j} className="result">
                                {turn?.batch && (
                                  <small className="shot-label">
                                    第 {p.index} 张 · {turn.batch.items[(p.index ?? j + 1) - 1]}
                                  </small>
                                )}
                                <button
                                  className="image"
                                  onClick={() =>
                                    zoom({
                                      images: pics,
                                      start: pics.indexOf(url),
                                    })
                                  }
                                >
                                  <img
                                    src={previewUrl(url)}
                                    alt="图片"
                                    loading="lazy"
                                    decoding="async"
                                    onLoad={() => {
                                      if (follow.current && scroll.current)
                                        scroll.current.scrollTop = scroll.current.scrollHeight
                                    }}
                                    onError={(e) => {
                                      if (e.currentTarget.getAttribute('src') !== url)
                                        e.currentTarget.src = url
                                      else e.currentTarget.alt = '图片不可用或已清理'
                                    }}
                                  />
                                </button>
                                <div className="row">
                                  <button
                                    className="plain"
                                    disabled={busy}
                                    onClick={() => {
                                      change('image')
                                      images((old) => [...old, { name: 'image.png', url }])
                                    }}
                                  >
                                    <ImagePlus />
                                    加入编辑
                                  </button>
                                  <a href={url} download="image.png">
                                    <Download />
                                    下载
                                  </a>
                                </div>
                              </div>
                            )
                          if (p.type === 'image_task')
                            return (
                              <div className="pending" key={j}>
                                {turn?.batch && (
                                  <small className="shot-label">
                                    第 {p.index} 张 · {turn.batch.items[(p.index ?? j + 1) - 1]}
                                  </small>
                                )}
                                {running(p) ? (
                                  <>
                                    <RefreshCw className="spin" />第 {p.index} 张 · 生成中
                                  </>
                                ) : (
                                  <>
                                    <p>{p.error || '图片生成失败'}</p>
                                    {turn && turn.source !== 'API 改图' && (
                                      <button disabled={busy} onClick={() => retry(i, p, turn).catch(report)}>
                                        <RotateCcw />
                                        重新生成这一张
                                      </button>
                                    )}
                                  </>
                                )}
                              </div>
                            )
                          if (p.type === 'audio')
                            return (
                              <div key={j} className="row">
                                <audio controls src={p.url} />
                                <a href={p.url} download={'speech.' + p.format}>
                                  <Download />
                                </a>
                              </div>
                            )
                          if (p.type === 'audio_file')
                            return (
                              <span className="bubble" key={j}>
                                {p.name}
                              </span>
                            )
                          return null
                        })}
                      </div>
                    )}
                    {m.pending_chat && <Waiting label="正在获取回复" />}
                    {m.interrupted && content && !content.startsWith('请求未完成') && (
                      <small>回复中断，以上为已收到的内容。</small>
                    )}
                    {!busy && m.role === 'user' && entry.messages[i + 1]?.role !== 'assistant' && (
                      <small>未收到这次请求的回复。</small>
                    )}
                    {m.role === 'assistant' &&
                      content &&
                      !(stage === '正在回复' && i === entry.messages.length - 1) && (
                        <Icon label="复制" onClick={() => copy(content)}>
                          <Copy />
                        </Icon>
                      )}
                  </div>
                )
              })}
              {busy && stage && entry.messages.at(-1)?.role === 'user' && <Waiting label={stage} />}
            </div>
          </div>
        ) : (
          <div className="hero">
            <img src={brand} />
            <h1>{titles[mode]}</h1>
            <p>
              {ready && !choices.length ? (
                admin ? (
                  <a href="/accounts">暂无可用模型，前往号池添加或检查账号</a>
                ) : (
                  '暂无可用模型，请联系管理员。'
                )
              ) : audioMode ? (
                '合成和转写共用语音次数，账号未提供单独的语音余额。'
              ) : isImage ? (
                '输入一段描述生成多张，或用“第一张：… 第二张：…”逐张描述。'
              ) : (
                '直接提问，或添加图片、开启联网搜索。'
              )}
            </p>
          </div>
        )}
        <div className="compose">
          {refs.length > 0 && (
            <div className="row wrap">
              {refs.map((r, i) => (
                <div className="ref" key={i}>
                  <img
                    src={previewUrl(r.url)}
                    onError={(e) => {
                      if (e.currentTarget.getAttribute('src') !== r.url) e.currentTarget.src = r.url
                    }}
                  />
                  <Icon label="移除" onClick={() => images(refs.filter((x) => x !== r))}>
                    <X />
                  </Icon>
                </div>
              ))}
            </div>
          )}
          {trans ? (
            <RecordAudio file={audio} set={file} disabled={busy} />
          ) : (
            <textarea
              placeholder={prompts[mode]}
              value={input}
              onChange={(e) => {
                write(e.target.value)
                if (!e.target.value) setWhole(false)
              }}
              onKeyDown={(e) => {
                if (!e.nativeEvent.isComposing && e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  send().catch(report)
                }
              }}
              onPaste={(e) => {
                if (!audioMode && e.clipboardData.files.length) {
                  e.preventDefault()
                  attach([...e.clipboardData.files]).catch(report)
                }
              }}
            />
          )}
          {isImage && (plan.batch || plan.error) && (
            <div className="batch-summary row wrap">
              <span className="grow" role="status">
                {whole
                  ? '整段描述 · 生成 ' + params.count + ' 张'
                  : plan.error ||
                    (mismatch
                      ? '描述了 ' + batch!.items.length + ' 张，已选 ' + params.count + ' 张，发送前请确认'
                      : '逐张生成 ' + params.count + ' 张 · 按成功张数扣额')}
              </span>
              {batch && (
                <button className="plain" onClick={() => showReview(true)}>
                  查看分组
                </button>
              )}
              <button className="plain" onClick={() => setWhole(!whole)}>
                {whole ? '逐张识别' : '整段使用'}
              </button>
            </div>
          )}
          <div className="toolbar row wrap">
            <input
              type="file"
              hidden
              multiple
              ref={upload}
              accept="image/*"
              onChange={(e) => {
                attach([...(e.target.files || [])]).catch(report)
                e.target.value = ''
              }}
            />
            {!audioMode && (
              <Icon label="添加图片" onClick={() => upload.current?.click()}>
                <Plus />
              </Icon>
            )}
            <div className="tabs">
              {(['chat', 'image', 'speech'] as Mode[]).map((v, i) => {
                const I = icons[v]
                return (
                  <button
                    type="button"
                    disabled={busy}
                    key={v}
                    aria-pressed={(audioMode ? 'speech' : mode) === v}
                    onClick={() => change(v === 'speech' && !options('speech').length ? 'transcription' : v)}
                  >
                    <I />
                    {['聊天', '生图', '语音'][i]}
                  </button>
                )
              })}
            </div>
            {audioMode ? (
              <>
                <Tabs
                  items={[
                    ['speech', '合成'],
                    ['transcription', '转写'],
                  ]}
                  value={mode}
                  onChange={(v) => {
                    if (!busy) change(v as Mode)
                  }}
                />
                {!trans && (
                  <>
                    <Select
                      plain
                      title="音色"
                      value={voice}
                      options={[
                        'cove',
                        'juniper',
                        'maple',
                        'breeze',
                        'orbit',
                        'glimmer',
                        'ember',
                        'fathom',
                        'vale',
                      ]}
                      onChange={speak}
                    />
                    <Select
                      plain
                      title="格式"
                      value={format}
                      options={['mp3', 'aac', 'opus']}
                      onChange={encode}
                    />
                  </>
                )}
              </>
            ) : (
              <>
                <Select
                  title="模型"
                  plain
                  value={model}
                  disabled={busy}
                  onChange={(value) => {
                    selection.current++
                    choose(value)
                  }}
                  options={choices.map((m) => [m.id, isImage ? imageLabel(m) : m.id])}
                  placeholder={ready ? '暂无可用模型' : '正在获取…'}
                />
                {isImage ? (
                  <Parameters value={params} set={set} />
                ) : (
                  <>
                    <Select
                      plain
                      title="思考强度"
                      value={effort}
                      options={[
                        ['', '默认思考'],
                        ['auto', '自动'],
                        ['standard', '标准'],
                        ['extended', '扩展'],
                        ['max', '最大'],
                        ['low', '低'],
                        ['medium', '中'],
                        ['high', '高'],
                        ['xhigh', '超高'],
                      ]}
                      onChange={think}
                    />
                    <button className="plain" aria-pressed={search} onClick={() => web(!search)}>
                      <Globe />
                      联网搜索
                    </button>
                  </>
                )}
              </>
            )}
            {remaining != null && (
              <small>
                剩余 {Math.max(0, remaining)} {isImage ? '张' : '次'}
              </small>
            )}
            {busy && mode === 'chat' ? (
              <button
                className="send"
                title="停止回复"
                onClick={() => chat.current?.abort(new Error('已停止回复'))}
              >
                <X />
              </button>
            ) : (
              <button
                className="send primary"
                title={trans ? '开始转写' : mismatch ? '确认生成数量' : '发送'}
                disabled={!enabled}
                onClick={() => send().catch(report)}
              >
                {trans ? '开始转写' : <ArrowUp />}
              </button>
            )}
          </div>
        </div>
      </div>
      {review && batch && (
        <Modal title={mismatch ? '确认生成数量' : '逐张描述'} onClose={() => showReview(false)}>
          <div className="batch-review stack">
            {mismatch && (
              <p>
                参数选了 {params.count} 张，提示词里有 {batch.items.length} 张。确认后仅本次按描述数量生成。
              </p>
            )}
            {batch.common && (
              <div>
                <small>共同要求</small>
                <p>{batch.common}</p>
              </div>
            )}
            {batch.items.map((item, index) => (
              <div key={index}>
                <small>第 {index + 1} 张</small>
                <p>{item}</p>
              </div>
            ))}
            <p>
              本次预留 {batch.items.length} 张，失败不扣额度。
              {available !== undefined ? '当前可用 ' + available + ' 张。' : ''}
            </p>
            {available !== undefined && available < batch.items.length && (
              <p className="danger">额度不足，请返回修改描述。</p>
            )}
            <div className="row wrap">
              <button type="button" onClick={() => showReview(false)}>
                返回修改
              </button>
              <button
                className="primary"
                disabled={!enabled || (available !== undefined && available < batch.items.length)}
                onClick={() => send(true).catch(report)}
              >
                按描述生成 {batch.items.length} 张
              </button>
            </div>
          </div>
        </Modal>
      )}
      {preview && <Preview {...preview} close={() => zoom(undefined)} />}
    </div>
  )
}
