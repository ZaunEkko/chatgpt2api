import { useState, useEffect } from 'react'
import { Plus, Pencil, Trash2, Copy } from 'lucide-react'
import { Page, Modal, Icon, Select, Pager } from './ui'
import { api, formatDate, report, copy } from './api'
import type { Model } from './models'
type Key = {
  id: string
  name: string
  key?: string
  enabled: boolean
  plan: string[]
  route: string[]
  external: string[]
  allowed_models: string[]
  daily_images: number
  daily_chats: number
  daily_audio: number
  max_parallel: number
  created_at?: string
}
const defaults: Key = {
  id: '',
  name: '',
  enabled: true,
  plan: ['free'],
  route: ['web'],
  external: ['image', 'audio'],
  allowed_models: [],
  daily_images: 0,
  daily_chats: 0,
  daily_audio: 0,
  max_parallel: 0,
}
const groups = [
  ['chat', '聊天', '建议关闭'],
  ['image', '图片', '推荐开启'],
  ['audio', '合成与转写', '默认开启'],
]
const limits = [
  ['daily_images', '每日图片（张）'],
  ['max_parallel', '生图并发'],
  ['daily_chats', '每日问答（次）'],
  ['daily_audio', '每日语音（次）'],
] as const
const toggle = (list: string[], id: string) =>
  list.includes(id) ? list.filter((v) => v !== id) : [...list, id]
