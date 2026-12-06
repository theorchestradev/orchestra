import test from 'node:test'
import assert from 'node:assert/strict'
import {
  groupSessions,
  sessionStage,
  sidebarGroupRows,
  sidebarGrouping,
  sidebarGroupingOptions,
} from '../src/shared/sessionGroups.js'

test('session stages follow the Board columns', () => {
  const active = { hasLaunched: true, running: true }
  assert.equal(sessionStage({}), 'todo')
  assert.equal(sessionStage({ ...active, activity: 'working' }), 'progress')
  assert.equal(sessionStage({ ...active, activity: 'waiting' }, 'open'), 'needs')
  assert.equal(sessionStage({ hasLaunched: true }, 'draft'), 'review')
  assert.equal(sessionStage({ ...active, activity: 'waiting' }, 'merged'), 'done')
  assert.equal(sessionStage({ hasLaunched: true, restored: true }), 'progress')
})

test('Project is offered and kept only outside Arc Mode', () => {
  assert.deepEqual(
    sidebarGroupingOptions(false).map((o) => o.id),
    ['none', 'status', 'pr', 'project'],
  )
  assert.deepEqual(
    sidebarGroupingOptions(true).map((o) => o.id),
    ['none', 'status', 'pr'],
  )
  assert.equal(sidebarGrouping('', false), 'project')
  assert.equal(sidebarGrouping('', true), 'none')
  assert.equal(sidebarGrouping('status', true), 'status')
  assert.equal(sidebarGrouping('none', false), 'none')
})

test('sessions group by pull request state, skipping empty groups', () => {
  const items = ['a', 'b', 'c'].map((id) => ({ session: { id } }))
  const states = { a: 'merged', c: 'open' }
  assert.deepEqual(
    groupSessions(items, 'pr', (s) => states[s.id]).map((g) => [g.id, g.items.map((i) => i.session.id)]),
    [
      ['open', ['c']],
      ['merged', ['a']],
      ['none', ['b']],
    ],
  )
})

test('sidebar rows put headings before grouped sessions across workspaces and leave out other rows', () => {
  const first = {
    id: 'w1',
    folders: [{ id: 'f', name: 'Folder', collapsed: true }],
    sessions: [
      { id: 'a', hasLaunched: true, running: true, activity: 'waiting' },
      { id: 'b', folderID: 'f' },
    ],
  }
  const second = { id: 'w2', sessions: [{ id: 'c', hasLaunched: true, running: true, activity: 'working' }] }
  const rows = sidebarGroupRows([first, second], 'status', () => undefined)
  assert.deepEqual(
    rows.map((row) => (row.groupHeader ? `${row.name} (${row.count})` : row.id)),
    ['To do (1)', 'b', 'In progress (1)', 'c', 'Needs you (1)', 'a'],
  )
  assert.deepEqual(
    sidebarGroupRows([first, second], 'none', () => undefined).map((row) => row.id),
    ['a', 'b', 'c'],
  )
})
