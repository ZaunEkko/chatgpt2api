import test from 'node:test'
import assert from 'node:assert/strict'
import { imagePlan, imagePayload } from '../src/imagePlan.ts'

test('one shared style, one description per image; retry keeps only its own instructions', () => {
  const text = '请生成3张图，水彩风格。第一张图画猫，第二张图画狗，第三张图画鸟'
  const { batch } = imagePlan(text)
  assert.deepEqual(batch, { common: '水彩风格', items: ['画猫', '画狗', '画鸟'] })
  assert.deepEqual(imagePayload(text, 3, batch, 2), { prompt: '水彩风格\n画狗', n: 1 })
  assert.throws(() => imagePayload(text, 1, batch))
  assert.throws(() => imagePayload(text, 4, batch))
  assert.equal(imagePayload(text, 3, batch).n, 3)
})

test('recognizes explicit markers but leaves references and unnumbered variations alone', () => {
  assert.deepEqual(imagePlan('图１：日出\n图２：日落').batch.items, ['日出', '日落'])
  assert.deepEqual(imagePlan('第1张：海边\n第2张：山顶').batch.items, ['海边', '山顶'])
  for (const prompt of ['把第一张图的猫放到第二张图里', '1. 水彩\n2. 蓝色', '一只猫']) {
    assert.deepEqual(imagePlan(prompt), {})
    assert.deepEqual(imagePayload(prompt, 3), { prompt, n: 3 })
  }
  for (const prompt of [
    '第一张图：猫；第三张图：狗',
    '第一张：猫\n第二张：',
    '第1张：山\n第1张：水',
    Array.from({ length: 11 }, (_, i) => '第' + (i + 1) + '张：山').join('\n'),
  ]) {
    assert.ok(imagePlan(prompt).error)
  }
})
