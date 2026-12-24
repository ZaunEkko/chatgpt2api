import { useState, useEffect, useRef, type ReactNode, type ButtonHTMLAttributes, type FormEvent } from 'react'
import { ChevronDown, Check, X, RefreshCw, ChevronLeft, ChevronRight, Download } from 'lucide-react'
import { report } from './api'
import { previewUrl } from './models'
export function Icon({ label, ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return <button type="button" aria-label={label} title={label} className="icon" {...props} />
}
export function Modal({
  title,
  children,
  onClose,
  onSave,
  busy = false,
  wide = false,
  action = '保存',
}: {
  title: string
  children: ReactNode
  onClose: () => void
  onSave?: () => void
  busy?: boolean
  wide?: boolean
  action?: string
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const d = ref.current!
    d.showModal()
    return () => d.close()
  }, [])
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!busy) onSave?.()
  }
  return (
    <dialog
      ref={ref}
      className={wide ? 'wide' : ''}
      onCancel={(e) => {
        e.preventDefault()
        if (!busy) onClose()
      }}
      onClick={(e) => {
        if (!busy && e.target === ref.current) onClose()
      }}
    >
      <form onSubmit={submit}>
        <header>
          <h2>{title}</h2>
          <Icon disabled={busy} label="关闭" onClick={onClose}>
            <X />
          </Icon>
        </header>
        <div className="dialogbody stack">{children}</div>
        {onSave && (
          <footer>
            <button type="button" disabled={busy} onClick={onClose}>
              取消
            </button>
            <button disabled={busy} className="primary">
              {busy ? '处理中…' : action}
            </button>
          </footer>
        )}
      </form>
    </dialog>
  )
}
type Option = string | [string, string]
export function Pop({
  title,
  trigger,
  children,
  disabled = false,
  plain = false,
  wide = false,
}: {
  title: string
  trigger: ReactNode
  children: ReactNode
  disabled?: boolean
  plain?: boolean
  wide?: boolean
}) {
  const button = useRef<HTMLButtonElement>(null),
    panel = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const b = button.current!,
      p = panel.current!
    b.popoverTargetElement = p
    function place() {
      if (!p.matches(':popover-open')) return
      const r = b.getBoundingClientRect(),
        above = r.top - 16,
        below = innerHeight - r.bottom - 16
      p.style.minWidth = Math.min(innerWidth - 24, r.width) + 'px'
      const up = above > below && below < Math.min(p.scrollHeight + 4, wide ? 490 : 320)
      p.style.maxHeight = Math.min(wide ? 510 : 330, Math.max(60, up ? above : below)) + 'px'
      p.style.left = Math.max(12, Math.min(innerWidth - p.offsetWidth - 12, r.left)) + 'px'
      p.style.top =
        Math.max(
          10,
          Math.min(innerHeight - p.offsetHeight - 10, up ? r.top - 6 - p.offsetHeight : r.bottom + 6),
        ) + 'px'
    }
    p.addEventListener('toggle', place)
    const observer = new ResizeObserver(place)
    observer.observe(p)
    window.addEventListener('resize', place)
    return () => {
      observer.disconnect()
      p.removeEventListener('toggle', place)
      window.removeEventListener('resize', place)
    }
  }, [wide])
  return (
    <>
      <button
        type="button"
        ref={button}
        className={plain ? 'pick plain' : 'pick'}
        aria-label={title}
        title={title}
        disabled={disabled}
      >
        <span>{trigger}</span>
        {!disabled && !wide && <ChevronDown size={14} />}
      </button>
      <div ref={panel} popover="auto" className={wide ? 'pop params' : 'pop'}>
        {children}
      </div>
    </>
  )
}
export function Select({
  title,
  value,
  options,
  onChange,
  placeholder = '暂无可用模型',
  plain = false,
  disabled = false,
  multi,
}: {
  title: string
  value: string
  options: Option[]
  onChange: (v: string) => void
  placeholder?: string
  plain?: boolean
  disabled?: boolean
  multi?: string[]
}) {
  const items = options.map((o) => (typeof o === 'string' ? [o, o] : o))
  const selected = (id: string) => (multi ? multi.includes(id) : value === id)
  const text =
    items
      .filter(([id]) => selected(id))
      .map(([, label]) => label)
      .join(' · ') || placeholder
  return (
    <Pop title={title} trigger={text} plain={plain} disabled={disabled || !items.length}>
      {items.map(([id, label]) => (
        <button
          type="button"
          aria-pressed={selected(id)}
          key={id}
          onClick={(e) => {
            if (!multi) e.currentTarget.closest<HTMLElement>('[popover]')?.hidePopover()
            onChange(id)
          }}
        >
          {selected(id) ? <Check /> : <span className="space" />}
          {label}
        </button>
      ))}
    </Pop>
  )
}
export function Tabs({
  value,
  items,
  onChange,
}: {
  value: string
  items: Option[]
  onChange: (v: string) => void
}) {
  return (
    <div className="tabs">
      {items.map((o) => {
        const [v, t] = typeof o === 'string' ? [o, o] : o
        return (
          <button key={v} type="button" aria-pressed={v === value} onClick={() => onChange(v)}>
            {t}
          </button>
        )
      })}
    </div>
  )
}
export function Page({
  title,
  actions,
  children,
}: {
  title: string
  actions?: ReactNode
  children: ReactNode
}) {
  return (
    <main className="page">
      <header>
        <h1>{title}</h1>
        <div className="row wrap">{actions}</div>
      </header>
      {children}
    </main>
  )
}
export function Pager({
  page,
  total,
  n,
  setPage,
  setN,
}: {
  page: number
  total: number
  n: number
  setPage: (n: number) => void
  setN: (n: number) => void
}) {
  const last = Math.max(1, Math.ceil(total / n))
  return (
    <div className="pager row">
      共 {total} 条{' '}
      <Icon label="上一页" disabled={page <= 1} onClick={() => setPage(page - 1)}>
        <ChevronLeft />
      </Icon>
      {page} / {last}
      <Icon label="下一页" disabled={page >= last} onClick={() => setPage(page + 1)}>
        <ChevronRight />
      </Icon>
      <Select
        title="每页"
        value={String(n)}
        options={[10, 20, 50, 100].map((i) => [String(i), i + ' 条/页'])}
        onChange={(v) => {
          setN(+v)
          setPage(1)
        }}
      />
    </div>
  )
}
function PreviewFrame({
  url,
  zoom,
  toggle,
  placeholder,
}: {
  url: string
  zoom: boolean
  toggle: () => void
  placeholder: string
}) {
  const [state, set] = useState<'loading' | 'ready' | 'failed'>('loading')
  return (
    <div className="preview">
      {state !== 'ready' && placeholder !== url && (
        <img className="quick-preview" src={placeholder} alt="预览" />
      )}
      <img
        className={zoom ? 'zoom' : ''}
        hidden={state !== 'ready'}
        onClick={toggle}
        src={url}
        fetchPriority="high"
        alt="原图"
        onLoad={() => set('ready')}
        onError={() => set('failed')}
      />
      {state !== 'ready' && (
        <small role="status">{state === 'loading' ? '正在加载原图…' : '原图加载失败，请稍后重试。'}</small>
      )}
    </div>
  )
}
export function Preview({
  images,
  placeholders,
  start = 0,
  close,
}: {
  images: string[]
  placeholders?: string[]
  start?: number
  close: () => void
}) {
  const [index, set] = useState(start),
    [zoom, toggle] = useState(false)
  const move = (d: number) => {
    set((i) => Math.max(0, Math.min(i + d, images.length - 1)))
    toggle(false)
  }
  return (
    <Modal title={'图片 ' + (index + 1) + ' / ' + images.length} wide onClose={close}>
      <PreviewFrame
        key={images[index]}
        url={images[index]}
        placeholder={placeholders?.[index] || previewUrl(images[index])}
        zoom={zoom}
        toggle={() => toggle(!zoom)}
      />
      <div className="row center">
        <Icon label="上一张" disabled={!index} onClick={() => move(-1)}>
          <ChevronLeft />
        </Icon>
        <a className="button" href={images[index]} download>
          <Download />
          下载
        </a>
        <Icon label="下一张" disabled={index === images.length - 1} onClick={() => move(1)}>
          <ChevronRight />
        </Icon>
      </div>
    </Modal>
  )
}
export function Refresh({ load }: { load: () => Promise<unknown> }) {
  const [busy, set] = useState(false)
  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => {
        set(true)
        load()
          .catch(report)
          .finally(() => set(false))
      }}
    >
      <RefreshCw className={busy ? 'spin' : ''} />
      刷新
    </button>
  )
}
