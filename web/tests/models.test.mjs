import test from 'node:test'
import assert from 'node:assert/strict'
import { preferred, settingsKey, studioAsset, imageLabel } from '../src/models.ts'

test('remember a permitted model, fall back to the current authorized list after revocation', () => {
  const available = [{ id: 'first' }, { id: 'site-default', default: true }, { id: 'personal' }]
  assert.equal(preferred(available, 'personal'), 'personal')
  assert.equal(preferred([...available, { id: 'another-device', recent: true }], 'personal'), 'another-device')
  assert.equal(preferred(available, 'removed'), 'site-default')
  assert.equal(preferred(available.slice(2), 'site-default'), 'personal')
  assert.equal(preferred([], 'personal'), '')
  assert.notEqual(settingsKey('user:123', 'image'), settingsKey('user:124', 'image'))
  assert.notEqual(settingsKey('user:123', 'chat'), settingsKey('user:123', 'image'))
})

test('history replaces expired signed links with owner-authenticated asset paths', () => {
  assert.equal(
    studioAsset('https://example.com/assets/image-123?expires=1&signature=expired'),
    '/assets/image-123',
  )
  assert.equal(studioAsset('/assets/image_123'), '/assets/image_123')
  assert.equal(studioAsset('https://example.com/path/p.png'), 'https://example.com/path/p.png')
  assert.equal(studioAsset('data:image/png;base64,ABCD'), 'data:image/png;base64,ABCD')
})

test('the route distinguishes images even when the display name is identical', () => {
  assert.equal(imageLabel({ id: 'codex-gpt-image-2', route: 'codex' }), 'gpt-image-2 · Codex')
  assert.equal(imageLabel({ id: 'gpt-image-2', route: 'web' }), 'gpt-image-2 · 网页')
  assert.equal(imageLabel({ id: 'gpt-image-2.6-flare', route: 'codex' }), 'gpt-image-2.6-flare · Codex')
})
