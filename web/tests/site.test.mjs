import test from 'node:test'
import assert from 'node:assert/strict'
import { entry, afterLogin, imageExample } from '../src/site.ts'

test('the landing page only replaces the login form at the root, when enabled', () => {
  assert.equal(entry('/', true), 'landing')
  assert.equal(entry('', true), 'landing')
  assert.equal(entry('/', false), 'login')
  assert.equal(entry('/login', true), 'login')
  assert.equal(entry('/gallery', true), 'login')
})

test('signing in returns to the requested page and never leaves the site', () => {
  assert.equal(afterLogin('/gallery'), '/gallery')
  assert.equal(afterLogin('/settings/'), '/settings')
  assert.equal(afterLogin('/'), '/chat')
  assert.equal(afterLogin('/login'), '/chat')
  assert.equal(afterLogin('//example.com'), '/chat')
  assert.equal(afterLogin('/a/b'), '/chat')
})

test('the API example targets this deployment', () => {
  const sample = imageExample('https://studio.example.test')
  assert.match(sample, /^curl https:\/\/studio\.example\.test\/v1\/images\/generations/)
  assert.match(sample, /Bearer \$API_KEY/)
})
