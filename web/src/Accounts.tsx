import { useState, useEffect } from 'react'
import { Trash2, Plus, Pencil, RefreshCw, Copy } from 'lucide-react'
import { api, notice, report, copy } from './api'
import { Icon, Modal, Page, Pager, Refresh, Tabs, Select } from './ui'
import Sources from './Sources'
type Account = {
  access_token: string
  email: string
  status: string
  proxy: string
  type: string
  remaining: number
  reason_remaining?: number
  reset_after?: string
  last_used_at: string
  last_error?: string
  image_inflight: number
  is_codex: boolean
  success: number
  fail: number
}
const states = ['正常', '限流', '异常', '禁用']
function Import({ close, done }: { close: () => void; done: () => void }) {
  const [mode, tab] = useState('登录已有账号'),
    [raw, text] = useState(''),
    [busy, wait] = useState(false),
    [oauth, set] = useState<Record<string, string>>(),
    [error, fail] = useState('')
  async function save() {
    wait(true)
    fail('')
    try {
      let r
      if (mode === '登录已有账号') {
        if (!oauth) {
          const r = await api<Record<string, string>>('/api/accounts/oauth/start', { email_hint: raw.trim() })
          set(r)
          text('')
          window.open(r.authorize_url, '_blank', 'noopener')
          return
        }
        r = await api('/api/accounts/oauth/finish', { session_id: oauth.session_id, callback: raw.trim() })
      } else {
        const list =
          mode === 'Token'
            ? raw
                .trim()
                .split(/\s+/)
                .filter(Boolean)
                .map((access_token) => ({ access_token }))
            : JSON.parse(raw)
        const values = Array.isArray(list) ? list : list.accounts || list.items || [list]
        if (!values.length) throw Error('请选择文件或粘贴账号内容')
        r = await api(
          '/api/accounts',
          values.map((a: Record<string, string>) => ({
            ...a,
            access_token: a.access_token || a.accessToken,
          })),
        )
      }
      notice('新增 ' + r.added + ' · 跳过 ' + r.skipped + ' · 失败 ' + (r.errors?.length || 0))
      done()
    } catch (e) {
      fail((e as Error).message)
    } finally {
      wait(false)
    }
  }
  async function read(files: File[]) {
    const contents = await Promise.all(files.map((f) => f.text()))
    if (mode === 'Token') text(contents.join('\n'))
    else
      text(
        JSON.stringify(
          contents.flatMap((s) => {
            const d = JSON.parse(s)
            return Array.isArray(d) ? d : d.accounts || d.items || [d]
          }),
        ),
      )
  }
  return (
    <Modal
      title="导入账号"
      busy={busy}
      action={mode === '登录已有账号' && !oauth ? '前往登录' : '导入'}
      onClose={close}
      onSave={save}
    >
      <Tabs
        items={['登录已有账号', 'Token', 'Session', 'Codex JSON']}
        value={mode}
        onChange={(v) => {
          tab(v)
          set(undefined)
          text('')
          fail('')
        }}
      />
      {mode === '登录已有账号' ? (
        oauth ? (
          <>
            <a target="_blank" rel="noreferrer" href={oauth.authorize_url}>
              再次打开登录页
            </a>
            <label>
              粘贴登录后的完整回调地址
              <input value={raw} onChange={(e) => text(e.target.value)} />
            </label>
          </>
        ) : (
          <label>
            邮箱（选填）
            <input value={raw} onChange={(e) => text(e.target.value)} />
          </label>
        )
      ) : (
        <>
          <input
            type="file"
            multiple
            accept={mode === 'Token' ? '.txt' : '.json'}
            onChange={(e) => read([...(e.target.files || [])]).catch((err) => fail(err.message))}
          />
          <textarea
            rows={8}
            placeholder={mode === 'Token' ? '每行一个 Access Token' : '粘贴 JSON 或选择文件'}
            value={raw}
            onChange={(e) => text(e.target.value)}
          />
        </>
      )}
      {error && <p className="danger">{error}</p>}
    </Modal>
  )
}
export default function Accounts() {
  const [mode, tab] = useState('账号'),
    [items, rows] = useState<Account[]>([]),
    [types, plans] = useState<string[]>([]),
    [page, go] = useState(1),
    [n, count] = useState(20),
    [total, sum] = useState(0),
    [status, state] = useState(''),
    [type, filter] = useState(''),
    [query, search] = useState(''),
    [summary, stats] = useState<Record<string, number>>({}),
    [sel, select] = useState<string[]>([]),
    [edit, set] = useState<Account>(),
    [add, open] = useState(false),
    [models, show] = useState<string[]>()
  async function load() {
    const [data, s] = await Promise.all([
      api(
        '/api/accounts?' +
          new URLSearchParams({ page: String(page), page_size: String(n), status, type, query }),
      ),
      api<Record<string, number>>('/api/accounts/summary'),
    ])
    rows(data.items)
    plans(data.types || [])
    sum(data.total)
    stats(s)
    select([])
  }
  useEffect(() => {
    const timer = setTimeout(() => load().catch(report), 150)
    return () => clearTimeout(timer)
  }, [page, n, status, type, query, mode])
  async function remove(tokens: string[]) {
    if (!confirm('删除所选 ' + tokens.length + ' 个账号？')) return
    await api('/api/accounts', { tokens }, 'DELETE')
    await load()
  }
  async function refresh(access_token?: string) {
    await api('/api/accounts/quota' + (access_token ? '/refresh' : ''), { access_token })
    await load()
  }
  async function list(force = false) {
    const r = await api('/v1/models' + (force ? '?refresh=true' : ''))
    show(r.data.map((m: { id: string }) => m.id))
  }
  async function save() {
    if (!edit) return
    await api('/api/accounts/update', {
      access_token: edit.access_token,
      status: edit.status,
      proxy: edit.proxy,
    })
    set(undefined)
    await load()
  }
  return (
    <Page title="号池" actions={<Tabs items={['账号', 'CPA', 'Sub2API']} value={mode} onChange={tab} />}>
      {mode !== '账号' ? (
        <Sources key={mode} cpa={mode === 'CPA'} />
      ) : (
        <>
          <div className="metrics">
            {[
              ['全部账号', summary.total],
              ['正常', summary.active],
              ['限流', summary.limited],
              ['剩余图片', summary.quota],
            ].map(([label, v]) => (
              <div className="panel" key={label}>
                <small>{label}</small>
                <strong>{v || 0}</strong>
              </div>
            ))}
          </div>
          <div className="row wrap">
            <input
              type="search"
              placeholder="搜索邮箱"
              value={query}
              onChange={(e) => {
                search(e.target.value)
                go(1)
              }}
            />
            <Select
              title="套餐"
              options={[['', '全部套餐'], ...types]}
              value={type}
              onChange={(v) => {
                filter(v)
                go(1)
              }}
            />
            <Select
              title="状态"
              options={[['', '全部状态'], ...states]}
              value={status}
              onChange={(v) => {
                state(v)
                go(1)
              }}
            />
            <div className="grow" />
            {!!sel.length && <button onClick={() => remove(sel).catch(report)}>删除 {sel.length}</button>}
            <button onClick={() => list().catch(report)}>可用模型</button>
            <button onClick={() => refresh().catch(report)}>刷新额度</button>
            <Refresh load={load} />
            <button className="primary" onClick={() => open(true)}>
              <Plus />
              导入
            </button>
          </div>
          <small>推理余额来自最近一次账号刷新，和个人问答额度分别统计。未返回的额度显示为 —。</small>
          <div className="table">
            <table>
              <thead>
                <tr>
                  <th>
                    <input
                      type="checkbox"
                      aria-label="全选"
                      checked={!!items.length && sel.length === items.length}
                      onChange={(e) => select(e.target.checked ? items.map((a) => a.access_token) : [])}
                    />
                  </th>
                  {[
                    '账号',
                    '套餐',
                    '状态',
                    '图片剩余',
                    '推理剩余',
                    '进行中',
                    '成功 / 失败',
                    '上次使用',
                    '操作',
                  ].map((k) => (
                    <th key={k}>{k}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {items.map((a, i) => (
                  <tr key={a.email || i}>
                    <td>
                      <input
                        type="checkbox"
                        checked={sel.includes(a.access_token)}
                        onChange={(e) =>
                          select(
                            e.target.checked
                              ? [...sel, a.access_token]
                              : sel.filter((t) => t !== a.access_token),
                          )
                        }
                      />
                    </td>
                    <td>
                      {a.email || '未识别'}{' '}
                      <Icon label="复制令牌" onClick={() => copy(a.access_token)}>
                        <Copy />
                      </Icon>
                    </td>
                    <td>
                      {a.type} {a.is_codex ? '· Codex' : ''}
                    </td>
                    <td>
                      <span className="badge" title={a.last_error}>
                        {a.status}
                      </span>
                    </td>
                    <td title={a.reset_after}>{a.remaining}</td>
                    <td>{a.reason_remaining ?? '—'}</td>
                    <td>{a.image_inflight}</td>
                    <td>
                      {a.success} / {a.fail}
                    </td>
                    <td>{a.last_used_at || '—'}</td>
                    <td>
                      <Icon label="刷新额度" onClick={() => refresh(a.access_token).catch(report)}>
                        <RefreshCw />
                      </Icon>
                      <Icon label="编辑" onClick={() => set(a)}>
                        <Pencil />
                      </Icon>
                      <Icon label="删除" onClick={() => remove([a.access_token]).catch(report)}>
                        <Trash2 />
                      </Icon>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <Pager {...{ page, n, total, setPage: go, setN: count }} />
          {edit && (
            <Modal title="编辑账号" onClose={() => set(undefined)} onSave={() => save().catch(report)}>
              <p>{edit.email}</p>
              <Select
                title="状态"
                options={states}
                value={edit.status}
                onChange={(status) => set({ ...edit, status })}
              />
              <label>
                代理地址
                <input value={edit.proxy} onChange={(e) => set({ ...edit, proxy: e.target.value })} />
              </label>
              <button
                type="button"
                onClick={() =>
                  api('/api/proxy/test', { url: edit.proxy })
                    .then((r) => notice(r.result?.error || '测试完成'))
                    .catch(report)
                }
              >
                测试代理
              </button>
              {edit.last_error && <p>{edit.last_error}</p>}
            </Modal>
          )}
          {add && (
            <Import
              close={() => open(false)}
              done={() => {
                open(false)
                load().catch(report)
              }}
            />
          )}
          {models && (
            <Modal title="可用模型" onClose={() => show(undefined)}>
              <Refresh load={() => list(true)} />
              <div className="row wrap">
                {models.map((id) => (
                  <button type="button" key={id} onClick={() => copy(id)}>
                    {id}
                  </button>
                ))}
                {!models.length && <p>暂无可用模型</p>}
              </div>
            </Modal>
          )}
        </>
      )}
    </Page>
  )
}
