import { createPortal } from 'react-dom'
import { createRoot } from 'react-dom/client'
import { useState, useEffect, lazy, Suspense } from 'react'
import {
  MessageSquare,
  LayoutDashboard,
  Users,
  KeyRound,
  Images,
  ScrollText,
  Settings,
  BookOpen,
  Github,
  Moon,
  Sun,
  LogOut,
  Menu,
  X,
  Activity,
} from 'lucide-react'
import { session, login, renew, broadcastLogout, api, notice, report, sleep, type Session } from './api'
import { Modal, Icon } from './ui'
import Releases from './Releases'
import { entry, afterLogin } from './site'
import brand from '../brand.png'
import './style.css'

const pages = {
  chat: lazy(() => import('./Studio')),
  overview: lazy(() => import('./Overview')),
  accounts: lazy(() => import('./Accounts')),
  keys: lazy(() => import('./Keys')),
  gallery: lazy(() => import('./Gallery')),
  logs: lazy(() => import('./Logs')),
  settings: lazy(() => import('./Settings')),
  docs: lazy(() => import('./Docs')),
  monitor: lazy(() => import('./Monitor')),
}
type Page = keyof typeof pages
const Landing = lazy(() => import('./Landing'))
const nav: [Page, string, typeof Menu][] = [
  ['chat', '创作台', MessageSquare],
  ['overview', '概览', LayoutDashboard],
  ['monitor', '请求监控', Activity],
  ['accounts', '号池', Users],
  ['keys', '密钥', KeyRound],
  ['gallery', '图库', Images],
  ['logs', '日志', ScrollText],
  ['settings', '设置', Settings],
  ['docs', 'API', BookOpen],
]
function Login({ next }: { next: string }) {
  const [key, set] = useState(''),
    [error, fail] = useState(''),
    [busy, wait] = useState(false)
  useEffect(() => {
    document.title = '登录 · chatgpt2api'
  }, [])
  return (
    <main className="login">
      <form
        className="stack"
        onSubmit={async (e) => {
          e.preventDefault()
          wait(true)
          try {
            await login(key.trim())
            location.replace(next)
          } catch (err) {
            fail((err as Error).message)
            wait(false)
          }
        }}
      >
        <img src={brand} />
        <h1>chatgpt2api</h1>
        <p>使用密钥登录工作台</p>
        <input
          type="password"
          aria-label="登录密钥"
          autoComplete="current-password"
          placeholder="输入密钥"
          autoFocus
          value={key}
          onChange={(e) => set(e.target.value)}
        />
        {error && <p className="danger">{error}</p>}
        <button className="primary" disabled={busy || !key.trim()}>
          {busy ? '正在登录…' : '登录'}
        </button>
      </form>
    </main>
  )
}
function Workspace({ user }: { user: Session }) {
  const admin = user.role === 'admin'
  function current(): Page {
    const p = location.pathname.slice(1).replace(/\/+$/, '') as Page
    return p === 'docs' || (admin && Object.hasOwn(pages, p)) ? p : 'chat'
  }
  const [page, show] = useState(current),
    [open, toggle] = useState(false),
    [dark, theme] = useState(document.documentElement.dataset.theme === 'dark'),
    [version, set] = useState(''),
    [changelog, notes] = useState(''),
    [view, modal] = useState(false),
    [update, status] = useState<Record<string, any>>({}),
    [cooling, setCooling] = useState(false),
    [busy, wait] = useState('')
  async function check(force = false) {
    if (!admin) return
    const result = await api('/api/updates' + (force ? '?refresh=true' : ''))
    setCooling(result.retry_at > Date.now())
    status(result)
  }
  useEffect(() => {
    if (!cooling) return
    const timer = setTimeout(() => setCooling(false), Math.max(0, update.retry_at - Date.now()))
    return () => clearTimeout(timer)
  }, [cooling, update.retry_at])
  useEffect(() => {
    const pop = () => show(current())
    const handle = (e: MouseEvent) => {
      const a = (e.target as Element).closest('a')
      if (
        !a ||
        a.target ||
        a.origin !== location.origin ||
        e.ctrlKey ||
        e.metaKey ||
        !Object.hasOwn(pages, a.pathname.slice(1))
      )
        return
      e.preventDefault()
      history.pushState({}, '', a.pathname)
      pop()
      toggle(false)
    }
    window.addEventListener('popstate', pop)
    document.addEventListener('click', handle)
    fetch('/version')
      .then((r) => r.json())
      .then((v) => set(v.version))
      .catch(report)
    check().catch(() => {})
    const timer = setInterval(() => check().catch(() => {}), 21600000)
    return () => {
      clearInterval(timer)
      window.removeEventListener('popstate', pop)
      document.removeEventListener('click', handle)
    }
  }, [])
  useEffect(() => {
    if (location.pathname !== '/' + page) history.replaceState({}, '', '/' + page)
    document.title = (nav.find((n) => n[0] === page)?.[1] || '创作台') + ' · chatgpt2api'
  }, [page])
  async function install() {
    const version = update.pending || update.latest
    wait(update.pending ? '正在重启…' : '下载并校验中…')
    try {
      if (!update.pending) {
        const result = await api('/api/updates/download', { version })
        status({ ...update, pending: result.pending })
        return
      }
      await api('/api/updates/restart', { version })
      let running = ''
      for (let i = 0; i < 60; i++) {
        await sleep(1000)
        try {
          running = (await (await fetch('/version', { cache: 'no-store', signal: AbortSignal.timeout(2000) })).json()).version
          if (running === version) {
            location.reload()
            return
          }
          if (i >= 3 && running === update.current) {
            const state = await api('/api/updates')
            if (state.current === running && !state.pending) {
              status(state)
              notice('新版未能启动，已恢复 v' + running + '。请检查服务日志。')
              return
            }
          }
        } catch {}
      }
      notice('重启超时，请检查服务日志')
    } catch (e) {
      report(e)
    } finally {
      wait('')
    }
  }
  const Active = pages[page]
  return (
    <div className={'workspace' + (open ? ' navopen' : '')}>
      <div className="mobile">
        <Icon label="导航" onClick={() => toggle(!open)}>
          <Menu />
        </Icon>
        <strong>chatgpt2api</strong>
      </div>
      {open && <div className="scrim" onClick={() => toggle(false)} />}
      <aside className="sidebar">
        <div className="brand">
          <img src={brand} />
          <div>
            <b>chatgpt2api</b>
            <button
              className="version plain"
              aria-label="版本更新"
              onClick={() => {
                modal(true)
                fetch('/changelog')
                  .then((r) => r.text())
                  .then(notes)
                  .catch(report)
                check().catch(report)
              }}
            >
              v{version}
              {(update.newer || update.pending) && <i />}
            </button>
          </div>
          <a
            className="icon"
            href="https://github.com/ZaunEkko/chatgpt2api"
            target="_blank"
            rel="noreferrer"
            title="GitHub"
          >
            <Github />
          </a>
        </div>
        <nav>
          {nav
            .filter(([id]) => admin || id === 'chat' || id === 'docs')
            .map(([id, label, I]) => (
              <div key={id}>
                {(id === 'chat' || id === 'overview' || id === 'docs') && (
                  <small>{id === 'chat' ? '创作' : id === 'overview' ? '管理' : '文档'}</small>
                )}
                <a aria-current={id === page ? 'page' : undefined} href={'/' + id}>
                  <I />
                  {label}
                </a>
              </div>
            ))}
        </nav>
        <div className="row account">
          <Icon
            label={dark ? '浅色' : '深色'}
            onClick={() => {
              const next = dark ? 'light' : 'dark'
              localStorage.setItem('appearance', next)
              document.documentElement.dataset.theme = next
              theme(!dark)
            }}
          >
            {dark ? <Sun /> : <Moon />}
          </Icon>
          <span className="truncate grow">{user.name || (admin ? '管理员' : '个人用户')}</span>
          <Icon label="退出登录" onClick={() => api('/auth/logout', {}).finally(broadcastLogout)}>
            <LogOut />
          </Icon>
        </div>
      </aside>
      <div className="view" key={page}>
        <Suspense fallback={<div className="empty">正在打开…</div>}>
          <Active user={user} />
        </Suspense>
      </div>
      {view && (
        <Modal title="版本更新" wide onClose={() => modal(false)} busy={!!busy}>
          <div className="versioncard stack">
            <div className="row between">
              <strong>当前版本 v{version}</strong>
              {admin && (
                <button
                  className="plain"
                  type="button"
                  disabled={!!busy || cooling}
                  onClick={() => {
                    wait('检查中…')
                    check(true)
                      .catch(report)
                      .finally(() => wait(''))
                  }}
                >
                  {busy === '检查中…' ? busy : '检查更新'}
                </button>
              )}
            </div>
            {admin && (update.pending || update.newer) && <p>新版本 v{update.pending || update.latest}</p>}
            {update.error ? (
              <p>
                {update.retry_at
                  ? cooling
                    ? 'GitHub 暂时限制了检查频率，' +
                      new Date(update.retry_at).toLocaleTimeString('zh-CN', { hour12: false }) +
                      ' 后可重试。'
                    : '现在可以重新检查更新。'
                  : update.error}
              </p>
            ) : (
              admin &&
              update.current &&
              !update.newer &&
              !update.pending && (
                <p>
                  {!update.latest
                    ? '暂无可获取的发布版本'
                    : update.latest === version
                      ? '已是最新版本'
                      : '暂无更新版本'}
                </p>
              )
            )}
            {admin && update.newer && !update.available && !update.pending && (
              <p>当前平台暂无可用的安装包。</p>
            )}
            {admin && (update.pending || update.available) && (
              <button className="primary" type="button" disabled={!!busy} onClick={install}>
                {busy && busy !== '检查中…' ? busy : update.pending ? '重启并应用' : '立即更新'}
              </button>
            )}
            {!changelog && <small>正在读取更新记录…</small>}
          </div>
          <Releases text={changelog} current={version} />
        </Modal>
      )}
    </div>
  )
}
function App() {
  const [user, set] = useState<Session | null>(),
    [site, setSite] = useState<{ landing_page: boolean; version: string }>(),
    [path, go] = useState(location.pathname),
    [message, msg] = useState('')
  useEffect(() => {
    let timer: number
    const listen = (e: Event) => {
      msg((e as CustomEvent).detail)
      clearTimeout(timer)
      timer = window.setTimeout(() => msg(''), 4800)
    }
    addEventListener('notice', listen)
    const saved = session()
    if (saved)
      renew(saved.key)
        .then(set)
        .catch((e) => {
          report(e)
          set(null)
        })
    else set(null)
    // Without the flag, keep the private behavior and show the login form.
    fetch('/site')
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error('HTTP ' + r.status))))
      .then(setSite)
      .catch(() => setSite({ landing_page: false, version: '' }))
    const pop = () => go(location.pathname)
    addEventListener('popstate', pop)
    return () => {
      removeEventListener('notice', listen)
      removeEventListener('popstate', pop)
    }
  }, [])
  function openLogin() {
    history.pushState({}, '', '/login')
    go('/login')
  }
  return (
    <>
      {user ? (
        <Workspace user={user} />
      ) : user === null && site ? (
        entry(path, site.landing_page) === 'landing' ? (
          <Suspense fallback={null}>
            <Landing version={site.version} onLogin={openLogin} />
          </Suspense>
        ) : (
          <Login next={afterLogin(path)} />
        )
      ) : null}
      {message &&
        createPortal(
          <button role="status" className="toast" onClick={() => msg('')}>
            {message}
            <X />
          </button>,
          document.querySelector('dialog[open]') || document.body,
        )}
    </>
  )
}
createRoot(document.getElementById('root')!).render(<App />)
