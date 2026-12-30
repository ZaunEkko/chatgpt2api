import { useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent, type ReactNode } from 'react'
import {
  SquarePen,
  RefreshCw,
  Trash2,
  MessageSquare,
  Image,
  AudioLines,
  X,
  History as Clock,
  Folder as FolderIcon,
  FolderPlus,
  FolderInput,
  Pencil,
  ChevronRight,
  Search,
  ListChecks,
  Square,
  SquareCheck,
} from 'lucide-react'
import { api, notice, report } from './api'
import { Icon, Modal } from './ui'
import { groupByDate, pick, pickAll, rowTime, shortTitle, type Folder, type Row } from './records'

export const icons = { chat: MessageSquare, image: Image, speech: AudioLines, transcription: AudioLines }
const dragType = 'application/x-studio-record'
// Long groups start short so the ones below stay within reach.
const pageSize = 30

function Section({
  label,
  icon,
  count,
  open,
  toggle,
  actions,
  onDropRow,
  children,
}: {
  label: string
  icon?: ReactNode
  count: number
  open: boolean
  toggle: () => void
  actions?: ReactNode
  onDropRow?: (id: number) => void
  children: ReactNode
}) {
  const [over, hover] = useState(false)
  const accepts = (e: DragEvent) => !!onDropRow && e.dataTransfer.types.includes(dragType)
  return (
    <section
      className={over ? 'over' : ''}
      onDragOver={(e) => {
        if (!accepts(e)) return
        e.preventDefault()
        hover(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node)) hover(false)
      }}
      onDrop={(e) => {
        hover(false)
        if (!accepts(e)) return
        e.preventDefault()
        onDropRow!(Number(e.dataTransfer.getData(dragType)))
      }}
    >
      <div className="row group">
        <button className="plain grow" aria-expanded={open} onClick={toggle}>
          <ChevronRight className="chevron" />
          {icon}
          <span className="truncate">{label}</span>
          <small>{count}</small>
        </button>
        {actions}
      </div>
      {open && children}
    </section>
  )
}

