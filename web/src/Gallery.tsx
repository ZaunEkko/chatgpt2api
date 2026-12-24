import { useState, useEffect } from 'react'
import { Download, Link2, Trash2 } from 'lucide-react'
import { Page, Tabs, Icon, Pager, Preview, Refresh } from './ui'
import { api, request, notice, report, copy, size, download } from './api'
type Photo = {
  url: string
  name: string
  rel: string
  thumbnail_url: string
  created_at: string
  size: number
  width: number
  height: number
  storage: string
}
export default function Gallery() {
  const [items, rows] = useState<Photo[]>([]),
    [selected, select] = useState<string[]>([]),
    [page, go] = useState(1),
    [n, count] = useState(20),
    [mode, tab] = useState('网格'),
    [info, stats] = useState<Record<string, number>>({}),
    [start_date, start] = useState(''),
    [end_date, end] = useState(''),
    [preview, show] = useState<number>()
  const visible = items.slice((page - 1) * n, page * n)
  async function load() {
    const [data, storage] = await Promise.all([
      api('/api/images?' + new URLSearchParams({ start_date, end_date })),
      api('/api/images/storage'),
    ])
    rows(data.items)
    stats(storage)
    select([])
    go(1)
  }
  useEffect(() => {
    load().catch(report)
  }, [start_date, end_date])
  async function remove(paths?: string[]) {
    if (
      !confirm(
        '确定删除' +
          (paths ? '所选 ' + paths.length + ' 张图片' : '所选日期内的全部图片') +
          '？此操作无法撤销。',
      )
    )
      return
    await api('/api/images/delete', paths ? { paths } : { start_date, end_date, all_matching: true })
    await load()
  }
  async function optimize(clean: boolean) {
    if (!clean) {
      if (!confirm('压缩本地图片？')) return
      const r = await api('/api/images/storage/compress', {})
      notice('已节省 ' + size(r.saved_bytes))
    } else {
      const target = Number(prompt('目标可用空间（MB），按时间从旧到新清理', '500'))
      if (!Number.isInteger(target) || target <= 0) return
      const path = '/api/images/storage/cleanup-to-target?target_free_mb=' + target
      const r = await api(path + '&dry_run=true', {})
      if (!r.removed) return notice('无需清理')
      if (!confirm('将删除 ' + r.removed + ' 张图片，预计释放 ' + r.freed_mb + ' MB。确认继续？')) return
      await api(path + '&dry_run=false', {})
    }
    await load()
  }
  return (
    <Page
      title="图库"
      actions={
        <>
          <Tabs value={mode} items={['网格', '列表']} onChange={tab} />
          <Refresh load={load} />
        </>
      }
    >
      <header>
        <p>
          共 {items.length} 张 · 本地占用 {size(info.image_size_bytes)} · 磁盘剩余{' '}
          {size(info.disk_free_mb * 1048576)}
        </p>
        <div className="row">
          <button onClick={() => optimize(false).catch(report)}>压缩</button>
          <button onClick={() => optimize(true).catch(report)}>清理空间</button>
        </div>
      </header>
      <div className="row wrap">
        <input aria-label="开始日期" type="date" value={start_date} onChange={(e) => start(e.target.value)} />
        <input aria-label="结束日期" type="date" value={end_date} onChange={(e) => end(e.target.value)} />
        <button disabled={!start_date && !end_date} onClick={() => remove().catch(report)}>
          按日期删除
        </button>
        <button onClick={() => select(visible.map((p) => p.rel))}>全选本页</button>
        <button onClick={() => select(selected.length === items.length ? [] : items.map((i) => i.rel))}>
          {selected.length === items.length ? '取消全选' : '全部选择'}
        </button>
        <button
          disabled={!selected.length}
          onClick={() =>
            request('/api/images/download', { paths: selected })
              .then((r) => r.blob())
              .then((b) => download(b, 'images.zip'))
              .catch(report)
          }
        >
          <Download />
          打包 {selected.length}
        </button>
        <button disabled={!selected.length} onClick={() => remove(selected).catch(report)}>
          删除所选
        </button>
      </div>
      <div className={mode === '网格' ? 'gallery' : 'gallery list'}>
        {visible.map((p, i) => (
          <div key={p.rel} className="tile">
            <button className="image" onClick={() => show(i)}>
              <img
                alt={p.name}
                loading="lazy"
                src={p.thumbnail_url}
                onError={(e) => {
                  if (e.currentTarget.getAttribute('src') !== p.url) e.currentTarget.src = p.url
                }}
              />
            </button>
            <div className="row">
              <input
                type="checkbox"
                aria-label="选择图片"
                checked={selected.includes(p.rel)}
                onChange={(e) =>
                  select(e.target.checked ? [...selected, p.rel] : selected.filter((k) => k !== p.rel))
                }
              />
              <span className="grow truncate" title={p.created_at + ' · ' + p.storage + ' · ' + p.name}>
                {p.width && p.width + '×' + p.height + ' · '}
                {size(p.size)}
              </span>
              <Icon label="复制地址" onClick={() => copy(new URL(p.url, location.href).href)}>
                <Link2 />
              </Icon>
              <a className="icon" href={p.url} download={p.name}>
                <Download />
              </a>
              <Icon label="删除" onClick={() => remove([p.rel]).catch(report)}>
                <Trash2 />
              </Icon>
            </div>
          </div>
        ))}
      </div>
      {!items.length && <div className="empty">暂无图片</div>}
      <Pager {...{ n, page, total: items.length, setPage: go, setN: count }} />
      {preview != null && (
        <Preview
          images={visible.map((p) => p.url)}
          placeholders={visible.map((p) => p.thumbnail_url)}
          start={preview}
          close={() => show(undefined)}
        />
      )}
    </Page>
  )
}
