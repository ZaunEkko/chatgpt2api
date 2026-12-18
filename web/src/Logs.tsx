import { useState, useEffect } from 'react'
import { Eye, Trash2 } from 'lucide-react'
import { api, report, formatDate, duration } from './api'
import { Page, Pager, Icon, Modal, Preview, Refresh } from './ui'
import { studioAsset } from './models'
type Log = {
  id: string
  time: string
  summary: string
  detail: {
    key_name: string
    model: string
    endpoint: string
    duration_ms: number
    status: string
    stage: string
    events: { message: string; elapsed_ms: number }[]
    urls?: string[]
    request_text?: string
    error?: string
  }
}
const status: Record<string, string> = {
  running: '进行中',
  success: '完成',
  partial: '部分成功',
  failed: '失败',
}
function Pictures({ row }: { row: Log }) {
  const [index, set] = useState<number>()
  const items = (row.detail.urls || []).map(studioAsset)
  return items.length ? (
    <div className="row">
      {items.map((url, i) => (
        <button key={url + i} className="image" onClick={() => set(i)}>
          <img
            alt="预览"
            className="thumb"
            loading="lazy"
            src={
              url.startsWith('/assets/')
                ? url + '?thumbnail=true'
                : url.replace('/images/', '/image-thumbnails/')
            }
            onError={(e) => {
              const el = e.currentTarget
              if (el.getAttribute('src') !== url) el.src = url
              else el.alt = '已清理'
            }}
          />
        </button>
      ))}
      {index != null && <Preview images={items} start={index} close={() => set(undefined)} />}
    </div>
  ) : (
    '—'
  )
}
export default function Logs() {
  const [page, go] = useState(1),
    [n, count] = useState(20),
    [start_date, start] = useState(''),
    [end_date, end] = useState(''),
    [total, sum] = useState(0),
    [items, rows] = useState<Log[]>([]),
    [selected, select] = useState<string[]>([]),
    [detail, open] = useState<Log>()
  async function load() {
    const r = await api(
      '/api/logs?' + new URLSearchParams({ page: String(page), page_size: String(n), start_date, end_date }),
    )
    rows(r.items)
    sum(r.total)
  }
  useEffect(() => {
    select([])
    load().catch(report)
    const timer = setInterval(() => {
      if (!document.hidden && page === 1) load().catch(report)
    }, 10000)
    return () => clearInterval(timer)
  }, [page, n, start_date, end_date])
  async function remove(ids: string[]) {
    if (!confirm('确定删除 ' + ids.length + ' 条日志？')) return
    await api('/api/logs/delete', { ids })
    select([])
    await load()
  }
  return (
    <Page
      title="日志"
      actions={
        <>
          <input
            aria-label="开始日期"
            type="date"
            value={start_date}
            onChange={(e) => {
              start(e.target.value)
              go(1)
            }}
          />
          <input
            aria-label="结束日期"
            type="date"
            value={end_date}
            onChange={(e) => {
              end(e.target.value)
              go(1)
            }}
          />
          <button disabled={!selected.length} onClick={() => remove(selected).catch(report)}>
            删除所选
          </button>
          <Refresh load={load} />
        </>
      }
    >
      <div className="table">
        <table>
          <thead>
            <tr>
              <th>
                <input
                  type="checkbox"
                  aria-label="全选"
                  checked={!!items.length && items.every((l) => selected.includes(l.id))}
                  onChange={(e) => select(e.target.checked ? items.map((i) => i.id) : [])}
                />
              </th>
              {['时间', '密钥', '模型', '进度', '耗时', '图片', '接口', '操作'].map((t) => (
                <th key={t}>{t}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {items.map((row) => {
              const d = row.detail
              return (
                <tr key={row.id}>
                  <td>
                    <input
                      type="checkbox"
                      checked={selected.includes(row.id)}
                      onChange={(e) =>
                        select(
                          e.target.checked ? [...selected, row.id] : selected.filter((id) => id !== row.id),
                        )
                      }
                    />
                  </td>
                  <td>{formatDate(row.time)}</td>
                  <td>{d.key_name}</td>
                  <td>{d.model}</td>
                  <td title={d.stage}>
                    <span className={'badge ' + d.status}>{status[d.status] || d.stage}</span>
                  </td>
                  <td>{duration(d.duration_ms)}</td>
                  <td>
                    <Pictures row={row} />
                  </td>
                  <td>
                    <code>{d.endpoint}</code>
                  </td>
                  <td>
                    <Icon label="详情" onClick={() => open(row)}>
                      <Eye />
                    </Icon>
                    <Icon label="删除" onClick={() => remove([row.id]).catch(report)}>
                      <Trash2 />
                    </Icon>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      {!items.length && <div className="empty">暂无调用日志</div>}
      <Pager {...{ page, n, total, setPage: go, setN: count }} />
      {detail && (
        <Modal title="调用详情" wide onClose={() => open(undefined)}>
          <strong>{detail.summary}</strong>
          <code>
            {detail.detail.endpoint} · {detail.detail.model}
          </code>
          <small>请求 ID · {detail.id}</small>
          {detail.detail.request_text && <pre>{detail.detail.request_text}</pre>}
          {detail.detail.error && <p className="danger">{detail.detail.error}</p>}
          <Pictures row={detail} />
          {detail.detail.events?.map((e, i) => (
            <header key={i}>
              {e.message}
              <small>{duration(e.elapsed_ms)}</small>
            </header>
          ))}
        </Modal>
      )}
    </Page>
  )
}
