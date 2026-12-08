import test from 'node:test'
import assert from 'node:assert/strict'
import {
  botColorStyle,
  botGroups,
  botMessageVisible,
  botStatus,
  botGroupGap,
  computerLabel,
  journalDayLabel,
  routineProgress,
  routineRepeat,
  routineSchedule,
  stepStatus,
} from '../src/shared/bot.js'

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
  assert.equal(
    botStatus({ replying: 'x', messages: [{ id: 'x', steps: [{ approval: 'a' }] }] }),
    'Waiting for your approval…',
  )
  assert.equal(botStatus({ replying: 'x', messages: [{ id: 'x', routine: 'Check' }] }), 'Working on a scheduled task…')
})

test('computer and command labels', () => {
  assert.equal(computerLabel(undefined), 'Off')
  assert.equal(computerLabel({ status: 'preparing' }), 'Preparing…')
  assert.equal(computerLabel({ status: 'running' }), 'Running')
  assert.equal(stepStatus({ running: true }), 'Running…')
  assert.equal(stepStatus({ running: true, approval: 'a' }), 'Waiting for you')
  assert.equal(stepStatus({ error: 'Denied by you.' }), 'Denied')
  assert.equal(stepStatus({ error: 'Not allowed in a scheduled task.' }), 'Not allowed')
  assert.equal(stepStatus({ output: 'Allowed by you.', exit: 0 }), 'Allowed')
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

test('scheduled replies show only once they have something to say', () => {
  const routine = (text, extra = {}) => ({ id: 'r', routine: 'Email check', text, ...extra })
  assert.equal(botMessageVisible({ id: 'u', text: 'hi' }, ''), true)
  assert.equal(botMessageVisible(routine(''), 'r'), false)
  assert.equal(botMessageVisible(routine('[sil'), 'r'), false)
  assert.equal(botMessageVisible(routine('[silent]'), ''), false)
  assert.equal(botMessageVisible(routine('Two new emails'), 'r'), true)
  assert.equal(botMessageVisible(routine('', { error: 'Failed.' }), ''), true)
})

test('scheduled tasks describe when they run', () => {
  const now = new Date(2026, 2, 4, 10, 0).getTime()
  assert.match(routineSchedule({ every: 5, next: now + 5 * 60_000 }, now), /^Every 5 min · next /)
  assert.match(routineSchedule({ every: 1440, next: now }, now), /^Daily/)
  assert.match(routineSchedule({ every: 120, next: now }, now), /^Every 2 h/)
  assert.match(routineSchedule({ next: now + 86_400_000 }, now), /^Once · \S+ Mar 5, /)
})

test('scheduled tasks show when they are off and how close they are to running', () => {
  const now = new Date(2026, 2, 4, 10, 0).getTime()
  assert.match(routineSchedule({ every: 30, next: now, paused: true }, now), /^Every 30 min · Off$/)
  assert.equal(routineProgress({ every: 30, next: now + 15 * 60_000 }, now), 0.5)
  assert.equal(routineProgress({ every: 30, next: now + 15 * 60_000, paused: true }, now), 0)
  assert.equal(routineProgress({ next: now + 3 * 3_600_000 }, now), 0)
  assert.equal(routineProgress({ next: now - 1 }, now), 1)
})

test('journal days read as today, yesterday or a date', () => {
  const now = new Date(2026, 2, 4, 0, 30).getTime()
  assert.equal(journalDayLabel('2026-03-04', now), 'Today')
  assert.equal(journalDayLabel('2026-03-03', now), 'Yesterday')
  assert.match(journalDayLabel('2026-03-01', now), /^\S+ Mar 1$/)
  assert.match(journalDayLabel('2025-12-30', now), /Dec 30, 2025$/)
})

test('routine repeat splits minutes into the largest whole unit', () => {
  assert.deepEqual(routineRepeat(0), { once: true, count: 1, unit: 1440 })
  assert.deepEqual(routineRepeat(2880), { once: false, count: 2, unit: 1440 })
  assert.deepEqual(routineRepeat(360), { once: false, count: 6, unit: 60 })
  assert.deepEqual(routineRepeat(45), { once: false, count: 45, unit: 1 })
})
