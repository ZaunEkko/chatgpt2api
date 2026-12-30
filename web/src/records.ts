export type Row = {
  id: number
  type: 'chat' | 'image' | 'speech' | 'transcription'
  title: string
  model?: string
  folder_id?: number
  updated_at?: string
  snippet?: string
}
export type Folder = { id: number; name: string }
export type Group = { key: string; label: string; rows: Row[] }

const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate())
// Compare calendar dates, not elapsed hours. Rounding absorbs the 23 and 25
// hour days around a clock change.
const daysAgo = (d: Date, now: Date) =>
  Math.round((startOfDay(now).getTime() - startOfDay(d).getTime()) / 86400000)

// One group per day for the last week, then one per month. Rows arrive newest
// first and keep that order.
export function groupByDate(rows: Row[], now = new Date()): Group[] {
  const groups = new Map<string, Group>()
  for (const row of rows) {
    const d = new Date(row.updated_at || 0)
    const age = daysAgo(d, now)
    const month = d.getFullYear() + '-' + (d.getMonth() + 1)
    let key = 'month:' + month
    let label = d.getFullYear() + '年' + (d.getMonth() + 1) + '月'
    if (age < 7) {
      key = 'day:' + month + '-' + d.getDate()
      label =
        age <= 0
          ? '今天'
          : age === 1
            ? '昨天'
            : d.getMonth() + 1 + '月' + d.getDate() + '日 周' + '日一二三四五六'[d.getDay()]
    } else if (d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth()) label = '本月更早'
    const group = groups.get(key)
    if (group) group.rows.push(row)
    else groups.set(key, { key, label, rows: [row] })
  }
  return [...groups.values()]
}

// The group heading already gives the day for the last week.
export function rowTime(row: Row, grouped: boolean, now = new Date()) {
  if (!row.updated_at) return ''
  const d = new Date(row.updated_at)
  const two = (n: number) => String(n).padStart(2, '0')
  const age = daysAgo(d, now)
  if (age <= 0 || (grouped && age < 7)) return two(d.getHours()) + ':' + two(d.getMinutes())
  const date = d.getMonth() + 1 + '/' + d.getDate()
  return grouped || d.getFullYear() === now.getFullYear() ? date : d.getFullYear() + '/' + date
}

// Every API record starts with the same words, which leaves no room for the
// part that differs. The full title stays in the tooltip.
export const shortTitle = (title: string) => title.replace(/^API (改图|生图) · (?=.)/s, '')

// Toggle one record, or with shift everything between it and the last one
// clicked. Order is what the list shows, across groups.
export function pick(picked: Set<number>, order: number[], id: number, last?: number) {
  const next = new Set(picked)
  const from = last === undefined ? -1 : order.indexOf(last)
  if (from >= 0) {
    const to = order.indexOf(id)
    for (const each of order.slice(Math.min(from, to), Math.max(from, to) + 1)) next.add(each)
  } else if (!next.delete(id)) next.add(id)
  return next
}
// Add a whole group, or drop it when every record is already picked.
export function pickAll(picked: Set<number>, ids: number[]) {
  const next = new Set(picked)
  const all = ids.every((id) => next.has(id))
  for (const id of ids) all ? next.delete(id) : next.add(id)
  return next
}

type Msg = {
  role: string
  content: unknown
  image_turn?: { source?: string; references?: { name: string; url: string }[] }
}
// The images uploaded with a question. Only the first display of a new turn
// has them in the question itself; saved turns keep them with the answer.
export function uploads(messages: Msg[], index: number) {
  const m = messages[index]
  if (m.role !== 'user') return []
  if (Array.isArray(m.content) && m.content.some((p) => p.type === 'image_url')) return []
  return (messages[index + 1]?.image_turn?.references || []).filter((r) => r.url)
}
// API edits recorded before references were stored cannot show them.
export const uploadsLost = (messages: Msg[], index: number) =>
  messages[index].role === 'user' &&
  messages[index + 1]?.image_turn?.source === 'API 改图' &&
  !uploads(messages, index).length
