import { useState, useEffect } from 'react'
import { api, size, report, duration, formatDate } from './api'
import { Page, Tabs, Refresh } from './ui'
type Counts = {
  total: number
  success: number
  failed: number
  running: number
  partial: number
  success_rate: number | null
  average_duration_ms: number | null
}
type Summary = {
  summary: Counts
  trend: (Counts & { time: string })[]
  models: (Counts & { model: string })[]
}
type Metrics = {
  memory: { percent: number; process: number; used: number; total: number }
  disk: { used: number; free: number; total: number; percent: number }
}
const rate = (s: Counts) => (s.success_rate == null ? '—' : s.success_rate.toFixed(1) + '%')
export default function Overview() {
  const [period, choose] = useState('24h'),
    [calls, rows] = useState<Summary>(),
    [system, metrics] = useState<Metrics>()
  async function load() {
    const [a, b] = await Promise.all([
      api<Summary>('/api/overview/calls?period=' + period),
      api<Metrics>('/api/overview/system'),
    ])
    rows(a)
    metrics(b)
  }
  useEffect(() => {
    load().catch(report)
    const timer = setInterval(() => {
      if (!document.hidden) load().catch(report)
    }, 30000)
    return () => clearInterval(timer)
  }, [period])
  const s = calls?.summary,
    max = Math.max(1, ...(calls?.trend || []).map((t) => t.total))
  return (
    <Page
      title="概览"
      actions={
        <>
          <Tabs
            items={[
              ['24h', '24 小时'],
              ['7d', '7 天'],
            ]}
            value={period}
            onChange={choose}
          />
          <Refresh load={load} />
        </>
      }
    >
      {s && (
        <>
          <div className="metrics">
            {[
              ['调用量', s.total, '成功 ' + s.success + ' · 失败 ' + s.failed],
              ['成功率', rate(s), '部分成功 ' + s.partial],
              ['进行中', s.running, '当前时间段'],
              ['平均耗时', s.average_duration_ms ? duration(s.average_duration_ms) : '—', '已完成的调用'],
            ].map(([label, v, desc]) => (
              <div className="panel" key={label}>
                <small>{label}</small>
                <strong>{v}</strong>
                <small>{desc}</small>
              </div>
            ))}
          </div>
          <div className="grid2">
            <section className="panel">
              <h2>调用趋势</h2>
              {s.total ? (
                <>
                  <div className="chart">
                    {calls.trend.map((t) => (
                      <div key={t.time} title={formatDate(t.time) + ' · ' + t.total + ' 次'}>
                        <span style={{ height: (t.total / max) * 100 + '%' }}>
                          <i style={{ height: (t.failed / (t.total || 1)) * 100 + '%' }} />
                        </span>
                      </div>
                    ))}
                  </div>
                  <header>
                    <small>{formatDate(calls.trend[0].time)}</small>
                    <small>红色为失败请求</small>
                  </header>
                </>
              ) : (
                <div className="empty">这个时段暂无调用</div>
              )}
            </section>
            <section className="panel">
              <h2>模型调用</h2>
              {calls.models.length ? (
                <div className="table">
                  <table>
                    <thead>
                      <tr>
                        <th>模型</th>
                        <th>调用</th>
                        <th>成功率</th>
                      </tr>
                    </thead>
                    <tbody>
                      {calls.models.map((m) => (
                        <tr key={m.model}>
                          <td>{m.model}</td>
                          <td>{m.total}</td>
                          <td>{rate(m)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <div className="empty">暂无模型调用</div>
              )}
            </section>
          </div>
        </>
      )}
      <h2>系统资源</h2>
      <div className="grid2">
        {(
          [
            ['内存', system?.memory],
            ['磁盘', system?.disk],
          ] as const
        ).map(([label, v]) => (
          <section className="panel stack" key={label}>
            {label}{' '}
            {v && (
              <>
                <strong>{v.percent.toFixed(1)}%</strong>
                <progress max="100" value={v.percent} />
                <small>
                  {size(v.used)} / {size(v.total)} ·{' '}
                  {'process' in v ? '进程 ' + size(v.process) : '剩余 ' + size(v.free)}
                </small>
              </>
            )}
          </section>
        ))}
      </div>
    </Page>
  )
}
