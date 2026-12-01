import test from 'node:test'
import assert from 'node:assert/strict'
import { contextStatus } from '../src/shared/context.js'

const pi = (context, extra = {}) => ({ agent: 'pi', running: true, context, ...extra })
const now = 10 * 60000

test('only running sessions of agents that report context have the item', () => {
  const reading = { tokens: 10, window: 100, observedAt: now }
  assert.equal(contextStatus(pi(reading, { agent: 'claude' }), now), null)
  assert.equal(contextStatus(pi(reading, { agent: 'terminal' }), now), null)
  assert.equal(contextStatus(pi(reading, { running: false }), now), null)
  assert.equal(contextStatus(pi(reading, { restored: true }), now), null)
  assert.equal(contextStatus(null, now), null)
})

test('unknown readings are unavailable, never zero', () => {
  for (const reading of [
    undefined,
    { tokens: null, window: 200000, observedAt: now },
    { tokens: 5, observedAt: now },
  ]) {
    const status = contextStatus(pi(reading), now)
    assert.equal(status.value, '–')
    assert.equal(status.label, 'Context unavailable')
  }
  assert.match(contextStatus(pi({ tokens: null, window: 2, observedAt: now }), now).title, /next response/)
  const zero = contextStatus(pi({ tokens: 0, window: 200000, observedAt: now }), now)
  assert.equal(zero.value, '0%')
  assert.equal(contextStatus(pi({ tokens: 1, window: 200000, observedAt: now }), now).value, '<1%')
})

test('readings describe an estimate with its window, model and age', () => {
  const status = contextStatus(
    pi({ tokens: 84213, window: 200000, model: 'anthropic/model', observedAt: now - 3 * 60000 }),
    now,
  )
  assert.equal(status.value, '42%')
  assert.equal(status.level, '')
  assert.equal(status.label, 'Context 42% used. About 84,213 of 200,000 tokens (estimated).')
  assert.equal(
    status.title,
    'Context 42% used · About 84,213 of 200,000 tokens (estimated) · anthropic/model · Updated 3 min ago',
  )
  // An idle session keeps its last reading, labeled with its age.
  assert.match(contextStatus(pi({ tokens: 1, window: 2, observedAt: now - 3 * 3600000 }), now).title, /3 h ago/)
})

test('readings near or over the window keep their value', () => {
  assert.equal(contextStatus(pi({ tokens: 85, window: 100, observedAt: now }), now).level, 'warning')
  assert.equal(contextStatus(pi({ tokens: 96, window: 100, observedAt: now }), now).level, 'critical')
  const over = contextStatus(pi({ tokens: 250000, window: 200000, observedAt: now }), now)
  assert.equal(over.value, '125%')
  assert.equal(over.level, 'critical')
  assert.match(over.label, /250,000 of 200,000/)
})
