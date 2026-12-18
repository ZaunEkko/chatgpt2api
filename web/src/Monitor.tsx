import { useEffect, useState } from 'react'
import { api, duration, report } from './api'
import { Page, Refresh } from './ui'
type Active = {
  id: string
  key_name: string
  model: string
  started_at: string
  endpoint: string
  stage: string
  elapsed_ms: number
}
export default function Monitor() {
  const [calls, rows] = useState<Active[]>([]),
    [paused, pause] = useState(false),
    [stamp, at] = useState('')
  async function load() {
    const data = await api<{ items: Active[] }>('/api/monitor')
    rows(data.items.sort((a, b) => b.elapsed_ms - a.elapsed_ms))
    at(new Date().toLocaleTimeString())
  }
  useEffect(() => {
    if (paused) return
    load().catch(report)
    const timer = setInterval(() => {
      if (!document.hidden) load().catch(report)
    }, 3000)
    return () => clearInterval(timer)
  }, [paused])
  return (
    <Page
      title="请求监控"
      actions={
        <>
          <button onClick={() => pause(!paused)}>{paused ? '继续刷新' : '暂停刷新'}</button>
          <Refresh load={load} />
        </>
      }
    >
      <header>
        <h2>进行中 · {calls.length}</h2>
        <small>
          {stamp} · {paused ? '已暂停' : '每 3 秒刷新'}
        </small>
      </header>
      <div className="table">
        <table>
          <thead>
            <tr>
              {['开始时间', '密钥', '来源', '模型', '阶段', '已等待', '接口'].map((t) => (
                <th key={t}>{t}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {calls.map((c) => (
              <tr key={c.id}>
                <td>{c.started_at}</td>
                <td>{c.key_name}</td>
                <td>{c.endpoint.startsWith('/v1/') ? 'API' : '网页'}</td>
                <td>{c.model}</td>
                <td>
                  <span className="badge">{c.stage}</span>
                </td>
                <td>{duration(c.elapsed_ms)}</td>
                <td>
                  <code>{c.endpoint}</code>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!calls.length && (
        <div className="empty">
          暂无进行中的请求<a href="/logs">查看调用日志</a>
        </div>
      )}
    </Page>
  )
}
