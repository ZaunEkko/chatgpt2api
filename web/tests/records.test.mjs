import test from 'node:test'
import assert from 'node:assert/strict'
import { groupByDate, pick, pickAll, rowTime, shortTitle, uploads, uploadsLost } from '../src/records.ts'

const now = new Date(2026, 11, 30, 0, 20)
const at = (...args) => new Date(...args).toISOString()
const row = (id, ...args) => ({ id, type: 'image', title: 't' + id, updated_at: at(...args) })

test('records group by calendar day for a week, then by month', () => {
  const groups = groupByDate(
    [
      row(1, 2026, 11, 30, 0, 10),
      row(2, 2026, 11, 29, 23, 50),
      row(3, 2026, 11, 29, 1, 0),
      row(4, 2026, 11, 24, 12, 0),
      row(5, 2026, 11, 23, 23, 0),
      row(6, 2026, 11, 2, 9, 0),
      row(7, 2026, 10, 30, 9, 0),
      row(8, 2025, 11, 30, 9, 0),
    ],
    now,
  )
  assert.deepEqual(
    groups.map((g) => [g.label, g.rows.map((r) => r.id)]),
    [
      ['今天', [1]],
      ['昨天', [2, 3]],
      ['12月24日 周四', [4]],
      ['本月更早', [5, 6]],
      ['2026年11月', [7]],
      ['2025年12月', [8]],
    ],
  )
  assert.equal(new Set(groups.map((g) => g.key)).size, groups.length)
  // A device clock slightly behind the server must not create a future group.
  assert.equal(groupByDate([row(9, 2026, 11, 31, 0, 1)], now)[0].label, '今天')
})

test('row times add the date only where the heading does not', () => {
  assert.equal(rowTime(row(1, 2026, 11, 30, 0, 5), false, now), '00:05')
  assert.equal(rowTime(row(1, 2026, 11, 26, 9, 5), true, now), '09:05')
  assert.equal(rowTime(row(1, 2026, 11, 26, 9, 5), false, now), '12/26')
  assert.equal(rowTime(row(1, 2025, 11, 26, 9, 5), false, now), '2025/12/26')
})

test('API titles drop their shared prefix but never become empty', () => {
  assert.equal(shortTitle('API 改图 · The first image'), 'The first image')
  assert.equal(shortTitle('API 生图 · \nline'), '\nline')
  assert.equal(shortTitle('API 改图 · '), 'API 改图 · ')
  assert.equal(shortTitle('聊聊 API 改图 · 用法'), '聊聊 API 改图 · 用法')
})

test('uploaded images show with the question, once', () => {
  const references = [
    { name: 'a.png', url: '/assets/a' },
    { name: 'gone.png', url: '' },
  ]
  const answer = (image_turn) => ({ role: 'assistant', content: [], image_turn })
  const ask = { role: 'user', content: 'edit' }
  const saved = [ask, answer({ source: 'API 改图', references })]
  assert.deepEqual(uploads(saved, 0), [references[0]])
  assert.deepEqual(uploads(saved, 1), [])
  assert.equal(uploadsLost(saved, 0), false)
  const live = [{ role: 'user', content: [{ type: 'image_url' }] }, answer({ references })]
  assert.deepEqual(uploads(live, 0), [])
  assert.equal(uploadsLost([ask, answer({ source: 'API 改图', references: [] })], 0), true)
  assert.equal(uploadsLost([ask, answer({ source: 'API 生图', references: [] })], 0), false)
  assert.equal(uploadsLost([ask], 0), false)
})

test('picking toggles one record, ranges with shift and whole groups', () => {
  const order = [9, 7, 5, 3, 1]
  const start = new Set([7])
  assert.deepEqual([...pick(start, order, 3)], [7, 3])
  assert.deepEqual([...pick(start, order, 7)], [])
  assert.deepEqual([...pick(start, order, 3, 7)], [7, 5, 3])
  assert.deepEqual([...pick(start, order, 9, 5)].sort(), [5, 7, 9])
  // The last clicked record may have been hidden by a search since.
  assert.deepEqual([...pick(start, order, 3, 42)], [7, 3])
  assert.deepEqual([...pickAll(start, [7, 5])], [7, 5])
  assert.deepEqual([...pickAll(new Set([7, 5, 1]), [7, 5])], [1])
  assert.deepEqual([...start], [7])
})
