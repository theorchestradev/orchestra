import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import {
  agents,
  themeNames,
  palette,
  terminalTheme,
  terminalFontFamily,
  systemMonospace,
  translucencyTokens,
  agentIcon,
  effectiveAppearance,
  destination,
  runLabel,
  startupDestination,
  sidebarItems,
  workspaceRows,
  workspaceSidebarOrder,
  workspaceSidebarRows,
  adjacentItem,
  dropIndex,
  activityLabel,
  statusSessions,
  statusSummary,
  visibleSidebarWorkspaces,
  arcScrollDelta,
} from '../src/shared/appearance.js'
import themes from '../src/shared/themes.json' with { type: 'json' }
// internal/appearance validates the colors and names in themes.json with the custom-theme rules.
// The sources the Store derives for a repository with a GitHub remote.
const gitHubSources = [
  { id: 'github:issues:r', provider: 'github', kind: 'workItems' },
  { id: 'github:pulls:r', provider: 'github', kind: 'reviews' },
]

test('session folders group visible rows and keyboard navigation follows their order', () => {
  const p = {
    id: 'w',
    isExpanded: true,
    hasScratchpad: true,
    scratchpadIndex: 1,
    folders: [
      { id: 'f', name: 'Research' },
      { id: 'empty', name: 'Empty' },
    ],
    sessions: [{ id: 'a', folderID: 'f' }, { id: 'b' }, { id: 'c', folderID: 'f' }, { id: 'd', folderID: 'missing' }],
  }
  assert.deepEqual(
    workspaceSidebarRows(p).map((r) => r.id),
    ['scratchpad', 'b', 'd', 'f', 'a', 'c', 'empty'],
  )
  assert.equal(adjacentItem([p], 'w', 'd', 1, true).destination, 'a')
  p.folders[0].collapsed = true
  assert.deepEqual(
    workspaceSidebarRows(p).map((r) => r.id),
    ['scratchpad', 'b', 'd', 'f', 'empty'],
  )
  assert.deepEqual(
    sidebarItems([p], 'w', true).map((r) => r.destination),
    ['scratchpad', 'b', 'd'],
  )
  p.folders = []
  assert.deepEqual(
    workspaceSidebarRows(p).map((r) => r.id),
    ['a', 'scratchpad', 'b', 'c', 'd'],
  )
})
test('saved sidebar order places views, folders and sessions, and new items keep their place', () => {
  const p = {
    id: 'w',
    isExpanded: true,
    hasScratchpad: true,
    scratchpadIndex: 0,
    sources: [
      { kind: 'workItems', id: 'issues' },
      { kind: 'reviews', id: 'prs' },
    ],
    folders: [{ id: 'f', name: 'Research' }],
    sessions: [{ id: 'a' }, { id: 'b', folderID: 'f' }, { id: 'c' }],
  }
  assert.deepEqual(
    workspaceSidebarRows(p).map((r) => r.id),
    ['github', 'reviews', 'scratchpad', 'a', 'c', 'f', 'b'],
  )
  p.sidebarOrder = ['f', 'a', 'reviews', 'scratchpad', 'github', 'gone']
  assert.deepEqual(
    workspaceSidebarRows(p).map((r) => r.id),
    ['f', 'b', 'a', 'c', 'reviews', 'scratchpad', 'github'],
  )
  assert.deepEqual(
    workspaceSidebarOrder(p).map((r) => r.id),
    ['f', 'a', 'c', 'reviews', 'scratchpad', 'github'],
  )
  assert.deepEqual(
    sidebarItems([p], 'w', true).map((r) => r.destination),
    ['b', 'a', 'c', 'reviews', 'scratchpad', 'github'],
  )
})
test('browser and open file rows share the sidebar order and keyboard navigation', () => {
  const p = {
    id: 'w',
    isExpanded: true,
    sessions: [{ id: 'session' }],
    folders: [{ id: 'folder' }],
    browsers: [{ id: 'browser' }],
    openedFiles: [{ id: 'first-file', after: null }, { id: 'pinned-file', after: 'browser' }, { id: 'new-file' }],
    sidebarOrder: ['browser', 'folder', 'session'],
  }
  assert.deepEqual(
    workspaceSidebarRows(p).map((row) => row.id),
    ['first-file', 'browser', 'pinned-file', 'folder', 'session', 'new-file'],
  )
  assert.equal(adjacentItem([p], 'w', 'browser', 1, true).destination, 'pinned-file')
  p.browsers = []
  assert.deepEqual(
    workspaceSidebarRows(p).map((row) => row.id),
    ['first-file', 'folder', 'session', 'pinned-file', 'new-file'],
  )
})
test('every built-in theme is named from themes.json and drives the terminal', () => {
  assert.deepEqual(
    themeNames.map((t) => t.name),
    Object.values(themes).map((t) => t.name),
  )
  for (const [id, name] of [
    ['system', 'System'],
    ['github', 'GitHub'],
    ['vs-code-plus', 'VS Code Plus'],
    ['og', 'OG'],
    ['dracula', 'Dracula'],
  ])
    assert.equal(themeNames.find((t) => t.id === id)?.name, name)
  for (const theme of themeNames)
    for (const mode of ['dark', 'light']) {
      const prefs = { theme: theme.id, appearance: mode }
      assert.equal(Object.keys(palette(prefs)).length, 8)
      assert.equal(terminalTheme(prefs).background, palette(prefs).canvas)
      assert.equal(terminalTheme(prefs).selectionBackground, palette(prefs).selection)
    }
})
test('original agent brand variants exist in both modes', () => {
  for (const { id: agent } of agents)
    for (const mode of ['dark', 'light'])
      assert.ok(fs.existsSync(new URL('../public' + agentIcon(agent, mode), import.meta.url)))
})
test('System mode shows the OS appearance and explicit modes keep their own', () => {
  assert.equal(effectiveAppearance('system', 'light'), 'light')
  assert.equal(effectiveAppearance('system', 'dark'), 'dark')
  assert.equal(effectiveAppearance('light', 'dark'), 'light')
  assert.equal(effectiveAppearance('dark', 'light'), 'dark')
  // Outside macOS, and without matchMedia in tests, System falls back to Dark.
  assert.equal(effectiveAppearance('system'), 'dark')
  assert.equal(effectiveAppearance(undefined, 'light'), 'dark')
})
test('workspace navigation preserves page priority and messaging labels', () => {
  assert.equal(destination({ showsScratchpad: true, showsGitHub: true, selectedSessionID: 'a' }), 'scratchpad')
  const sources = [
    { id: 'i', kind: 'workItems' },
    { id: 'p', kind: 'reviews' },
  ]
  assert.equal(destination({ sources, showsGitHub: true, selectedSessionID: 'a' }), 'github')
  assert.equal(destination({ sources, showsReviews: true, selectedSessionID: 'a' }), 'reviews')
  // A view whose sources are all hidden falls back to the session.
  const hidden = sources.map((s) => ({ ...s, hidden: true }))
  assert.equal(destination({ sources: hidden, showsGitHub: true, selectedSessionID: 'a' }), 'a')
  assert.equal(destination({ sources: hidden, showsReviews: true, selectedSessionID: 'a' }), 'a')
  assert.equal(destination({ selectedSessionID: 'a' }), 'a')
  assert.equal(destination({}), 'empty')
  assert.equal(destination({ showsBoard: true, selectedSessionID: 'a' }), 'board')
  assert.equal(runLabel('queued'), 'In inbox')
  assert.equal(runLabel('running'), 'Awaiting reply')
})

