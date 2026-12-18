import test from 'node:test'
import assert from 'node:assert/strict'

globalThis.addEventListener = () => {}
globalThis.localStorage = { getItem: () => null }
const { respond } = await import('../src/api.ts')

test('a truncated reply keeps visible text but is not a successful completion', async (t) => {
  const events = [
    { type: 'response.created' },
    { type: 'response.output_text.delta', delta: '第一段' },
  ]
  const body = events.map((event) => 'data: ' + JSON.stringify(event) + '\n\n').join('')
  t.mock.method(globalThis, 'fetch', async () => new Response(body))
  const visible = []
  await assert.rejects(
    respond({}, (s) => visible.push(s), (stage) => visible.push(stage)),
    /中断/,
  )
  assert.deepEqual(visible, ['正在思考', '第一段'])
})
