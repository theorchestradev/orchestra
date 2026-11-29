import test from 'node:test'
import assert from 'node:assert/strict'
import { botColorStyle, botGroups, botStatus, botGroupGap, computerLabel, stepStatus } from '../src/shared/bot.js'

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

test('screen keys become desktop input', async () => {
  const { screenKey } = await import('../src/shared/bot.js')
  const key = (key, mods = {}) => screenKey({ key, ...mods })
  assert.deepEqual(key('a'), { name: 'type_text', input: { text: 'a' } })
  assert.deepEqual(key('Ç'), { name: 'type_text', input: { text: 'Ç' } })
  assert.deepEqual(key('Enter'), { name: 'press_keys', input: { keys: 'Return' } })
  assert.deepEqual(key('ArrowLeft', { shiftKey: true }), { name: 'press_keys', input: { keys: 'shift+Left' } })
  assert.deepEqual(key('c', { metaKey: true }), { name: 'press_keys', input: { keys: 'ctrl+c' } })
  assert.deepEqual(key('T', { ctrlKey: true, shiftKey: true }), { name: 'press_keys', input: { keys: 'ctrl+shift+t' } })
  assert.deepEqual(key('F5'), { name: 'press_keys', input: { keys: 'F5' } })
  assert.equal(key('Tab'), null)
  assert.equal(key('Shift'), null)
  assert.equal(key('å', { altKey: true }), null)
  assert.equal(key('a', { isComposing: true }), null)
})

test('screen points scale to desktop pixels', async () => {
  const { screenPoint } = await import('../src/shared/bot.js')
  assert.deepEqual(screenPoint({ offsetX: 320, offsetY: 200 }, { naturalWidth: 1280, clientWidth: 640 }), {
    x: 640,
    y: 400,
  })
  assert.deepEqual(screenPoint({ offsetX: -2, offsetY: 5 }, { naturalWidth: 0, clientWidth: 0 }), { x: 0, y: 5 })
})

test('botColorStyle picks readable text for the bot color', () => {
  assert.deepEqual(botColorStyle(''), {})
  assert.deepEqual(botColorStyle('blue'), {})
  assert.equal(botColorStyle('#1e3a8a')['--on-bot-color'], '#ffffff')
  assert.equal(botColorStyle('#eab308')['--on-bot-color'], '#111111')
  assert.equal(botColorStyle('#3b82f6')['--bot-color'], '#3b82f6')
})