function Editor({
  initial,
  close,
  saved,
}: {
  initial: Key
  close: () => void
  saved: (items: Key[], key: string) => void
}) {
  const [f, set] = useState(initial),
    [q, query] = useState(''),
    [catalog, rows] = useState<Model[]>([]),
    [text, texts] = useState<Model[]>([]),
    [busy, wait] = useState(false),
    [pending, loading] = useState(false),
    [error, fail] = useState(''),
    [refresh, bump] = useState(0),
    [partial, warn] = useState(false)
  const plans = f.plan.join(',')
  const change = (patch: Partial<Key>) => set((old) => ({ ...old, ...patch }))
  useEffect(() => {
    let ignore = false
    api('/api/auth/model-catalog' + (refresh ? '?refresh=true' : ''))
      .then((r) => {
        if (!ignore) rows(r.data.filter((m: Model) => m.type === 'image' || m.type === 'audio'))
      })
      .catch(report)
    return () => {
      ignore = true
    }
  }, [refresh])
  useEffect(() => {
    let ignore = false
    texts([])
    loading(true)
    warn(false)
    api('/api/auth/model-catalog?text_plans=' + encodeURIComponent(plans))
      .then((r) => {
        if (!ignore) {
          texts(r.data)
          warn(r.partial)
        }
      })
      .catch(() => {
        if (!ignore) warn(true)
      })
      .finally(() => {
        if (!ignore) loading(false)
      })
    return () => {
      ignore = true
    }
  }, [plans, refresh])
  const ids = [
    ...new Set(
      [...text, ...catalog]
        .filter((m) => f.plan.includes(m.plan!) && (m.type !== 'image' || f.route.includes(m.route!)))
        .map((m) => m.id),
    ),
  ]
  const filtered = ids.filter((v) => v.includes(q.trim().toLowerCase()))
  const hidden = f.allowed_models.filter((x) => !ids.includes(x))
  async function save() {
    wait(true)
    fail('')
    try {
      const {
        name,
        key,
        plan,
        route,
        external,
        allowed_models,
        daily_images,
        daily_chats,
        daily_audio,
        max_parallel,
      } = f
      const data = await api('/api/auth/users' + (f.id ? '/' + f.id : ''), {
        name,
        ...(key ? { key } : {}),
        plan,
        route,
        external,
        allowed_models,
        daily_images,
        daily_chats,
        daily_audio,
        max_parallel,
      })
      saved(data.items, data.key)
    } catch (e) {
      fail((e as Error).message)
    } finally {
      wait(false)
    }
  }
  return (
    <Modal title={f.id ? '编辑密钥' : '新增密钥'} wide onClose={close} onSave={save} busy={busy}>
      <div className="grid2">
        <label>
          名称
          <input
            value={f.name}
            placeholder="用于区分使用者"
            onChange={(e) => change({ name: e.target.value })}
          />
        </label>
        <label>
          密钥
          <input
            type="password"
            autoComplete="new-password"
            value={f.key || ''}
            placeholder={f.id ? '留空保留原密钥' : '留空自动生成'}
            onChange={(e) => change({ key: e.target.value })}
          />
        </label>
        <label>
          可用账号套餐
          <Select
            title="可用账号套餐"
            value=""
            multi={f.plan}
            options={[
              ['free', 'Free'],
              ['plus', 'Plus'],
              ['team', 'Team'],
              ['pro', 'Pro'],
            ]}
            onChange={(v) => {
              const plan = toggle(f.plan, v)
              if (plan.length) change({ plan })
            }}
          />
        </label>
        <label>
          生图线路
          <Select
            title="生图线路"
            value=""
            multi={f.route}
            options={[
              ['web', 'Web'],
              ['codex', 'Codex'],
            ]}
            onChange={(v) => {
              const route = toggle(f.route, v)
              if (route.length) change({ route })
            }}
          />
        </label>
      </div>
      <section>
        <h3>外部 API</h3>
        <p>网页直接使用下方授权的模型。外部调用还需开启对应类别。</p>
        <div className="scopes">
          {groups.map(([v, t, h]) => (
            <label key={v} className="check">
              <input
                type="checkbox"
                checked={f.external.includes(v)}
                onChange={() => change({ external: toggle(f.external, v) })}
              />
              {t}
              <small>{h}</small>
            </label>
          ))}
        </div>
      </section>
      <section>
        <h3>个人额度</h3>
        <p>网页与 API 共用，按成功张数或次数统计。每日零点按服务器时间重置，0 不限。</p>
        <div className="quotas">
          {limits.map(([id, title]) => (
            <label key={id}>
              {title}
              <input
                type="number"
                required
                min="0"
                max={id === 'max_parallel' ? 1000 : 1000000}
                value={f[id]}
                onChange={(e) => change({ [id]: Number(e.target.value) })}
              />
            </label>
          ))}
        </div>
      </section>
      <section className="stack tight">
        <header>
          <h3>可用模型 · 已选 {f.allowed_models.length}</h3>
          <div className="row">
            <button type="button" onClick={() => bump((n) => n + 1)}>
              重新探测
            </button>
            <button
              type="button"
              disabled={pending}
              onClick={() => change({ allowed_models: [...new Set([...f.allowed_models, ...filtered])] })}
            >
              全选当前
            </button>
            <button type="button" onClick={() => change({ allowed_models: [] })}>
              清空
            </button>
          </div>
        </header>
        <input placeholder="搜索模型" value={q} onChange={(e) => query(e.target.value)} />
        <small>
          {pending
            ? '正在探测所选套餐的文本模型…'
            : partial
              ? '部分套餐探测失败，保留原有授权。'
              : '只允许使用已勾选的模型。新增模型需单独授权。'}
        </small>
        <div className="choices">
          {filtered.map((id) => (
            <label key={id} className="check">
              <input
                type="checkbox"
                checked={f.allowed_models.includes(id)}
                onChange={() => change({ allowed_models: toggle(f.allowed_models, id) })}
              />
              {id}
            </label>
          ))}
          {!pending && !filtered.length && <p>没有匹配的可用模型</p>}
        </div>
        {!pending && hidden.length > 0 && (
          <details>
            <summary>{hidden.length} 项原有授权当前不可用</summary>
            {hidden.map((id) => (
              <label key={id} className="check">
                <input
                  type="checkbox"
                  checked
                  onChange={() => change({ allowed_models: toggle(f.allowed_models, id) })}
                />
                {id}
              </label>
            ))}
          </details>
        )}
      </section>
      {error && <p className="danger">{error}</p>}
    </Modal>
  )
}
export default function Keys() {
  const [items, rows] = useState<Key[]>([]),
    [edit, open] = useState<Key>(),
    [created, reveal] = useState(''),
    [q, query] = useState(''),
    [page, go] = useState(1),
    [n, count] = useState(20)
  useEffect(() => {
    api('/api/auth/users')
      .then((r) => rows(r.items))
      .catch(report)
  }, [])
  const filtered = items.filter((i) => (i.id + i.name).includes(q.trim()))
  async function update(k: Key, remove = false) {
    if (remove && !confirm('删除密钥「' + k.name + '」？')) return
    const r = await api(
      '/api/auth/users/' + k.id,
      remove ? undefined : { enabled: !k.enabled },
      remove ? 'DELETE' : 'POST',
    )
    rows(r.items)
  }
  return (
    <Page
      title="密钥"
      actions={
        <>
          <input
            type="search"
            placeholder="搜索名称"
            value={q}
            onChange={(e) => {
              query(e.target.value)
              go(1)
            }}
          />
          <button className="primary" onClick={() => open(defaults)}>
            <Plus />
            新增密钥
          </button>
        </>
      }
    >
      <div className="table">
        <table>
          <thead>
            <tr>
              {[
                '名称',
                '授权模型',
                '套餐 / 线路',
                '外部 API',
                '每日额度 · 图 / 问 / 音',
                '生图并发',
                '启用',
                '创建时间',
                '操作',
              ].map((t) => (
                <th key={t}>{t}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {filtered.slice((page - 1) * n, page * n).map((k) => (
              <tr key={k.id}>
                <td>{k.name}</td>
                <td title={k.allowed_models.join('\n')}>{k.allowed_models.length} 个模型</td>
                <td>
                  {k.plan.join(' · ')} / {k.route.join(' · ')}
                </td>
                <td>
                  {groups
                    .filter(([v]) => k.external.includes(v))
                    .map((g) => g[1])
                    .join(' · ') || '关闭'}
                </td>
                <td>{[k.daily_images, k.daily_chats, k.daily_audio].map((v) => v || '∞').join(' / ')}</td>
                <td>{k.max_parallel || '∞'}</td>
                <td>
                  <input
                    type="checkbox"
                    role="switch"
                    aria-label="启用"
                    checked={k.enabled}
                    onChange={() => update(k).catch(report)}
                  />
                </td>
                <td>{formatDate(k.created_at!)}</td>
                <td>
                  <Icon label="编辑" onClick={() => open(k)}>
                    <Pencil />
                  </Icon>
                  <Icon label="删除" onClick={() => update(k, true).catch(report)}>
                    <Trash2 />
                  </Icon>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!filtered.length ? (
        <div className="empty">暂无密钥</div>
      ) : (
        <Pager {...{ n, page, total: filtered.length, setPage: go, setN: count }} />
      )}
      {edit && (
        <Editor
          initial={edit}
          close={() => open(undefined)}
          saved={(items, key) => {
            rows(items)
            open(undefined)
            reveal(key || '')
          }}
        />
      )}
      {created && (
        <Modal title="密钥已创建" onClose={() => reveal('')}>
          <p>请复制并妥善保存，关闭后管理员无法再次查看。</p>
          <button onClick={() => copy(created)} type="button">
            <Copy />
            复制新密钥
          </button>
        </Modal>
      )}
    </Page>
  )
}
