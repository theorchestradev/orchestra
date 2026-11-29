import test from 'node:test'
import assert from 'node:assert/strict'
import { botGroups, botStatus, botGroupGap, computerLabel, stepStatus } from '../src/shared/bot.js'

test('bot messages share a timestamp until a long pause', () => {
  const at = 1_000_000
  const groups = botGroups([
    { id: 'a', createdAt: at },
    { id: 'b', createdAt: at + 1000 },
    { id: 'c', createdAt: at + 1000 + botGroupGap - 1 },
    { id: 'd', createdAt: at + 1000 + 2 * botGroupGap },
  ])
  assert.deepEqual(
    groups.map((g) => g.messages.map((m) => m.id)),
    [['a', 'b', 'c'], ['d']],
  )
  assert.equal(groups[0].at, at)
  assert.deepEqual(botGroups([]), [])
})

test('bot status names the current state', () => {
  assert.equal(botStatus(null), '')
  assert.equal(botStatus({ paused: true, replying: 'x' }), 'Paused')
  assert.equal(botStatus({ replying: 'x' }), 'Replying…')
  assert.equal(botStatus({}), 'Ready')
})

test('computer and command labels', () => {
  assert.equal(computerLabel(undefined), 'Off')
  assert.equal(computerLabel({ status: 'preparing' }), 'Preparing…')
  assert.equal(computerLabel({ status: 'running' }), 'Running')
  assert.equal(stepStatus({ running: true }), 'Running…')
  assert.equal(stepStatus({ error: 'Timed out.', exit: -1 }), 'Failed')
  assert.equal(stepStatus({ exit: 2 }), 'Exit 2')
  assert.equal(stepStatus({ exit: 0 }), '')
})