test('startup views never select or resume a restored agent', () => {
  const workspace = { sources: gitHubSources, selectedSessionID: 'restored-agent' }
  assert.equal(startupDestination(workspace, { startupView: 'last' }), null)
  assert.equal(startupDestination(workspace, { startupView: 'scratchpad' }), 'scratchpad')
  assert.equal(startupDestination(workspace, { startupView: 'github' }), 'github')
  assert.equal(startupDestination(workspace, { startupView: 'reviews' }), 'reviews')
  assert.equal(startupDestination({ ...workspace, sources: [] }, { startupView: 'reviews' }), null)
  assert.equal(startupDestination({ ...workspace, sources: [] }, { startupView: 'github' }), null)
  assert.equal(startupDestination(undefined, { startupView: 'scratchpad' }), null)
})

test('sidebar navigation follows visible order and wraps', () => {
  const workspaces = [
    {
      id: 'a',
      isExpanded: true,
      sources: gitHubSources,
      hasScratchpad: true,
      sessions: [{ id: 's1' }, { id: 's2' }],
    },
    { id: 'b', isExpanded: false, sources: gitHubSources, hasScratchpad: true, sessions: [{ id: 's3' }] },
    { id: 'c', isExpanded: true, repositories: [{}], hasScratchpad: false, sessions: [{ id: 's4' }] },
  ]
  assert.deepEqual(
    sidebarItems(workspaces).map((i) => i.workspace.id + ':' + i.destination),
    ['a:board', 'a:github', 'a:reviews', 'a:scratchpad', 'a:s1', 'a:s2', 'c:s4'],
  )
  assert.equal(adjacentItem(workspaces, 'a', 's2', 1).destination, 's4')
  assert.equal(adjacentItem(workspaces, 'c', 's4', 1).destination, 'board')
  assert.equal(adjacentItem(workspaces, 'a', 'github', -1).destination, 'board')
  assert.equal(adjacentItem(workspaces, 'a', 'github', 1).destination, 'reviews')
  assert.equal(adjacentItem(workspaces, 'a', 'board', -1).destination, 's4')
  assert.equal(adjacentItem(workspaces, 'a', 'scratchpad', -1).destination, 'reviews')
  assert.equal(adjacentItem(workspaces, 'a', 'empty', 1).destination, 'board')
  assert.equal(adjacentItem(workspaces, 'a', 'empty', -1).destination, 's4')
  assert.equal(adjacentItem([], 'a', 'empty', 1), null)
  assert.deepEqual(
    sidebarItems(workspaces, 'a', true).map((i) => i.destination),
    ['github', 'reviews', 'scratchpad', 's1', 's2', 's4'],
  )
  assert.equal(adjacentItem(workspaces, 'a', 'github', -1, true).destination, 's4')
})
test('the Scratchpad sits at its saved position among sessions, below Work Items and Reviews', () => {
  const p = {
    id: 'a',
    isExpanded: true,
    sources: gitHubSources,
    hasScratchpad: true,
    scratchpadIndex: 1,
    sessions: [{ id: 's1' }, { id: 's2' }],
  }
  assert.deepEqual(
    sidebarItems([p]).map((i) => i.destination),
    ['board', 'github', 'reviews', 's1', 'scratchpad', 's2'],
  )
  assert.equal(adjacentItem([p], 'a', 's1', 1).destination, 'scratchpad')
  assert.equal(adjacentItem([p], 'a', 'scratchpad', 1).destination, 's2')
  assert.deepEqual(
    workspaceRows({ ...p, scratchpadIndex: 9 }).map((r) => r.id),
    ['s1', 's2', 'scratchpad'],
  )
  assert.deepEqual(
    workspaceRows({ ...p, scratchpadIndex: undefined }).map((r) => r.id),
    ['scratchpad', 's1', 's2'],
  )
  assert.deepEqual(
    workspaceRows({ ...p, hasScratchpad: false }).map((r) => r.id),
    ['s1', 's2'],
  )
})
test('Arc Mode scopes the list and navigation to the active space without changing expansion', () => {
  const workspaces = [
    { id: 'a', isExpanded: false, hasScratchpad: true, sessions: [{ id: 's1' }] },
    { id: 'b', isExpanded: true, sessions: [] },
  ]
  assert.equal(visibleSidebarWorkspaces(workspaces, 'a', false), workspaces)
  const active = visibleSidebarWorkspaces(workspaces, 'a', true)
  assert.deepEqual(active, [workspaces[0]])
  const navigation = active.map((p) => ({ ...p, isExpanded: true }))
  assert.equal(adjacentItem(navigation, 'a', 's1', 1).destination, 'board')
  assert.equal(adjacentItem(navigation, 'a', 'scratchpad', -1).destination, 'board')
  assert.equal(workspaces[0].isExpanded, false)
  assert.deepEqual(visibleSidebarWorkspaces(workspaces, 'b', true), [workspaces[1]])
  assert.equal(adjacentItem([workspaces[1]], 'b', 'empty', 1).destination, 'board')
  assert.deepEqual(visibleSidebarWorkspaces(workspaces, 'missing', true), [workspaces[0]])
  assert.deepEqual(visibleSidebarWorkspaces([], 'missing', true), [])
})
test('status bar summarizes running sessions and inbox requests', () => {
  const workspaces = [
    {
      sessions: [
        { running: true, activity: 'working' },
        { running: true, activity: 'waiting' },
        { running: false, activity: 'waiting' },
      ],
    },
    { sessions: [{ running: true, activity: 'unknown' }] },
    {},
  ]
  const runs = [
    { status: 'queued' },
    { status: 'queued' },
    { status: 'needsAttention' },
    { status: 'running' },
    { status: 'completed' },
  ]
  assert.deepEqual(statusSummary(workspaces, runs), { running: 3, working: 1, waiting: 1, queued: 2, attention: 1 })
  assert.deepEqual(statusSummary(undefined, undefined), { running: 0, working: 0, waiting: 0, queued: 0, attention: 0 })
  const named = [
    {
      name: 'Orchestra',
      emoji: '🎻',
      sessions: [
        { name: 'Claude Code 1', running: true, activity: 'working' },
        { name: 'Codex 1', running: true, activity: 'waiting' },
        { name: 'Pi 1', running: false, activity: 'working' },
      ],
    },
    { name: 'Site', sessions: [{ name: 'Codex 2', running: true, activity: 'working' }] },
    { name: 'Idle', sessions: [] },
  ]
  assert.equal(
    statusSessions(named, 'Working sessions', (s) => s.running && s.activity === 'working'),
    'Working sessions\n🎻 Orchestra\n  Claude Code 1\nSite\n  Codex 2',
  )
  assert.equal(
    statusSessions(named, 'Running sessions', (s) => s.running),
    'Running sessions\n🎻 Orchestra\n  Claude Code 1\n  Codex 1\nSite\n  Codex 2',
  )
  assert.equal(activityLabel('waiting'), 'Waiting for input')
  assert.equal(activityLabel('working'), 'Agent working')
  assert.equal(activityLabel(''), 'Status unavailable')
})
test('drop positions map to final sidebar indices', () => {
  const ids = ['a', 'b', 'c', 'd']
  assert.equal(dropIndex(ids, 'a', 'c', false), 1)
  assert.equal(dropIndex(ids, 'a', 'c', true), 2)
  assert.equal(dropIndex(ids, 'd', 'a', false), 0)
  assert.equal(dropIndex(ids, 'd', 'b', true), 2)
  assert.equal(dropIndex(ids, 'b', 'c', false), -1)
  assert.equal(dropIndex(ids, 'b', 'a', true), -1)
  assert.equal(dropIndex(ids, 'b', 'b', true), -1)
  assert.equal(dropIndex(ids, 'x', 'b', true), -1)
})

