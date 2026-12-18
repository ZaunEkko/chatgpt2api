import { useState, useEffect } from 'react'
import { api, report, notice } from './api'
import { Modal, Refresh, Pager, Select } from './ui'
type Source = {
  id?: string
  name: string
  base_url: string
  email?: string
  secret_key?: string
  api_key?: string
  password?: string
  group_id?: string
  import_job?: { status: string; processed: number; total: number }
}
type Remote = { id: string; name: string; email?: string }
export default function Sources({ cpa }: { cpa: boolean }) {
  const path = cpa ? '/api/cpa/pools' : '/api/sub2api/servers'
  const [items, rows] = useState<Source[]>([]),
    [edit, form] = useState<Source>(),
    [source, view] = useState<Source>(),
    [remote, data] = useState<Remote[]>([]),
    [ids, pick] = useState<string[]>([]),
    [page, go] = useState(1),
    [n, count] = useState(20),
    [total, sum] = useState(0),
    [q, query] = useState(''),
    [groups, options] = useState<Remote[]>([])
  async function load() {
    rows((await api(path))[cpa ? 'pools' : 'servers'] || [])
  }
  useEffect(() => {
    load().catch(report)
    const t = setInterval(() => {
      if (!document.hidden) load().catch(report)
    }, 6000)
    return () => clearInterval(t)
  }, [])
  async function save() {
    if (!edit) return
    const { name, base_url, email, secret_key, api_key, password, group_id } = edit
    await api(path + (edit.id ? '/' + edit.id : ''), {
      name,
      base_url,
      email,
      group_id,
      ...(secret_key && { secret_key }),
      ...(api_key && { api_key }),
      ...(password && { password, api_key: '' }),
    })
    form(undefined)
    await load()
  }
  async function remove(s: Source) {
    if (confirm('删除连接？已导入的账号会保留。')) {
      await api(path + '/' + s.id, undefined, 'DELETE')
      await load()
    }
  }
  useEffect(() => {
    if (!source) return
    let ignore = false
    const timer = setTimeout(
      () =>
        api(
          path +
            '/' +
            source.id +
            (cpa ? '/files' : '/accounts?page=' + page + '&size=' + n + '&search=' + encodeURIComponent(q)),
        )
          .then((r) => {
            if (ignore) return
            if (cpa) {
              const files = r.files.filter((x: Remote) => x.name.includes(q))
              data(files.slice((page - 1) * n, page * n))
              sum(files.length)
            } else {
              data(r.accounts || [])
              sum(r.total)
            }
          })
          .catch(report),
      200,
    )
    return () => {
      clearTimeout(timer)
      ignore = true
    }
  }, [source, page, n, q])
  async function submit(all = false) {
    if (all && !confirm('导入所有匹配的账号？')) return
    if (!ids.length && !all) throw Error('请先选择账号')
    await api(
      path + '/' + source?.id + '/import',
      all ? { all: true, search: q } : cpa ? { names: ids } : { account_ids: ids },
    )
    view(undefined)
    notice('已提交导入任务')
    await load()
  }
  const fields: [keyof Source, string][] = [
    ['name', '名称'],
    ['base_url', '服务地址'],
  ]
  if (cpa) fields.push(['secret_key', '管理密钥'])
  else
    fields.push(
      ['email', '邮箱'],
      ['password', '密码'],
      ['api_key', 'API Key（可替代密码）'],
      ['group_id', '分组 ID'],
    )
  return (
    <>
      <header>
        <h2>{cpa ? 'CPA' : 'Sub2API'} 连接</h2>
        <div className="row">
          <Refresh load={load} />
          <button
            className="primary"
            onClick={() => {
              form({ name: '', base_url: '' })
              options([])
            }}
          >
            新增连接
          </button>
        </div>
      </header>
      {items.map((s) => (
        <div key={s.id} className="setting">
          <div>
            <b>{s.name}</b>
            <p>{s.base_url}</p>
            {s.import_job && (
              <small>
                {s.import_job.status} · {s.import_job.processed}/{s.import_job.total}
              </small>
            )}
          </div>
          <div className="row">
            <button
              onClick={() => {
                go(1)
                query('')
                pick([])
                data([])
                view(s)
              }}
            >
              浏览导入
            </button>
            <button
              onClick={() => {
                form(s)
                options([])
              }}
            >
              编辑
            </button>
            <button onClick={() => remove(s).catch(report)}>删除</button>
          </div>
        </div>
      ))}
      {edit && (
        <Modal title="连接设置" onClose={() => form(undefined)} onSave={() => save().catch(report)}>
          {fields.map(([k, label]) => (
            <label key={k}>
              {label}
              <input
                autoComplete="off"
                type={/key|password/.test(k) ? 'password' : 'text'}
                value={String(edit[k] || '')}
                onChange={(e) => form({ ...edit, [k]: e.target.value })}
              />
            </label>
          ))}
          {!cpa && edit.id && (
            <button
              type="button"
              onClick={() =>
                api(path + '/' + edit.id + '/groups')
                  .then((r) => options(r.groups))
                  .catch(report)
              }
            >
              读取分组
            </button>
          )}
          {!!groups.length && (
            <Select
              title="分组"
              value={edit.group_id || ''}
              options={groups.map((g) => [String(g.id), g.name])}
              onChange={(group_id) => form({ ...edit, group_id })}
            />
          )}
        </Modal>
      )}
      {source && (
        <Modal
          title="导入账号"
          onClose={() => view(undefined)}
          onSave={() => submit().catch(report)}
          action={'导入所选 ' + ids.length}
        >
          <input
            placeholder="搜索"
            value={q}
            onChange={(e) => {
              query(e.target.value)
              go(1)
            }}
          />
          <div className="row">
            <button
              type="button"
              onClick={() =>
                pick([...new Set([...ids, ...remote.map((r) => (cpa ? r.name : String(r.id)))])])
              }
            >
              全选本页
            </button>
            <button type="button" onClick={() => pick([])}>
              清空
            </button>
            {!cpa && (
              <button type="button" onClick={() => submit(true).catch(report)}>
                导入全部匹配
              </button>
            )}
          </div>
          {remote.map((r) => {
            const k = cpa ? r.name : String(r.id)
            return (
              <label key={k} className="check">
                <input
                  type="checkbox"
                  checked={ids.includes(k)}
                  onChange={(e) => pick(e.target.checked ? [...ids, k] : ids.filter((v) => v !== k))}
                />
                {r.name} {r.email}
              </label>
            )
          })}
          <Pager {...{ page, n, total, setPage: go, setN: count }} />
        </Modal>
      )}
    </>
  )
}
