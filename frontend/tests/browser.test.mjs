import test from 'node:test'
import assert from 'node:assert/strict'
import {
  browserEvent,
  browserHost,
  browserLabel,
  covered,
  frameOf,
  noticeText,
  overlaps,
  sameFrame,
} from '../src/shared/browser.js'
import { destination } from '../src/shared/appearance.js'
import { commandItems, destinations } from '../src/shared/commands.js'

test('Browser views are named after their page, then host', () => {
  assert.equal(browserLabel({ url: '' }), 'New Browser')
  assert.equal(browserLabel({ url: 'http://localhost:5173/app' }), 'localhost:5173')
  assert.equal(browserLabel({ url: 'file:///tmp/report%20%231.html' }), 'report #1.html')
  assert.equal(browserLabel({ url: 'http://localhost:5173', title: 'Saved' }), 'Saved')
  assert.equal(browserLabel({ title: 'Saved' }, { title: 'Live', url: 'https://example.com' }), 'Live')
  assert.equal(browserHost('not a url'), '')
})

test('native views hide only under overlays that overlap them', () => {
  const frame = { left: 200, top: 50, right: 800, bottom: 600, width: 600, height: 550 }
  const at = (left, top, width, height) => ({
    getBoundingClientRect: () => ({ left, top, width, height, right: left + width, bottom: top + height }),
  })
  assert.equal(covered(frame, [at(0, 100, 180, 200)]), false, 'a sidebar menu beside the page')
  assert.equal(covered(frame, [at(150, 100, 200, 200)]), true, 'a menu over the page')
  assert.equal(covered(frame, [at(0, 0, 1000, 800)]), true, 'a modal backdrop')
  assert.equal(covered(frame, [at(300, 300, 0, 0)]), false, 'hidden elements')
  assert.equal(overlaps(frame, { ...frame, width: 0 }), false)
})

test('frames round to whole pixels and compare by value', () => {
  const a = frameOf({ left: 10.4, top: 20.6, width: 300.2, height: -1 })
  assert.deepEqual(a, { x: 10, y: 21, width: 300, height: 0 })
  assert.ok(sameFrame(a, { ...a }))
  assert.ok(!sameFrame(a, { ...a, x: 11 }))
  assert.ok(!sameFrame(null, a))
})

test('events track navigation, failures and unsupported addresses', () => {
  const states = {}
  const base = { id: 'b', title: '', canGoBack: false, canGoForward: false, progress: 0 }
  browserEvent(states, { ...base, kind: 'state', url: 'http://localhost:3000', loading: true })
  browserEvent(states, {
    ...base,
    kind: 'error',
    url: 'http://localhost:3000',
    message: 'Could not connect',
    loading: false,
  })
  assert.deepEqual(states.b.error, { message: 'Could not connect', url: 'http://localhost:3000' })
  // Retrying starts a new load, which clears the failure.
  browserEvent(states, { ...base, kind: 'state', url: 'http://localhost:3000', loading: true })
  assert.equal(states.b.error, null)
  browserEvent(states, {
    ...base,
    kind: 'state',
    url: 'http://localhost:3000/',
    title: 'App',
    loading: false,
    canGoBack: true,
  })
  browserEvent(states, { ...base, kind: 'unsupported', url: 'mailto:a@example.com', loading: false })
  assert.equal(states.b.url, 'http://localhost:3000/', 'the address stays on the shown page')
  assert.deepEqual(states.b.notice, { kind: 'unsupported', url: 'mailto:a@example.com' })
  assert.match(noticeText(states.b.notice), /http and https/)
  assert.match(noticeText({ kind: 'download', url: 'x' }), /download/)
  const before = states.b
  browserEvent(states, { ...base, kind: 'popup', url: 'https://example.com' })
  assert.equal(states.b, before, 'popups do not change the view')
})

test('selected Browser views are the workspace destination', () => {
  assert.equal(destination({ selectedBrowserID: 'b1', selectedSessionID: 's1' }), 'b1')
  assert.equal(destination({ showsBoard: true, selectedBrowserID: 'b1' }), 'board')
  assert.equal(destination({ selectedSessionID: 's1' }), 's1')
})

test('the command bar creates and finds Browser views', () => {
  const p = {
    id: 'p1',
    name: 'Orchestra',
    sessions: [],
    browsers: [{ id: 'b1', url: 'http://localhost:5173', title: 'Vite App' }],
  }
  assert.ok(commandItems({ workspaces: [p], workspace: p }).some((i) => i.id === 'browser' && i.name === 'New Browser'))
  assert.ok(!commandItems({ workspaces: [p] }).some((i) => i.id === 'browser'))
  const item = destinations([p]).find((i) => i.destination === 'b1')
  assert.equal(item.name, 'Vite App')
  assert.equal(item.detail, 'localhost:5173 · Orchestra')
})