test('Arc wheel routing preserves vertical scroll and pinch zoom', () => {
  const wheel = { deltaX: 12, deltaY: 2, deltaMode: 0 }
  assert.equal(arcScrollDelta(wheel, 280), 12)
  assert.equal(arcScrollDelta({ ...wheel, deltaX: -12 }, 280), -12)
  assert.equal(arcScrollDelta({ ...wheel, deltaY: 24 }, 280), 0)
  assert.equal(arcScrollDelta({ ...wheel, ctrlKey: true }, 280), 0)
  assert.equal(arcScrollDelta({ ...wheel, deltaX: 0, deltaY: 4, shiftKey: true }, 280), 4)
  assert.equal(arcScrollDelta({ ...wheel, deltaMode: 1 }, 280), 192)
  assert.equal(arcScrollDelta({ ...wheel, deltaX: 1, deltaY: 0, deltaMode: 2 }, 280), 280)
})

test('custom themes are listed after built-ins and fall back to System when removed', async () => {
  const { setCustomThemes, themeOptions, missingCustomTheme, themeSource } = await import('../src/shared/appearance.js')
  const { commandItems } = await import('../src/shared/commands.js')
  const custom = {
    id: 'custom:dracula',
    name: 'My Dracula',
    light: ['#FFFFFF', '#F0F0F0', '#FAFAFA', '#111111', '#555555', '#DDDDDD', '#AA00AA', '#EEDDEE'],
    dark: ['#101010', '#141414', '#181818', '#F0F0F0', '#A0A0A0', '#303030', '#BD93F9', '#44475A'],
  }
  try {
    setCustomThemes([custom])
    const options = themeOptions()
    assert.equal(options.length, 31)
    assert.deepEqual(options.at(-1), { id: 'custom:dracula', name: 'My Dracula', custom: true })
    // A custom folder named like a built-in theme never replaces it.
    assert.equal(palette({ theme: 'dracula', appearance: 'dark' }).canvas, themes.dracula.dark[0])
    assert.equal(palette({ theme: 'custom:dracula', appearance: 'dark' }).accent, '#BD93F9')
    assert.equal(palette({ theme: 'custom:dracula', appearance: 'light' }).text, '#111111')
    // Without `ansi`, the default terminal colors apply; canvas and text follow the theme.
    const terminal = terminalTheme({ theme: 'custom:dracula', appearance: 'dark' })
    assert.equal(terminal.background, '#101010')
    assert.equal(terminal.red, terminalTheme({ theme: 'system', appearance: 'dark' }).red)
    setCustomThemes([{ ...custom, ansi: Array.from({ length: 16 }, (_, i) => '#0000' + String(i).padStart(2, '0')) }])
    assert.equal(terminalTheme({ theme: 'custom:dracula', appearance: 'dark' }).red, '#000001')
    const themeCommand = commandItems({}).find((i) => i.id === 'theme')
    assert.equal(themeCommand.children.at(-1).detail, 'Custom')
    assert.equal(missingCustomTheme('custom:dracula'), false)
    // Duplicating copies the colors in use; a theme without `ansi` gets the default terminal colors.
    assert.equal(themeSource('custom:dracula').ansi.length, 16)
    assert.equal(themeSource('custom:dracula').name, 'My Dracula')
    assert.deepEqual(themeSource('og').light, themes.og.light)
    assert.equal(themeSource('og').ansi[1], terminalTheme({ theme: 'og', appearance: 'dark' }).red)
    assert.deepEqual(themeSource('ayu').ansi, themes.ayu.ansi)

    setCustomThemes(null)
    assert.equal(themeOptions().length, 30)
    assert.equal(missingCustomTheme('custom:dracula'), true)
    assert.equal(missingCustomTheme('dracula'), false)
    assert.deepEqual(
      palette({ theme: 'custom:dracula', appearance: 'dark' }),
      palette({ theme: 'system', appearance: 'dark' }),
    )
  } finally {
    setCustomThemes([])
  }
})
test('a translucent terminal keeps theme text and an opaque cursor accent', () => {
  for (const appearance of ['dark', 'light']) {
    const prefs = { theme: 'tokyo-night', appearance },
      opaque = terminalTheme(prefs),
      translucent = terminalTheme(prefs, true)
    assert.equal(translucent.background, '#00000000')
    assert.equal(translucent.cursorAccent, palette(prefs).canvas)
    assert.deepEqual({ ...translucent, background: opaque.background }, opaque)
  }
})
test('window opacity keeps the default look, the sidebar ratio and the configured range', () => {
  assert.deepEqual(translucencyTokens(78), { '--canvas-opacity': '78%', '--sidebar-opacity': '62%' })
  assert.deepEqual(translucencyTokens(undefined), translucencyTokens(78))
  assert.deepEqual(translucencyTokens(1), { '--canvas-opacity': '30%', '--sidebar-opacity': '24%' })
  assert.deepEqual(translucencyTokens(100), { '--canvas-opacity': '95%', '--sidebar-opacity': '76%' })
})

test('the terminal font puts the chosen family before System Monospace', () => {
  assert.equal(terminalFontFamily(''), systemMonospace)
  assert.equal(terminalFontFamily(undefined), systemMonospace)
  assert.equal(terminalFontFamily('JetBrains Mono'), `"JetBrains Mono", ${systemMonospace}`)
})