export default function History({
  rows,
  folders,
  active,
  busy,
  subject,
  refresh,
  open: select,
  create,
  remove,
}: {
  rows: Row[]
  folders: Folder[]
  active?: number
  busy: boolean
  subject: string
  refresh: () => Promise<unknown>
  open: (row: Row) => void
  create: () => void
  remove: (row?: Row) => void
}) {
  const storage = 'studio:groups:' + subject
  const [query, type] = useState(''),
    [found, results] = useState<Row[]>(),
    [toggled, setToggled] = useState<Record<string, boolean>>(() =>
      JSON.parse(sessionStorage.getItem(storage) || '{}'),
    ),
    [shown, reveal] = useState<Record<string, number>>({}),
    [naming, rename] = useState<Folder>(),
    [moving, move] = useState<Row[]>(),
    [picked, choose] = useState<Set<number>>(),
    [name, setName] = useState(''),
    [saving, lock] = useState(false)
  const last = useRef<number | undefined>(undefined)
  const term = query.trim()

  useEffect(() => {
    results(undefined)
    if (!term) return
    const control = new AbortController()
    const timer = setTimeout(() => {
      api<Row[]>('/api/conversations?q=' + encodeURIComponent(term), undefined, 'GET', control.signal)
        .then(results)
        .catch((e) => {
          if (control.signal.aborted) return
          results([])
          report(e)
        })
    }, 250)
    return () => {
      clearTimeout(timer)
      control.abort()
    }
  }, [term])

  const known = useMemo(() => new Set(folders.map((f) => f.id)), [folders])
  const byFolder = useMemo(() => {
    const map = new Map<number, Row[]>()
    for (const row of rows) {
      // A folder removed in another tab must not hide its records.
      const id = known.has(row.folder_id!) ? row.folder_id! : 0
      const items = map.get(id)
      if (items) items.push(row)
      else map.set(id, [row])
    }
    return map
  }, [rows, known])
  const dates = groupByDate(byFolder.get(0) || [])
  // Moves and deletions show up in the results without searching again.
  const current = new Map(rows.map((r) => [r.id, r]))
  const hits = found?.flatMap((hit) => {
    const row = current.get(hit.id)
    return row ? [{ ...row, snippet: hit.snippet }] : []
  })

  // Records deleted since they were picked no longer count.
  const chosen = picked ? rows.filter((r) => picked.has(r.id)) : []
  // Filled while rendering: the records on screen, top to bottom.
  const order: number[] = []
  function choosing(ids?: Set<number>) {
    last.current = undefined
    choose(ids)
  }
  function click(row: Row, e: MouseEvent) {
    const quick = e.shiftKey || e.ctrlKey || e.metaKey
    if (!picked && !quick) return select(row)
    choose(pick(picked || new Set(), order, row.id, e.shiftKey ? last.current : undefined))
    last.current = row.id
  }

  const isOpen = (key: string, items: Row[], initially = false) =>
    toggled[key] ?? (initially || items.some((r) => r.id === active))
  function toggle(key: string, open: boolean) {
    const next = { ...toggled, [key]: !open }
    setToggled(next)
    sessionStorage.setItem(storage, JSON.stringify(next))
  }
  async function run(action: () => Promise<void>) {
    lock(true)
    try {
      await action()
      move(undefined)
      rename(undefined)
    } catch (e) {
      report(e)
    } finally {
      lock(false)
      refresh().catch(report)
    }
  }
  const file = (items: Row[], folder: Folder | undefined) =>
    run(async () => {
      await api('/api/conversations/move', { ids: items.map((r) => r.id), folder_id: folder?.id || 0 })
      choosing()
      notice(folder ? '已移到“' + folder.name + '”' : '已移回时间列表')
    })
  const dropInto = (folder?: Folder) => (id: number) => {
    const row = current.get(id)
    const inside = new Set(byFolder.get(folder?.id || 0))
    const items = (picked?.has(id) ? chosen : row ? [row] : []).filter((r) => !inside.has(r))
    if (items.length) file(items, folder)
  }
  function ask(items: Row[]) {
    setName('')
    move(items)
  }
  function edit(folder: Folder) {
    setName(folder.name)
    rename(folder)
  }

  function line(row: Row, grouped: boolean) {
    const I = icons[row.type] || MessageSquare
    const on = picked?.has(row.id)
    order.push(row.id)
    const time = row.updated_at ? new Date(row.updated_at).toLocaleString() : ''
    return (
      <div
        key={row.id}
        className="row record"
        aria-current={row.id === active ? 'true' : undefined}
        draggable={!busy}
        onDragStart={(e) => {
          e.dataTransfer.setData(dragType, String(row.id))
          e.dataTransfer.effectAllowed = 'move'
        }}
      >
        <button
          className="plain grow"
          disabled={busy}
          title={row.title + (time && '\n' + time)}
          aria-pressed={picked && on}
          onClick={(e) => click(row, e)}
        >
          {picked ? on ? <SquareCheck className="on" /> : <Square /> : <I />}
          <span className="grow">
            <span className="truncate">{shortTitle(row.title)}</span>
            {row.snippet && <small className="truncate">{row.snippet}</small>}
          </span>
          <time>{rowTime(row, grouped)}</time>
        </button>
        {!picked && (
          <>
            <Icon label="移到文件夹" onClick={() => ask([row])}>
              <FolderInput />
            </Icon>
            <Icon label="删除" disabled={busy} onClick={() => remove(row)}>
              <X />
            </Icon>
          </>
        )}
      </div>
    )
  }
  function lines(key: string, items: Row[], grouped: boolean) {
    const limit = shown[key] || pageSize
    return (
      <>
        {items.slice(0, limit).map((row) => line(row, grouped))}
        {items.length > limit && (
          <button className="plain more" onClick={() => reveal({ ...shown, [key]: limit + 100 })}>
            再显示 {Math.min(100, items.length - limit)} 条
          </button>
        )}
      </>
    )
  }
  const pickGroup = (items: Row[]) =>
    items.length > 0 && (
      <button
        className="plain"
        onClick={() =>
          choosing(
            pickAll(
              picked!,
              items.map((r) => r.id),
            ),
          )
        }
      >
        {items.every((r) => picked!.has(r.id)) ? '取消全选' : '全选'}
      </button>
    )
  const moveAll = (items: Row[]) =>
    picked ? (
      pickGroup(items)
    ) : (
      <Icon label="全部移到文件夹" onClick={() => ask(items)}>
        <FolderInput />
      </Icon>
    )

  return (
    <>
      <aside className="history">
        <button className="new" disabled={busy} onClick={create}>
          <SquarePen />
          新建
        </button>
        <label className="search">
          <Search />
          <input
            type="search"
            aria-label="搜索记录"
            placeholder="搜索标题和描述"
            value={query}
            onChange={(e) => type(e.target.value)}
          />
        </label>
        <header>
          <small>记录 {rows.length}</small>
          <div className="row">
            <Icon
              label={picked ? '退出多选' : '多选'}
              aria-pressed={!!picked}
              disabled={!rows.length}
              onClick={() => choosing(picked ? undefined : new Set())}
            >
              <ListChecks />
            </Icon>
            <Icon label="新建文件夹" onClick={() => edit({ id: 0, name: '' })}>
              <FolderPlus />
            </Icon>
            <Icon label="刷新记录" onClick={() => refresh().catch(report)}>
              <RefreshCw />
            </Icon>
            <Icon label="清空" disabled={busy || !rows.length} onClick={() => remove()}>
              <Trash2 />
            </Icon>
          </div>
        </header>
        <div className="records">
          {term ? (
            <>
              <div className="row group">
                <small className="grow" role="status">
                  {hits ? '找到 ' + hits.length + ' 条' : '搜索中…'}
                </small>
                {!!hits?.length && moveAll(hits)}
              </div>
              {hits && lines('search:' + term, hits, false)}
            </>
          ) : (
            <>
              {folders.map((folder) => {
                const items = byFolder.get(folder.id) || [],
                  key = 'folder:' + folder.id,
                  open = isOpen(key, items)
                return (
                  <Section
                    key={key}
                    label={folder.name}
                    icon={<FolderIcon />}
                    count={items.length}
                    open={open}
                    toggle={() => toggle(key, open)}
                    onDropRow={dropInto(folder)}
                    actions={
                      picked ? (
                        pickGroup(items)
                      ) : (
                        <>
                          <Icon label="重命名文件夹" onClick={() => edit(folder)}>
                            <Pencil />
                          </Icon>
                          <Icon
                            label="删除文件夹"
                            onClick={() => {
                              const kept = items.length
                                ? '里面的 ' + items.length + ' 条记录会回到时间列表。'
                                : ''
                              if (confirm('删除文件夹“' + folder.name + '”？' + kept))
                                run(async () => {
                                  await api('/api/conversation-folders/' + folder.id, undefined, 'DELETE')
                                })
                            }}
                          >
                            <X />
                          </Icon>
                        </>
                      )
                    }
                  >
                    {items.length ? lines(key, items, false) : <small className="hint">把记录拖到这里</small>}
                  </Section>
                )
              })}
              {dates.map((group, i) => {
                const open = isOpen(group.key, group.rows, !i)
                return (
                  <Section
                    key={group.key}
                    label={group.label}
                    count={group.rows.length}
                    open={open}
                    toggle={() => toggle(group.key, open)}
                    onDropRow={dropInto()}
                    actions={moveAll(group.rows)}
                  >
                    {lines(group.key, group.rows, true)}
                  </Section>
                )
              })}
              {!rows.length && (
                <div className="empty">
                  <Clock />
                  暂无记录
                </div>
              )}
            </>
          )}
        </div>
        {picked && (
          <footer className="picked">
            <small className="grow" role="status">
              {chosen.length ? '已选 ' + chosen.length + ' 条' : '点选记录，按 Shift 连选'}
            </small>
            <button type="button" onClick={() => choosing()}>
              取消
            </button>
            <button type="button" className="primary" disabled={!chosen.length} onClick={() => ask(chosen)}>
              移动
            </button>
          </footer>
        )}
      </aside>
      {naming && (
        <Modal
          title={naming.id ? '重命名文件夹' : '新建文件夹'}
          busy={saving}
          onClose={() => rename(undefined)}
          onSave={() =>
            run(async () => {
              const path = '/api/conversation-folders' + (naming.id ? '/' + naming.id : '')
              await api(path, { name }, naming.id ? 'PATCH' : 'POST')
            })
          }
        >
          <input
            autoFocus
            required
            maxLength={40}
            aria-label="文件夹名称"
            placeholder="文件夹名称"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </Modal>
      )}
      {moving && (
        <Modal
          title={moving.length > 1 ? '移动 ' + moving.length + ' 条记录' : '移到文件夹'}
          busy={saving}
          action="新建并移入"
          onClose={() => move(undefined)}
          onSave={() =>
            run(async () => {
              const folder = await api<Folder>('/api/conversation-folders', { name })
              await api('/api/conversations/move', { ids: moving.map((r) => r.id), folder_id: folder.id })
              choosing()
              notice('已移到“' + folder.name + '”')
            })
          }
        >
          {(folders.length > 0 || moving.some((r) => known.has(r.folder_id!))) && (
            <div className="folders">
              {folders.map((folder) => (
                <button
                  type="button"
                  key={folder.id}
                  disabled={saving || moving.every((r) => r.folder_id === folder.id)}
                  onClick={() => file(moving, folder)}
                >
                  <FolderIcon />
                  <span className="truncate">{folder.name}</span>
                </button>
              ))}
              {moving.some((r) => known.has(r.folder_id!)) && (
                <button type="button" disabled={saving} onClick={() => file(moving, undefined)}>
                  <Clock />
                  移回时间列表
                </button>
              )}
            </div>
          )}
          <input
            required
            maxLength={40}
            aria-label="新文件夹名称"
            placeholder={(folders.length ? '或' : '') + '输入新文件夹名称'}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </Modal>
      )}
    </>
  )
}
