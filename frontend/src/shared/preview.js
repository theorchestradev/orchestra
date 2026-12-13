// Explicit visual fixtures. This module cannot start processes or access native user state.
import { emitPreview } from './api'
import { agents, workspaceRows } from './appearance'
import { profileAgents } from './profiles'
import { supportsChat } from './chat'
const id = () => crypto.randomUUID()
const workspaceID = id(),
  appID = id(),
  siteID = id(),
  sessionID = id(),
  peerID = id(),
  workID = id(),
  sideID = id()
// Illustrative sign-ins by profile ID ("" is Default); the preview never runs a CLI.
const signedIn = { '': ['codex', 'claude'], [workID]: ['claude'] }
// Profiles with the Orchestra Skill installed for Claude Code in this preview.
const skilled = new Set(['', workID])
const previewUpdate = {
  current: '0.1.0',
  supported: true,
  installable: true,
  checkedAt: new Date().toISOString(),
  available: {
    version: '0.2.0',
    name: 'Orchestra 0.2.0',
    url: 'https://github.com/theorchestradev/orchestra/releases',
    prerelease: false,
    notes:
      "## What's Changed\n\n" +
      Array.from(
        { length: 12 },
        (_, i) =>
          `* Example change ${i + 1} with a long description that wraps across lines in the release notes by @example in #${60 + i}`,
      ).join('\n'),
  },
}
let state = {
  version: 1,
  selectedWorkspaceID: workspaceID,
  preferences: {
    appearance: 'dark',
    theme: 'system',
    roundedViewport: false,
    fullWidthPages: false,
    terminalFontFamily: '',
    terminalFontSize: 14,
    terminalFontSmoothing: true,
    terminalPaddingX: 12,
    terminalPaddingY: 8,
    sidebarWidth: 280,
    diffPaneWidth: 440,
    deckSplit: 0.4,
    deckRailWidth: 168,
    diffPaneOpen: false,
    arcMode: false,
    sidebarGroupBy: '',
    hideSearch: false,
    hideAutomations: false,
    hideBoard: false,
    hideBot: false,
    defaultAgent: 'claude',
    startupView: 'last',
    confirmQuit: true,
    confirmSessionClose: true,
    gitHubRefreshInterval: 0,
    deliverRequests: false,
    agentsStartSessions: false,
    translucent: false,
    windowOpacity: 78,
    updateChecksOff: false,
    hideOpenInButton: false,
    showChatTools: false,
    hideUsageStatus: false,
    usageDetailed: false,
    keepLocalMainUpdated: false,
    branchNaming: {},
    keepSessionsRunning: false,
    manualErrorDismiss: false,
    keepAwake: false,
    betaUpdates: false,
  },
  workspaces: [
    {
      id: workspaceID,
      name: 'Orchestra',
      repositories: [
        { id: appID, name: 'app', directory: '/tmp/orchestra-visual-fixture', gitHub: 'example/orchestra' },
        { id: siteID, name: 'site', directory: '/tmp/orchestra-visual-site', gitHub: 'example/site' },
      ],
      linearSources: [
        {
          id: 'linear-preview',
          name: 'Engineering / Desktop',
          teamID: 'engineering',
          projectID: 'desktop',
          repositoryID: appID,
        },
      ],
      lastRepositoryID: appID,
      isExpanded: true,
      hasScratchpad: true,
      scratchpadText: '',
      scratchpadRevision: 0,
      showsScratchpad: true,
      showsGitHub: false,
      selectedSessionID: sessionID,
      profileID: workID,
      sessions: [
        {
          id: sessionID,
          name: 'Claude Code 1',
          agent: 'claude',
          agentSessionID: sessionID,
          hasLaunched: true,
          worktreeBranch: 'orchestra/claude-code-1',
          worktreeDirectory: '/tmp/orchestra-preview-worktrees/claude-code-1',
          restored: true,
          running: false,
          activity: 'waiting',
          profileID: workID,
          repositoryID: appID,
        },
        {
          id: peerID,
          name: 'Codex 1',
          agent: 'codex',
          hasLaunched: true,
          restored: true,
          running: false,
          activity: 'working',
          profileID: sideID,
          repositoryID: siteID,
        },
      ],
    },
  ],
  profiles: [
    {
      id: workID,
      name: 'Work',
      emoji: '💼',
      folders: {
        claude: '~/.orchestra/profiles/work/claude',
        codex: '~/.orchestra/profiles/work/codex',
      },
    },
    {
      id: sideID,
      name: 'Side Projects and Open Source Contributions Account',
      folders: {
        claude: '~/.orchestra/profiles/side-projects-and-open-source-contribut/claude',
        codex: '~/.orchestra/profiles/side-projects-and-open-source-contribut/codex',
      },
    },
  ],
  runs: [],
}
// Mirrors workspaceSources in internal/core/workitems.go.
const sourcesOf = (p) =>
  [
    ...p.repositories
      .filter((r) => r.gitHub)
      .flatMap((r) =>
        [
          ['issues', 'workItems'],
          ['pulls', 'reviews'],
        ].map(([key, kind]) => ({
          id: `github:${key}:${r.id}`,
          provider: 'github',
          kind,
          name: r.gitHub,
          url: 'https://github.com/' + r.gitHub,
          repositoryID: r.id,
        })),
      ),
    ...(p.linearSources || []).map((s) => ({
      id: s.id,
      provider: 'linear',
      kind: 'workItems',
      name: s.name,
      url: 'https://linear.app',
      repositoryID: s.repositoryID,
    })),
    ...(p.jiraSources || []).map((s) => ({
      id: s.id,
      provider: 'jira',
      kind: 'workItems',
      name: s.name,
      url: 'https://' + s.site,
      repositoryID: s.repositoryID,
    })),
  ].map((s) => ({ ...s, hidden: (p.hiddenSources || []).includes(s.id) }))
const clone = () => {
    const copy = structuredClone(state)
    for (const p of copy.workspaces) p.sources = sourcesOf(p)
    return copy
  },
  changed = () => {
    emitPreview('state', clone())
    return clone()
  },
  workspace = (id) => state.workspaces.find((p) => p.id === id),
  // An empty repository ID names the workspace's only repository, or for new sessions the last one used.
  repository = (pid, rid, fallback) => {
    const repos = workspace(pid).repositories
    return (
      repos.find((r) => r.id === rid) ||
      (!rid &&
        (repos.length === 1 || fallback) &&
        (repos.find((r) => r.id === workspace(pid).lastRepositoryID) || repos[0]))
    )
  },
  session = (id) => state.workspaces.flatMap((p) => p.sessions).find((s) => s.id === id),
  sourceFor = (pid, sid) => sourcesOf(workspace(pid)).find((s) => s.id === sid)
const item = {
  number: 42,
  title: 'Preserve terminal sessions when switching workspaces',
  state: 'open',
  html_url: 'https://github.com/example/orchestra/issues/42',
  updated_at: new Date().toISOString(),
  created_at: new Date().toISOString(),
  user: { login: 'contributor' },
  labels: [{ name: 'enhancement', color: '58a6ff' }],
  assignees: [],
}
const siteItems = [
  {
    ...structuredClone(item),
    number: 42,
    title: 'Mirror the Work Items view in the product preview',
    html_url: 'https://github.com/example/site/issues/42',
    assignees: [{ login: 'reviewer' }],
    labels: [{ name: 'a very long label name for compact window verification', color: 'e5c07b' }],
  },
  {
    ...structuredClone(item),
    number: 7,
    title: 'Document workspaces with several repositories',
    html_url: 'https://github.com/example/site/issues/7',
    updated_at: new Date(Date.now() - 86400000 * 3).toISOString(),
    labels: [],
  },
]
let previewFolders = -1
const repositoryItems = (rid) => (rid === siteID ? siteItems : githubItems)
const labels = [
  { name: 'enhancement', color: '58a6ff' },
  { name: 'bug', color: 'e45656' },
  { name: 'needs-triage', color: 'd4c5f9' },
  { name: 'a very long label name for compact window verification', color: 'e5c07b' },
]
const assignees = [{ login: 'contributor' }, { login: 'reviewer' }]
const githubItems = [
  item,
  { ...structuredClone(item), number: 44, title: 'Keep session processes alive across navigation', labels: [] },
  {
    ...structuredClone(item),
    number: 43,
    title: 'Update session activity indicators',
    pull_request: { html_url: 'https://github.com/example/orchestra/pull/43' },
    labels: [],
  },
]
// A fake Changes pane: every status, a long path, a binary file and a file too large to show.
const previewFiles = [
  {
    path: 'frontend/src/components/a-very-long-folder-name-for-compact-window-verification/SessionDiff.vue',
    status: 'A',
    additions: 4,
    deletions: 0,
    untracked: true,
    patch: '@@ -0,0 +1,4 @@\n+<script setup>\n+// Changes pane fixture\n+</script>\n+<template><aside /></template>\n',
  },
  {
    path: 'internal/core/session.go',
    status: 'M',
    additions: 3,
    deletions: 2,
    patch:
      '@@ -231,7 +231,8 @@ func (s *Store) StartSession(id string) {\n \tdirectory := p.Directory\n-\tif sess.WorktreeDirectory != "" {\n-\t\tdirectory = sess.WorktreeDirectory\n+\tif worktree := sess.WorktreeDirectory; worktree != "" {\n+\t\t// Missing worktrees never fall back to the repository folder.\n+\t\tdirectory = worktree\n \t}\n \treturn directory\n',
  },
  { path: 'docs/notes.md', oldPath: 'NOTES.md', status: 'R', additions: 0, deletions: 0 },
  { path: 'legacy.txt', status: 'D', additions: 0, deletions: 1, patch: '@@ -1 +0,0 @@\n-Remove me\n' },
  { path: 'frontend/public/preview.png', status: 'M', additions: 0, deletions: 0, binary: true },
  { path: 'package-lock.json', status: 'M', additions: 4200, deletions: 3100, truncated: true },
]
// Mirrors Store.moveRowLocked: index counts the Scratchpad among the workspace's sessions.
// A rough copy of internal/core/branchnaming.go, enough for the preview's Branch Naming.
const previewSlug = (text, max = 48) =>
  (text || '')
    .toLowerCase()
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '')
    .slice(0, max)
    .replace(/-$/, '')
const previewFormats = {
  'identifier-title': '{identifier}-{title}',
  username: '{username}/{identifier}-{title}',
  type: '{type}/{identifier}-{title}',
}
function previewBranch(naming = {}, name, agent, item) {
  const fallback = 'orchestra/' + (previewSlug(name) || agent)
  const template = naming.format === 'custom' ? naming.template || '' : previewFormats[naming.format]
  if (!template) return { branch: fallback }
  const values = {
    username: previewSlug(naming.username, 32),
    type: previewSlug(naming.type, 32),
    title: previewSlug(item ? item.title : name),
    identifier: item ? (item.number ? String(item.number) : previewSlug(item.identifier, 32)) : '',
  }
  const missing = (template.match(/\{(\w+)\}/g) || []).map((v) => v.slice(1, -1)).find((v) => !values[v])
  if (missing) return { branch: fallback, fallback: `No value fills {${missing}}.` }
  return { branch: template.replace(/\{(\w+)\}/g, (_, v) => values[v]) }
}
const previewFolder = (branch) => branch.replace(/^orchestra\//, '').replace(/[^A-Za-z0-9._-]/g, '-')
function moveRow(p, target, index) {
  const rows = workspaceRows(p),
    from = rows.findIndex((r) => r.id === target)
  rows.splice(Math.max(0, Math.min(index, rows.length - 1)), 0, ...rows.splice(from, 1))
  p.sessions = rows.filter((r) => !r.scratchpad)
  if (p.hasScratchpad) p.scratchpadIndex = rows.findIndex((r) => r.scratchpad)
  return changed()
}
let openRouterConnected = false
// Themes made with Duplicate as Custom Theme during this preview.
const previewThemes = []
const openRouterAccount = () =>
  openRouterConnected
    ? {
        configured: true,
        balance: 74.75,
        credits: 100.5,
        usage: 25.75,
        activityFrom: '2026-09-07',
        activityTo: '2026-10-06',
        models: [
          {
            model: 'anthropic/claude-sonnet-4.5',
            usage: 18.5,
            byok: 0,
            requests: 425,
            promptTokens: 1240500,
            completionTokens: 310200,
            reasoningTokens: 12000,
          },
          {
            model: 'openai/gpt-5.4',
            usage: 5.25,
            byok: 2.7,
            requests: 180,
            promptTokens: 620000,
            completionTokens: 98000,
            reasoningTokens: 15000,
          },
          {
            model: 'google/gemini-2.5-flash',
            usage: 0.000014,
            byok: 0,
            requests: 2,
            promptTokens: 120,
            completionTokens: 10,
            reasoningTokens: 0,
          },
        ],
        checkedAt: Math.floor(Date.now() / 1000),
      }
    : { configured: false }
const linearDisconnected = new Set()
// Jira starts disconnected, so the preview shows the connection form.
const jiraConnected = new Set()
const jiraAccount = {
  id: 'preview-jira',
  name: 'Preview Account',
  site: 'example.atlassian.net',
  email: 'me@example.com',
}
const jiraIssue = {
  id: '10042',
  identifier: 'DESK-42',
  title: 'Show Jira issues beside GitHub and Linear in Work Items',
  url: 'https://example.atlassian.net/browse/DESK-42',
  status: 'In Progress',
  description:
    "## Goal\n\nList the project's issues in Work Items and start a session from one.\n\n- Keep the issue key in the branch name\n- _[Attachment: open the issue in Jira to view it]_",
}
const jiraWorkItem = (source) => ({
  provider: 'jira',
  sourceID: source.id,
  repositoryID: source.repositoryID || '',
  id: jiraIssue.id,
  identifier: jiraIssue.identifier,
  title: jiraIssue.title,
  url: jiraIssue.url,
  state: 'open',
  status: jiraIssue.status,
  author: { id: 'sam', login: 'Sam' },
  assignees: [{ id: 'alex', login: 'Alex' }],
  labels: [{ name: 'desktop', color: '8b8d98' }],
  createdAt: new Date().toISOString(),
  updatedAt: new Date().toISOString(),
  can: { comments: true, chooseRepository: true },
})
const linearIssue = {
  id: 'linear-issue-preview',
  identifier: 'ENG-123',
  title: 'Keep linked work visible across repositories',
  description:
    '## Workspace sources\n\nBrowse Linear and GitHub together, then choose the repository where work runs.\n\n- Preserve the native workflow status\n- Keep the issue linked to every session',
  url: 'https://linear.app/example/issue/ENG-123',
  updatedAt: new Date().toISOString(),
  createdAt: new Date().toISOString(),
  state: { id: 'progress', name: 'In Progress', type: 'started' },
  assignee: { id: 'alex', name: 'Alex' },
  creator: { id: 'sam', name: 'Sam' },
  labels: { nodes: [{ id: 'feature', name: 'Feature', color: '#888888' }] },
  team: { id: 'engineering', name: 'Engineering' },
  project: { id: 'desktop', name: 'Desktop' },
}
const linearStates = [
  { id: 'backlog', name: 'Backlog', type: 'backlog' },
  { id: 'todo', name: 'Todo', type: 'unstarted' },
  { id: 'progress', name: 'In Progress', type: 'started' },
  { id: 'done', name: 'Done', type: 'completed' },
  { id: 'canceled', name: 'Canceled', type: 'canceled' },
]
const linearMembers = [
  { id: 'alex', name: 'Alex' },
  { id: 'sam', name: 'Sam' },
]
const linearLabels = [
  { id: 'feature', name: 'Feature', color: '#888888' },
  { id: 'bug', name: 'Bug', color: '#e45656' },
]
// Mirror the providers' normalization in internal/core.
const gitHubWorkItem = (i, source) => {
  const merged = Boolean(i.merged || i.pull_request?.merged_at),
    review = source.kind === 'reviews'
  return {
    provider: 'github',
    sourceID: source.id,
    repositoryID: source.repositoryID,
    id: `${source.repositoryID}#${i.number}`,
    number: i.number,
    identifier: '#' + i.number,
    title: i.title,
    url: i.pull_request?.html_url || i.html_url,
    state: i.state,
    stateReason: i.state_reason || '',
    status: merged ? 'Merged' : i.state === 'closed' ? 'Closed' : i.draft ? 'Draft' : 'Open',
    review,
    author: i.user,
    assignees: i.assignees || [],
    labels: i.labels || [],
    createdAt: i.created_at,
    updatedAt: i.updated_at,
    can: {
      editState: !merged,
      editAssignees: true,
      editLabels: true,
      editDescription: true,
      comments: true,
      checks: review,
    },
  }
}
const linearWorkItem = (issue, source) => ({
  provider: 'linear',
  sourceID: source.id,
  repositoryID: source.repositoryID || '',
  id: issue.id,
  identifier: issue.identifier,
  title: issue.title,
  url: issue.url,
  state: ['completed', 'canceled'].includes(issue.state.type) ? 'closed' : 'open',
  status: issue.state.name,
  author: issue.creator && { id: issue.creator.id, login: issue.creator.name },
  assignees: issue.assignee ? [{ id: issue.assignee.id, login: issue.assignee.name }] : [],
  labels: issue.labels.nodes.map(linearLabel),
  createdAt: issue.createdAt,
  updatedAt: issue.updatedAt,
  can: { editState: true, editAssignees: true, editLabels: true, chooseRepository: true },
})
const linearLabel = (label) => ({ id: label.id, name: label.name, color: label.color.replace(/^#/, '') })
const gitHubNumber = (id) => Number(id.split('#')[1])
// Mirrors gitHubReference in internal/core/github_items.go.
const gitHubReference = (repositoryID, number, url) => ({
  provider: 'github',
  id: `${repositoryID}#${number}`,
  url,
  identifier: '#' + number,
  number,
  review: true,
})
// The bot preview streams a canned reply; it never contacts a model.
const previewNow = Date.now()
const previewDay = (ago) => {
  const d = new Date(previewNow - ago * 86_400_000)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
const previewJournal = [
  {
    day: previewDay(0),
    entries: [
      {
        index: 0,
        time: '09:00',
        title: 'Scheduled task “Email check”',
        text: 'Two new emails. One is from the bank about raising the card limit; the other is a newsletter.',
      },
      { index: 1, time: '14:32', title: 'Note', text: 'User chose the TAP flight to Lisbon on Jan 12, window seat.' },
    ],
  },
  {
    day: previewDay(1),
    entries: [
      { index: 0, time: '09:00', title: 'Scheduled task “Email check”', text: 'Nothing to report.' },
      { index: 1, time: '18:10', title: 'Note', text: 'Set up a Python 3.12 environment with pandas on the computer.' },
    ],
  },
]
const botDefaultPrompt =
  "You are the user's personal assistant inside Orchestra, a desktop app for running coding agents. Answer clearly and concisely in the user's language. Use Markdown when it helps."
const bot = {
  name: 'Bot',
  color: '',
  prompt: '',
  queue: [],
  defaultPrompt: botDefaultPrompt,
  agent: 'claude',
  model: '',
  models: [
    { id: 'fable', name: 'Fable', efforts: [] },
    { id: 'opus', name: 'Opus', efforts: [] },
    { id: 'sonnet', name: 'Sonnet', efforts: [] },
    { id: 'haiku', name: 'Haiku', efforts: [] },
  ],
  paused: false,
  replying: '',
  unread: false,
  connectors: [],
  routines: [
    {
      id: 'preview1',
      title: 'Email check',
      prompt: 'Tell me about important new email.',
      every: 30,
      next: previewNow + 12 * 60_000,
    },
    {
      id: 'preview2',
      title: 'Stand-up reminder',
      prompt: 'Remind me about the stand-up.',
      next: previewNow + 3 * 3_600_000,
    },
  ],
  memory: [
    {
      id: 'm1',
      text: 'Works on Orchestra, a desktop app for coding agents.',
      source: 'bot',
      createdAt: previewNow - 9 * 86400e3,
      updatedAt: previewNow - 9 * 86400e3,
    },
    {
      id: 'm2',
      text: 'Prefers short replies in Brazilian Portuguese.',
      source: 'user',
      createdAt: previewNow - 5 * 86400e3,
      updatedAt: previewNow - 5 * 86400e3,
    },
    {
      id: 'm3',
      text: 'Reviews pull requests every morning before the stand-up at 10:00.',
      source: 'bot',
      createdAt: previewNow - 86400e3,
      updatedAt: previewNow - 86400e3,
    },
  ],
  computer: { status: 'running' },
  desktop: { status: 'off' },
  messages: [
    {
      id: id(),
      role: 'user',
      text: 'Which pull requests are waiting for my review?',
      createdAt: previewNow - 3 * 3600e3,
    },
    {
      id: id(),
      role: 'assistant',
      steps: [
        {
          command: 'gh pr list --search "review-requested:@me"',
          output: '#128\tSort Work Items by column\n#131\tRead Linear issue comments\n',
          exit: 0,
        },
        { command: 'apk add github-cli', output: 'ERROR: unable to select packages', exit: 1 },
      ],
      text: 'Two are waiting on you:\n\n- **#128 Sort Work Items by column**, opened yesterday.\n- **#131 Read Linear issue comments**, with checks passing.\n\nThe second one is small. [Open it on GitHub](https://github.com).',
      createdAt: previewNow - 3 * 3600e3 + 4000,
    },
    {
      id: 'preview-bot-3',
      role: 'user',
      text: 'Any news about Vue today?',
      createdAt: previewNow - 3600e3,
    },
    {
      id: 'preview-bot-4',
      role: 'assistant',
      text: [
        'Here are the main stories:',
        '',
        '```openui',
        'root = Stack([a, b, c], "grid")',
        'a = NewsCard("Vue 3.6 ships Vapor mode as stable", "Components can now compile without the virtual DOM for faster updates.", "Vue Blog", "https://blog.vuejs.org", null, "Nov 29", [Button("Summarize", Action([@ToAssistant("Summarize the Vapor mode story")])), Button("Open", Action([@OpenUrl("https://blog.vuejs.org")]))])',
        'b = NewsCard("Vite 7 released", "A new major with faster cold starts and Rolldown by default.", "Vite", "https://vite.dev/blog", null, "Nov 28")',
        'c = NewsCard("Nuxt 5 enters beta", "Built on Vue 3.6 with smaller server bundles.", "Nuxt", "https://nuxt.com/blog", null, "Nov 27")',
        '```',
        '',
        '```openui',
        'root = Stack([s1, s2, t, n], "list")',
        's1 = Stat("npm downloads this week", "6.2M", "+3.1%", "up")',
        's2 = Stat("Open issues", "412", "-12", "down")',
        't = Table(["Release", "Date"], [["Vue 3.6", "Nov 29"], ["Vite 7", "Nov 28"]])',
        'n = Callout("Vapor mode is opt-in per component.", "info")',
        '```',
        '',
        'Want me to open any of them on my computer?',
        '',
        '```openui',
        'root = Stack([trip, quick])',
        'trip = Form("trip", Button("Plan My Trip"), [city, days, pace, museums])',
        'city = FormControl("City", Input("city", "Lisbon", "text", {required: true}))',
        'days = FormControl("Days", Input("days", "3", "number", {required: true, min: 1}))',
        'pace = FormControl("Pace", Select("pace", [SelectItem("relaxed", "Relaxed"), SelectItem("packed", "Packed")]))',
        'museums = FormControl("Extras", Checkbox("museums", "Include museums"))',
        'quick = Buttons([Button("Yes"), Button("No"), Button("More details")])',
        '```',
      ].join('\n'),
      createdAt: previewNow - 3600e3 + 9000,
    },
  ],
}
const botPageSize = 40
const botState = () =>
  structuredClone({ ...bot, messages: bot.messages.slice(-botPageSize), messageCount: bot.messages.length })
const botChanged = () => {
  emitPreview('bot', botState())
  return botState()
}
// A simplified NormalizeBrowserURL from internal/core/browsers.go.
function previewAddress(input) {
  const value = String(input || '').trim()
  if (!value || /\s/.test(value)) throw 'Enter a web address, such as localhost:3000 or example.com.'
  if (/^https?:\/\//i.test(value)) return value
  if (/^[a-z][a-z0-9+.-]*:(?!\d)/i.test(value))
    throw 'Browser views open only http and https addresses. Open other addresses in an external app.'
  return (/^(localhost|127\.|\[::1\])/i.test(value) ? 'http://' : 'https://') + value
}

// Preview decks keep their slides here, so edits and reordering last until reload.
const previewDecks = new Map()
function previewDeck(deck) {
  const slide = (title, text) =>
    `<style>html,body{margin:0;width:1920px;height:1080px;overflow:hidden;font-family:system-ui;background:#14161c;color:#f4f1ea}main{padding:160px}h1{font-size:120px;margin:0}p{font-size:44px;color:#c9a46a}</style><main><h1>${title}</h1><p>${text}</p></main>`
  if (!previewDecks.has(deck))
    previewDecks.set(deck, [
      { name: '01-title.html', content: slide('Category Theory', 'Objects, arrows and composition') },
      { name: '02-agenda.html', content: slide('Agenda', 'Functors · Natural transformations · Monads') },
      { name: '03-functors.html', content: '' },
    ])
  return previewDecks.get(deck)
}
// Preview documents keep their Markdown here, so edits last until reload.
const previewDocs = new Map()
const previewDoc = (doc, name) => {
  if (!previewDocs.has(doc))
    previewDocs.set(
      doc,
      `# ${name}\n\nA short proposal for a plain text editor that opens, edits and saves UTF-8 files.\n\n## Goals\n\n- [x] Open and save files\n- [ ] Undo and redo\n- Fast startup on **large** files\n\n## Architecture\n\nThe buffer is a \`piece table\`, so edits never copy the whole file.\n\n\`\`\`go\ntype Piece struct {\n\tStart, Length int // offsets into a buffer\n\tAdded         bool\n}\n\`\`\`\n\n> Open question: do we need syntax highlighting in the first release?\n`,
    )
  return previewDocs.get(doc)
}
export const backend = {
  LinearAccount: (pid) => (!linearDisconnected.has(pid) ? { id: 'preview-account', name: 'Preview Account' } : {}),
  ConnectLinear: (pid) => {
    linearDisconnected.delete(pid)
    return { id: 'preview-account', name: 'Preview Account' }
  },
  DisconnectLinear: (pid) => {
    linearDisconnected.add(pid)
  },
  LinearChoices: (_pid, team) =>
    team ? [{ id: 'desktop', name: 'Desktop' }] : [{ id: 'engineering', name: 'Engineering' }],
  SaveLinearSource: (pid, source) => {
    const p = state.workspaces.find((p) => p.id === pid)
    p.linearSources ||= []
    const value = { ...source, id: source.id || id(), name: 'Engineering' + (source.projectID ? ' / Desktop' : '') }
    const index = p.linearSources.findIndex((s) => s.id === value.id)
    if (index < 0) p.linearSources.push(value)
    else p.linearSources[index] = value
    return changed()
  },
  RemoveLinearSource: (pid, source) => {
    const p = state.workspaces.find((p) => p.id === pid)
    p.linearSources = p.linearSources.filter((s) => s.id !== source)
    p.hiddenSources = (p.hiddenSources || []).filter((id) => id !== source)
    return changed()
  },
  JiraAccount: (pid) => (jiraConnected.has(pid) ? jiraAccount : {}),
  ConnectJira: (pid, site) => {
    if (!/^(https?:\/\/)?[a-z0-9-]+(\.atlassian\.net)?\/?$/i.test(site.trim()))
      throw Error('Enter your Jira Cloud site, such as example.atlassian.net.')
    jiraConnected.add(pid)
    return jiraAccount
  },
  DisconnectJira: (pid) => {
    jiraConnected.delete(pid)
  },
  JiraProjects: () => [
    { id: 'DESK', name: 'Desktop' },
    { id: 'WEB', name: 'A project with a very long name for narrow settings windows' },
  ],
  SaveJiraSource: (pid, source) => {
    if (/\border\s+by\b/i.test(source.jql))
      throw Error('Leave ORDER BY out of the JQL filter. Work Items sorts the issues itself.')
    const p = state.workspaces.find((p) => p.id === pid)
    p.jiraSources ||= []
    const project = backend.JiraProjects().find((project) => project.id === source.projectKey)
    const value = {
      ...source,
      id: source.id || 'jira:' + id(),
      site: jiraAccount.site,
      name: `${project.name} (${project.id})`,
    }
    const index = p.jiraSources.findIndex((s) => s.id === value.id)
    if (index < 0) p.jiraSources.push(value)
    else p.jiraSources[index] = value
    return changed()
  },
  RemoveJiraSource: (pid, source) => {
    const p = state.workspaces.find((p) => p.id === pid)
    p.jiraSources = p.jiraSources.filter((s) => s.id !== source)
    p.hiddenSources = (p.hiddenSources || []).filter((id) => id !== source)
    return changed()
  },
  Track: () => {},
  TelemetryStatus: () => ({ available: true, reason: '', debug: true }),
  SetTelemetryConsent: (enabled) => {
    state.preferences.telemetryEnabled = enabled
    state.preferences.telemetryChoiceMade = true
    return changed()
  },
  BotState: () => botState(),
  BotMessagesBefore: (id) => {
    const end = bot.messages.findIndex((message) => message.id === id)
    return end > 0 ? structuredClone(bot.messages.slice(Math.max(0, end - botPageSize), end)) : []
  },
  SendBotMessage: (text, images = []) => {
    if (bot.paused) throw Error('The bot is paused. Resume it to send messages.')
    if (bot.replying) {
      bot.queue.push({ id: id(), text, images: [...images], createdAt: Date.now() })
      return botChanged()
    }
    const reply = { id: id(), role: 'assistant', text: '', createdAt: Date.now() }
    bot.messages.push({ id: id(), role: 'user', text, images: [...images], createdAt: Date.now() }, reply)
    bot.replying = reply.id
    const words = 'This is a synthetic preview reply. The real bot streams its answer from the model you choose.'.split(
      ' ',
    )
    words.forEach((word, i) =>
      setTimeout(
        () => {
          if (bot.replying !== reply.id) return
          const delta = (i ? ' ' : '') + word
          reply.text += delta
          emitPreview('bot-delta', { id: reply.id, delta })
          if (i === words.length - 1) {
            bot.replying = ''
            bot.unread = true
            const next = bot.queue.shift()
            if (next) backend.SendBotMessage(next.text, next.images)
            botChanged()
          }
        },
        80 * (i + 1),
      ),
    )
    return botState()
  },
  SendBotMessageNow: (queued, text, images = []) => {
    const item = bot.queue.find((q) => q.id === queued)
    if (queued && !item) throw Error('This message was already sent.')
    bot.queue = bot.queue.filter((q) => q !== item)
    bot.replying = ''
    return item ? backend.SendBotMessage(item.text, item.images) : backend.SendBotMessage(text, images)
  },
  UpdateBotQueued: (queued, text) => {
    const item = bot.queue.find((q) => q.id === queued)
    if (!item) throw Error('This message was already sent.')
    item.text = text
    return botChanged()
  },
  RemoveBotQueued: (queued) => {
    bot.queue = queued ? bot.queue.filter((q) => q.id !== queued) : []
    return botChanged()
  },
  StopBotReply: () => {
    bot.replying = ''
    return botChanged()
  },
  SetBotPaused: (paused) => {
    bot.paused = paused
    bot.replying = ''
    return botChanged()
  },
  StartBotComputer: () => {
    bot.computer = { status: 'running' }
    return botChanged()
  },
  EraseBotComputer: () => {
    bot.computer = { status: 'off' }
    return botChanged()
  },
  StartBotDesktop: () => {
    bot.desktop = { status: 'running' }
    return botChanged()
  },
  // A synthetic desktop: an SVG stands in for the guest's screenshot.
  BotScreen: () =>
    bot.desktop.status === 'running'
      ? 'data:image/svg+xml,' +
        encodeURIComponent(
          '<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="800"><rect width="1280" height="800" fill="#2e3440"/><rect x="80" y="60" width="1120" height="680" rx="8" fill="#eceff4"/><rect x="80" y="60" width="1120" height="44" rx="8" fill="#d8dee9"/><text x="640" y="420" font-family="sans-serif" font-size="32" text-anchor="middle" fill="#2e3440">Synthetic desktop preview</text></svg>',
        )
      : '',
  BotScreenInput: () => {},
  StopBotComputer: () => {
    bot.desktop = { status: 'off' }
    bot.computer = { status: 'off' }
    return botChanged()
  },
  SetBotMascot: (mascot) => {
    bot.mascot = mascot
    return botChanged()
  },
  SetBotProfile: ({ name, color, prompt }) => {
    bot.name = name.trim().replace(/\s+/g, ' ') || 'Bot'
    bot.color = color.toLowerCase()
    bot.prompt = prompt.trim() === botDefaultPrompt ? '' : prompt.trim()
    return botChanged()
  },
  SetBotDebug: (debug) => {
    bot.debug = debug
    return botChanged()
  },
  SetBotAgent: (agent) => {
    bot.agent = agent
    bot.model = ''
    return botChanged()
  },
  SetBotModel: (model) => {
    bot.model = model
    return botChanged()
  },
  BotConnectors: () => [
    { name: 'claude.ai Gmail', status: 'connected' },
    { name: 'claude.ai Google Calendar', status: 'connected' },
    { name: 'claude.ai Slack', status: 'needs-auth' },
  ],
  SetBotConnectors: (names) => {
    bot.connectors = [...names].sort()
    return botChanged()
  },
  SetBotRoutinePaused: (id, paused) => {
    const routine = bot.routines.find((r) => r.id === id)
    if (routine) routine.paused = paused
    return botChanged()
  },
  SetBotMemory: (id, text) => {
    const memory = bot.memory.find((m) => m.id === id)
    if (memory) Object.assign(memory, { text, updatedAt: Date.now() })
    else
      bot.memory.push({
        id: id || String(Math.random()).slice(2, 10),
        text,
        source: 'user',
        createdAt: Date.now(),
        updatedAt: Date.now(),
      })
    return botChanged()
  },
  BotJournal: (before) => (before ? [] : structuredClone(previewJournal)),
  OpenBotJournalFolder: () => {},
  ForgetBotJournalEntry: (day, index) => {
    const d = previewJournal.find((d) => d.day === day)
    if (d) d.entries = d.entries.filter((e) => e.index !== index)
  },
  ForgetBotMemory: (id) => {
    bot.memory = bot.memory.filter((m) => m.id !== id)
    return botChanged()
  },
  UpdateBotRoutine: (id, title, prompt, every) => {
    const routine = bot.routines.find((r) => r.id === id)
    if (routine) Object.assign(routine, { title: title.trim() || prompt.trim(), prompt: prompt.trim(), every })
    return botChanged()
  },
  AnswerBotApproval: (id, allow) => {
    for (const m of bot.messages)
      for (const step of m.steps || [])
        if (step.approval === id)
          Object.assign(step, {
            approval: '',
            running: false,
            ...(allow ? { output: 'Allowed by you.' } : { error: 'Denied by you.' }),
          })
    botChanged()
  },
  CancelBotRoutine: (id) => {
    bot.routines = bot.routines.filter((r) => r.id !== id)
    return botChanged()
  },
  MarkBotRead: () => {
    bot.unread = false
    return botChanged()
  },
  ClearBot: () => {
    bot.unread = false
    bot.messages = []
    bot.replying = ''
    return botChanged()
  },
  OpenRouterUsage: () => openRouterAccount(),
  SetOpenRouterKey: (key) => {
    if (key !== 'orchestra-preview-management-key')
      throw Error('Use orchestra-preview-management-key in this synthetic preview.')
    openRouterConnected = true
    return openRouterAccount()
  },
  RemoveOpenRouterKey: () => {
    openRouterConnected = false
  },
  AgentUsage: (refresh, profileID = '') => {
    const checkedAt = Math.floor(Date.now() / 1000)
    if (profileID)
      return ['codex', 'claude'].map((agent) => ({
        agent,
        checkedAt,
        windows: signedIn[profileID]?.includes(agent)
          ? [{ label: 'Weekly', remaining: 41, resetsAt: checkedAt + 86400 }]
          : [],
        message: signedIn[profileID]?.includes(agent) ? '' : 'Log in to this profile to see subscription limits.',
      }))
    return [
      {
        agent: 'codex',
        checkedAt,
        windows: [{ label: 'Weekly', remaining: 97, resetsAt: checkedAt + 6 * 86400 + 10 * 3600 }],
        resetCredits: 2,
      },
      {
        agent: 'claude',
        checkedAt,
        windows: [
          { label: 'Session · 5h', remaining: 100 },
          { label: 'Weekly', remaining: 96, resetsAt: checkedAt + 2 * 86400 + 6 * 3600 },
          { label: 'Weekly · Fable', remaining: 100, resetsAt: checkedAt + 2 * 86400 + 6 * 3600 },
        ],
      },
    ]
  },
  ConfirmQuit: () => console.debug('Preview: quit confirmed.'),
  // Illustrative release with long notes for visual QA; the preview never contacts GitHub.
  UpdateStatus: () => previewUpdate,
  InstallUpdate: async (version, restart) => {
    emitPreview('update', { ...previewUpdate, preparing: true })
    await new Promise((r) => setTimeout(r, 1200))
    previewUpdate.staged = version
    if (restart) console.debug('Preview: the app would restart into', version)
    return previewUpdate
  },
  CancelUpdateInstall: () => {},
  CheckForUpdates: async () => {
    emitPreview('update', { ...previewUpdate, checking: true })
    await new Promise((r) => setTimeout(r, 600))
    return previewUpdate
  },
  SystemPalettes: () => null,
  // Illustrative apps with long names and no system icons, as on Linux.
  WorkspaceIcons: () => ({}),
  OpenInApps: () => [
    { id: 'vscode', name: 'VS Code', kind: 'editor' },
    { id: 'zed', name: 'Zed', kind: 'editor' },
    { id: 'intellij', name: 'IntelliJ IDEA Ultimate Edition With A Very Long Name', kind: 'editor' },
    { id: 'ghostty', name: 'Ghostty', kind: 'terminal' },
    { id: 'fork', name: 'Fork', kind: 'git' },
    { id: 'files', name: 'File Manager', kind: 'files' },
  ],
  OpenSessionIn: () => {},
  TerminalFonts: () => ['Courier New', 'JetBrains Mono', 'JetBrainsMono Nerd Font Mono Extra Condensed Light', 'Menlo'],
  // A browser cannot blur the desktop, so an illustrative wallpaper stands in for visual QA.
  WindowTranslucency: (on) => {
    document.body.style.background = on ? 'linear-gradient(135deg, #f5a524, #7c3aed 45%, #0ea5e9)' : ''
    return on
  },
  // Illustrative custom theme with a long name and one skipped folder for visual QA.
  CustomThemes: () => ({
    directory: '~/.orchestra/themes',
    themes: [
      ...previewThemes,
      {
        id: 'custom:harbor-lights',
        name: 'Harbor Lights at Dusk with an Unusually Long Theme Name',
        light: ['#F6F8F7', '#ECF1EF', '#FFFFFF', '#1D2B2A', '#5B6B69', '#D3DDDA', '#0F7B6C', '#D6ECE7'],
        dark: ['#0F1A1C', '#132124', '#1A2C30', '#DCE7E4', '#93A8A4', '#2A3F43', '#3CC7B0', '#1D3D3B'],
      },
    ],
    errors: ['broken-theme: "dark" needs 8 colors, found 6.'],
  }),
  DuplicateTheme: (name, light, dark, ansi) => {
    const theme = { id: 'custom:' + name.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '-'), name, light, dark, ansi }
    previewThemes.push(theme)
    return theme
  },
  RevealCustomTheme: (id) => console.debug('Preview: reveal ' + id),
  State: clone,
  // Folders named *no-git* are not Git repositories.
  ChooseFolder: () =>
    ['/tmp/orchestra-visual-docs', '/tmp/orchestra-visual-no-git-notes', '/tmp/orchestra-visual-fixture'][
      (previewFolders = (previewFolders + 1) % 3)
    ],
  CreateWorkspace: (name, directory, description = '') => {
    const p = {
      id: id(),
      name,
      description: description.trim(),
      repositories: [{ id: id(), name: directory.split('/').filter(Boolean).at(-1), directory }],
      isExpanded: true,
      sessions: [],
      hasScratchpad: false,
      scratchpadText: '',
      scratchpadRevision: 0,
    }
    state.workspaces.push(p)
    state.selectedWorkspaceID = p.id
    return changed()
  },
  Select: (pid, destination) => {
    state.selectedWorkspaceID = pid
    const p = workspace(pid)
    if (p.browsers?.some((b) => b.id === destination)) {
      Object.assign(p, { selectedBrowserID: destination, showsBoard: false, showsScratchpad: false })
      Object.assign(p, { showsGitHub: false, showsReviews: false, isExpanded: true })
      return changed()
    }
    if (destination !== 'workspace') p.selectedBrowserID = ''
    if (destination !== 'workspace') {
      p.showsBoard = destination === 'board'
      p.showsScratchpad = destination === 'scratchpad'
      p.showsGitHub = destination === 'github'
      p.showsReviews = destination === 'reviews'
      if (p.showsScratchpad) {
        p.hasScratchpad = true
        p.isExpanded = true
      } else if (!p.showsBoard && !p.showsGitHub && !p.showsReviews) p.selectedSessionID = destination
    }
    return changed()
  },
  AddRepository: (pid, directory) => {
    const p = workspace(pid),
      existing = p.repositories.find((r) => r.directory === directory)
    if (existing) return Promise.reject(`${directory} is already in this workspace as ${existing.name}.`)
    p.repositories.push({ id: id(), name: directory.split('/').filter(Boolean).at(-1), directory })
    return backend.DetectRepository(pid)
  },
  RemoveRepository: (pid, rid) => {
    const p = workspace(pid),
      repo = repository(pid, rid),
      count = p.sessions.filter((s) => s.repositoryID === rid).length
    if (p.repositories.length === 1)
      return Promise.reject(`A workspace needs at least one repository. Add another before removing ${repo.name}.`)
    if (count)
      return Promise.reject(
        `Close the ${count} ${count === 1 ? 'session' : 'sessions'} in ${repo.name} before removing it.`,
      )
    p.repositories = p.repositories.filter((r) => r.id !== rid)
    if (p.lastRepositoryID === rid) p.lastRepositoryID = ''
    return changed()
  },
  EditWorkspace: (pid, name, description, emoji = '') => {
    Object.assign(workspace(pid), { name: name.trim(), description: description.trim(), emoji: emoji.trim() })
    return changed()
  },
  Rename: (target, name) => {
    ;(workspace(target) || session(target)).name = name
    return changed()
  },
  CreateSessionFolder: (pid, name) => {
    const p = workspace(pid)
    p.isExpanded = true
    ;(p.folders ||= []).push({ id: id(), name: name.trim() })
    return changed()
  },
  RenameSessionFolder: (target, name) => {
    for (const p of state.workspaces) {
      const folder = p.folders?.find((item) => item.id === target)
      if (folder) folder.name = name.trim()
    }
    return changed()
  },
  ToggleSessionFolder: (target) => {
    for (const p of state.workspaces) {
      const folder = p.folders?.find((item) => item.id === target)
      if (folder) folder.collapsed = !folder.collapsed
    }
    return changed()
  },
  SetSessionFolder: (target, folderID) => {
    session(target).folderID = folderID
    for (const p of state.workspaces) {
      const folder = p.folders?.find((item) => item.id === folderID)
      if (folder) folder.collapsed = false
    }
    return changed()
  },
  DeleteSessionFolder: (target) => {
    for (const p of state.workspaces) {
      p.folders = p.folders?.filter((item) => item.id !== target)
      for (const session of p.sessions) if (session.folderID === target) session.folderID = ''
    }
    return changed()
  },
  RenameScratchpad: (pid, name) => {
    workspace(pid).scratchpadName = name.trim()
    return changed()
  },
  SetScratchpadMode: (pid, mode) => {
    workspace(pid).scratchpadMode = mode === 'read' ? 'read' : ''
    return changed()
  },
  // Browser views keep their entries here; the preview cannot embed pages.
  BrowserSupported: () => false,
  CreateBrowser: (pid, address) => {
    const p = workspace(pid),
      b = { id: id(), url: address ? previewAddress(address) : '' }
    p.browsers = [...(p.browsers || []), b]
    return backend.Select(pid, b.id)
  },
  CloseBrowser: (bid) => {
    const p = state.workspaces.find((p) => p.browsers?.some((b) => b.id === bid))
    const index = p.browsers.findIndex((b) => b.id === bid)
    p.browsers = p.browsers.filter((b) => b.id !== bid)
    if (p.selectedBrowserID === bid) p.selectedBrowserID = p.browsers[Math.min(index, p.browsers.length - 1)]?.id || ''
    return changed()
  },
  MoveBrowser: (bid, index) => {
    const p = state.workspaces.find((p) => p.browsers?.some((b) => b.id === bid))
    const b = p.browsers.find((b) => b.id === bid),
      rest = p.browsers.filter((x) => x !== b)
    rest.splice(Math.max(0, Math.min(index, rest.length)), 0, b)
    p.browsers = rest
    return changed()
  },
  BrowserNavigate: (bid, address) => {
    const url = previewAddress(address)
    const b = state.workspaces.flatMap((p) => p.browsers || []).find((b) => b.id === bid)
    b.url = url
    changed()
    return url
  },
  BrowserShow: () => {},
  BrowserHide: () => {},
  BrowserBack: () => {},
  BrowserForward: () => {},
  BrowserReload: () => {},
  BrowserStop: () => {},
  BrowserFocus: () => {},
  DeleteScratchpad: (pid) => {
    Object.assign(workspace(pid), {
      hasScratchpad: false,
      showsScratchpad: false,
      scratchpadName: '',
      scratchpadMode: '',
      scratchpadText: '',
      scratchpadRevision: 0,
      scratchpadIndex: 0,
    })
    return changed()
  },
  RemoveWorkspace: (pid) => {
    const p = workspace(pid),
      ids = new Set(p.sessions.map((s) => s.id))
    for (const run of state.runs)
      if (['queued', 'running'].includes(run.status) && (ids.has(run.fromSessionID) || ids.has(run.toSessionID)))
        run.status = 'interrupted'
    state.workspaces = state.workspaces.filter((p) => p.id !== pid)
    if (state.selectedWorkspaceID === pid) state.selectedWorkspaceID = state.workspaces[0]?.id || ''
    return changed()
  },
  MoveWorkspace: (pid, index) => {
    const from = state.workspaces.findIndex((p) => p.id === pid)
    state.workspaces.splice(
      Math.max(0, Math.min(index, state.workspaces.length - 1)),
      0,
      ...state.workspaces.splice(from, 1),
    )
    return changed()
  },
  MoveSession: (target, index) =>
    moveRow(
      state.workspaces.find((p) => p.sessions.some((s) => s.id === target)),
      target,
      index,
    ),
  SetSidebarOrder: (pid, ids) => {
    workspace(pid).sidebarOrder = [...new Set(ids)]
    return changed()
  },
  MoveScratchpad: (pid, index) => moveRow(workspace(pid), 'scratchpad', index),
  ToggleWorkspace: (pid) => {
    const p = workspace(pid)
    p.isExpanded = !p.isExpanded
    return changed()
  },
  SaveScratchpad: (pid, text) => {
    const p = workspace(pid)
    if (p.scratchpadText !== text) p.scratchpadRevision++
    p.scratchpadText = text
    return p.scratchpadRevision
  },
  SaveAutomation: (automation) => {
    state.automations ||= []
    const item = {
      ...structuredClone(automation),
      id: automation.id || crypto.randomUUID(),
      nextRun: new Date(Date.now() + (automation.interval ? automation.interval * 60000 : 86400000)).toISOString(),
    }
    const index = state.automations.findIndex((a) => a.id === item.id)
    if (index < 0) state.automations.push(item)
    else state.automations[index] = item
    return changed()
  },
  RunAutomation: (id) => {
    const item = state.automations?.find((a) => a.id === id)
    if (!item) throw Error('Automation unavailable.')
    item.lastRun = new Date().toISOString()
    item.lastError = ''
    item.runs ||= []
    item.runs.push({
      id: crypto.randomUUID(),
      startedAt: item.lastRun,
      trigger: 'manual',
      status: 'started',
      name: item.name,
      agent: item.agent,
      prompt: item.prompt,
    })
    return changed()
  },
  ClearAutomationHistory: (id) => {
    const item = state.automations?.find((a) => a.id === id)
    if (!item) throw Error('Automation unavailable.')
    item.runs = []
    return changed()
  },
  DeleteAutomation: (id) => {
    state.automations = (state.automations || []).filter((a) => a.id !== id)
    return changed()
  },
  SetPreferences: (preferences) => {
    state.preferences = structuredClone(preferences)
    return changed()
  },
  WorktreeBranches: () => ({ current: 'main', branches: ['orchestra/claude-code-1', 'release/1.4', 'origin/main'] }),
  CanCreateWorktree: (pid, rid) => {
    const repo = repository(pid, rid)
    return !/no-git/.test(repo.directory) || !!repo.gitInitialized
  },
  DetectRepository: (pid) => {
    for (const repo of workspace(pid).repositories)
      if (!repo.gitHub && !/no-git/.test(repo.directory))
        repo.gitHub = 'example/' + repo.name.toLowerCase().replace(/\W+/g, '-')
    return changed()
  },
  AgentSkillStatus: async () => {
    await new Promise((r) => setTimeout(r, 300))
    const found = ['codex', 'claude', 'pi']
    return {
      node: true,
      detected: true,
      agents: agents
        .filter((a) => a.id !== 'aider' && a.id !== 'omp')
        .map(({ id }) => ({
          id,
          installed: found.includes(id),
        })),
    }
  },
  AgentSkillCommand: (ids) => {
    const keys = { claude: 'claude-code', antigravity: 'antigravity-cli', vibe: 'mistral-vibe', muse: 'codex' }
    return (
      'npx --yes skills@1.7.2 add https://github.com/theorchestradev/orchestra --skill orchestra --global --yes' +
      [...new Set(ids.map((id) => keys[id] || id))].map((key) => ' --agent ' + key).join('')
    )
  },
  InstallAgentSkill: async (ids) => {
    await new Promise((r) => setTimeout(r, 800))
    return { exitCode: 0, output: 'Preview: the skills CLI is not run.\nSelected agents: ' + ids.join(', ') }
  },
  CreateProfile: (name, emoji) => {
    if (!name.trim()) throw Error('Enter a profile name.')
    const slug =
      name
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-|-$/g, '') || 'profile'
    state.profiles.push({
      id: id(),
      name: name.trim(),
      emoji,
      folders: {
        claude: `~/.orchestra/profiles/${slug}/claude`,
        codex: `~/.orchestra/profiles/${slug}/codex`,
      },
    })
    return changed()
  },
  EditProfile: (profileID, name, emoji) => {
    if (!name.trim()) throw Error('Enter a profile name.')
    Object.assign(
      state.profiles.find((p) => p.id === profileID),
      { name: name.trim(), emoji },
    )
    return changed()
  },
  RemoveProfile: (profileID) => {
    state.profiles = state.profiles.filter((p) => p.id !== profileID)
    for (const p of state.workspaces) if (p.profileID === profileID) p.profileID = ''
    return changed()
  },
  SetWorkspaceBranchNaming: (pid, naming) => {
    workspace(pid).branchNaming = naming || undefined
    return changed()
  },
  PreviewBranchNaming: (naming) => {
    if (naming.format === 'custom' && !/\{(identifier|title)\}/.test(naming.template || ''))
      return { error: 'Include {identifier} or {title} so each session gets its own branch.', examples: [] }
    const samples = [
      ['Linear issue ENG-123', 'ENG-123 Fix login error', { identifier: 'ENG-123', title: 'Fix login error' }],
      ['GitHub issue #42', '#42 Fix login error', { identifier: '#42', number: 42, title: 'Fix login error' }],
      ['Session without a work item', 'Claude Code 1', null],
    ]
    return {
      examples: samples.map(([label, name, item]) => {
        const { branch, fallback } = previewBranch(naming, name, 'claude', item)
        return { label, branch, folder: previewFolder(branch), fallback }
      }),
    }
  },
  NewSessionBranch: (pid, rid, agent, name, workItem, typed) => {
    const p = workspace(pid)
    const taken = new Set(p.sessions.map((s) => s.worktreeBranch))
    const sessionName =
      name ||
      `${agents.find((a) => a.id === agent)?.name || agent} ${p.sessions.filter((s) => s.agent === agent).length + 1}`
    let { branch, fallback } = typed.trim()
      ? { branch: typed.trim() }
      : previewBranch(p.branchNaming || state.preferences.branchNaming, sessionName, agent, workItem)
    if (typed.trim() && taken.has(branch))
      return { branch, error: `The branch ${branch} already exists. Choose another name.` }
    for (let n = 2, base = branch; taken.has(branch); n++) branch = `${base}-${n}`
    const folder = previewFolder(branch)
    return { branch, folder, directory: '/tmp/orchestra-preview-worktrees/' + folder, fallback }
  },
  SetWorkspaceAgent: (pid, agent) => {
    workspace(pid).defaultAgent = agent
    return changed()
  },
  ShowWorkspaceSource: (pid, source, shown) => {
    const p = workspace(pid)
    p.hiddenSources = (p.hiddenSources || []).filter((id) => id !== source).concat(shown ? [] : [source])
    return changed()
  },
  SetWorkspaceProfile: (pid, profileID) => {
    workspace(pid).profileID = profileID
    return changed()
  },
  ProfileLogins: async (profileID) => {
    await new Promise((r) => setTimeout(r, 400))
    const profile = state.profiles.find((p) => p.id === profileID)
    return profileAgents.map((agent) => ({
      agent,
      folder: profile?.folders?.[agent] || '',
      loggedIn: !!signedIn[profileID]?.includes(agent),
      // Codex skills are shared; Claude Code needs the skill in each profile.
      skill: agent === 'codex' || skilled.has(profileID),
    }))
  },
  InstallProfileSkill: async (profileID) => {
    await new Promise((r) => setTimeout(r, 800))
    skilled.add(profileID)
    return { exitCode: 0, output: 'Preview: the skills CLI is not run.' }
  },
  LogIn: (pid, profileID, agent) => {
    ;(signedIn[profileID] ||= []).push(agent)
    const name = { claude: 'Claude Code', codex: 'Codex' }[agent]
    const profile = state.profiles.find((p) => p.id === profileID)
    backend.CreateSession(
      pid,
      '',
      'terminal',
      `Log In · ${name} · ${profile?.name || 'Default'}`,
      '',
      false,
      null,
      '',
      '',
      profileID,
    )
    return changed()
  },
  AgentModels: async (agent) => {
    const levels = ['low', 'medium', 'high', 'xhigh', 'max']
    await new Promise((r) => setTimeout(r, 300))
    return (
      {
        claude: [
          { id: 'fable', name: 'Fable', efforts: levels },
          { id: 'opus', name: 'Opus', efforts: levels },
          { id: 'sonnet', name: 'Sonnet', efforts: levels },
          { id: 'haiku', name: 'Haiku', efforts: [] },
        ],
        codex: [
          { id: 'gpt-6.1-sol', name: 'GPT-6.1-Sol', efforts: [...levels, 'ultra'] },
          {
            id: 'gpt-6-astra-with-a-very-long-preview-model-name',
            name: 'GPT-6-Astra with a very long preview model name for layout checks',
            efforts: ['low', 'medium', 'high'],
          },
        ],
        opencode: [{ id: 'opencode/big-pickle', name: 'opencode/big-pickle', efforts: [] }],
        grok: [{ id: 'grok-4.7', name: 'grok-4.7', efforts: [] }],
        kilo: [{ id: 'kilo/kilo-auto/free', name: 'kilo/kilo-auto/free', efforts: [] }],
        muse: [
          { id: 'muse-spark-1.3', name: 'Muse Spark 1.3', efforts: ['minimal', 'low', 'medium', 'high', 'xhigh'] },
        ],
        omp: [
          {
            id: 'openrouter/~anthropic/claude-opus-latest',
            name: 'Claude Opus Latest',
            efforts: ['low', 'medium', 'high', 'xhigh', 'max'],
          },
        ],
        antigravity: [{ id: 'gemini-3.8-flash-high', name: 'Gemini 3.8 Flash (High)', efforts: [] }],
      }[agent] ||
      (agent === 'pi' ? Promise.reject('Could not list models. Check that Pi is installed and signed in.') : [])
    )
  },
  AgentLaunchOptions: async (agent) => ({
    models: await backend.AgentModels(agent),
    customModel: !['vibe', 'cline', 'amp'].includes(agent),
    efforts:
      agent === 'copilot'
        ? ['low', 'medium', 'high', 'xhigh', 'max']
        : agent === 'droid'
          ? ['off', 'none', 'low', 'medium', 'high', 'xhigh', 'max']
          : [],
  }),
  // Preview folders named *no-git* disable worktrees in New Session and offer Initialize Git.
  InitializeGitRepository: async (pid, rid) => {
    await new Promise((r) => setTimeout(r, 600))
    const repo = repository(pid, rid)
    if (repo.gitInitialized || !/no-git/.test(repo.directory))
      return Promise.reject('The folder is already in the Git repository at ' + repo.directory + '.')
    repo.gitInitialized = true
    return changed()
  },
  CreateSession: (
    pid,
    rid,
    agent,
    name,
    prompt,
    createWorktree,
    workItem,
    model,
    effort,
    profileID = '',
    branch = '',
    _base = '',
    interfaceMode = '',
  ) => {
    const repo = repository(pid, rid, true)
    if (createWorktree && agent !== 'terminal' && /no-git/.test(repo.directory))
      return Promise.reject(
        repo.gitInitialized
          ? 'Commit the repository before creating a worktree: git: fatal: Needed a single revision'
          : 'A worktree requires a Git repository: git: fatal: not a git repository (or any of the parent directories): .git',
      )
    const p = workspace(pid),
      sess = {
        id: id(),
        name:
          name
            .split(/\s+/)
            .filter(Boolean)
            .join(' ')
            .replace(/^(.{59}).{2,}$/su, (_, s) => s.trim() + '…') ||
          {
            claude: 'Claude Code',
            vibe: 'Mistral Vibe',
            antigravity: 'Antigravity CLI',
            grok: 'Grok Build',
            cline: 'Cline',
            omp: 'omp',
            kilo: 'Kilo',
            muse: 'Muse Code',
            opencode: 'OpenCode',
            pi: 'Pi',
            codex: 'Codex',
            terminal: 'Terminal',
          }[agent] +
            ' ' +
            (p.sessions.filter((s) => s.agent === agent).length + 1),
        agent,
        interfaceMode:
          interfaceMode || (supportsChat(agent) && state.preferences.chatAgents?.includes(agent) ? 'chat' : ''),
        activity: 'unknown',
        hasLaunched: false,
        initialPrompt: prompt,
        repositoryID: repo.id,
      }
    if (workItem && agent !== 'terminal') sess.workItem = { ...workItem, title: undefined }
    if (profileID) sess.profileID = profileID
    if (model) sess.model = model
    if (effort) sess.effort = effort
    if (createWorktree) {
      const taken = new Set(p.sessions.map((s) => s.worktreeBranch))
      if (taken.has(branch.trim()))
        return Promise.reject(`The branch ${branch.trim()} already exists. Choose another name.`)
      const generated = previewBranch(
        p.branchNaming || state.preferences.branchNaming,
        sess.name,
        agent,
        workItem,
      ).branch
      let candidate = generated
      for (let n = 2; taken.has(candidate); n++) candidate = `${generated}-${n}`
      sess.worktreeBranch = branch.trim() || candidate
      sess.worktreeDirectory = '/tmp/orchestra-preview-worktrees/' + previewFolder(sess.worktreeBranch)
    }
    p.sessions.push(sess)
    p.lastRepositoryID = repo.id
    p.selectedSessionID = sess.id
    p.showsBoard = p.showsScratchpad = p.showsGitHub = p.showsReviews = false
    p.isExpanded = true
    state.selectedWorkspaceID = pid
    const result = changed()
    // The preview's local main is always a few commits behind origin.
    if (
      createWorktree &&
      agent !== 'terminal' &&
      !state.preferences.keepLocalMainUpdated &&
      !p.localMainNoticeDismissed
    )
      setTimeout(() =>
        emitPreview('local-main-behind', { workspaceID: pid, repositoryID: repo.id, branch: 'main', behind: 4 }),
      )
    return result
  },
  KeepLocalMainUpToDate: () => {
    state.preferences.keepLocalMainUpdated = true
    return changed()
  },
  DismissLocalMainNotice: (pid) => {
    workspace(pid).localMainNoticeDismissed = true
    return changed()
  },
  StartSession: (target) => {
    const s = session(target)
    s.running = true
    s.restored = false
    s.hasLaunched = true
    s.agentSessionID ||= id()
    s.exitMessage = ''
    s.activity = 'waiting'
    changed()
    const text = 'Visual preview — no agent process is running.\r\n'
    const bytes = new TextEncoder().encode(text)
    return { id: target, start: 0, end: bytes.length, data: btoa(String.fromCharCode(...bytes)) }
  },
  SetSessionModel: (target, model, effort) => {
    Object.assign(session(target), { model, effort })
    return changed()
  },
  ChooseFiles: () => ['/tmp/orchestra-visual-fixture/README.md', '/tmp/orchestra-visual-fixture/screenshot.png'],
  ChooseBotImages: () => ['/tmp/orchestra-visual-fixture/screenshot.png'],
  SaveBotImage: () => '/tmp/orchestra-visual-fixture/pasted.png',
  // A small striped square stands in for every attached image.
  AttachmentPreview: () =>
    'data:image/svg+xml,' +
    encodeURIComponent(
      '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#6b8fd6"/><path d="M0 64 64 0" stroke="#fff" stroke-width="8"/></svg>',
    ),
  OpenAttachment: () => {},
  SetSessionMode: (target, mode) => {
    const s = session(target)
    s.interfaceMode = mode
    return changed()
  },
  StopSession: (target) => {
    const s = session(target)
    s.running = false
    s.activity = 'ended'
    s.exitMessage = 'Session stopped.'
    return changed()
  },
  ChatSnapshot: (target) => ({
    id: target,
    revision: 0,
    busy: false,
    ready: false,
    messages: [
      { id: 'preview-agent', role: 'diagnostic', text: 'Visual preview. Agent processes run in the Orchestra app.' },
    ],
  }),
  SetChatDraft: () => {},
  WriteDeckSlide: (target, name, content) => {
    previewDeck(session(target).deck).find((slide) => slide.name === name).content = content
  },
  ReorderDeck: (target, names) => {
    const deck = session(target).deck,
      slides = previewDeck(deck)
    const ordered = names.map((name, i) => ({
      ...slides.find((slide) => slide.name === name),
      name: String(i + 1).padStart(2, '0') + '-' + name.replace(/^\d+[-_ ]?/, ''),
    }))
    previewDecks.set(deck, ordered)
    return ordered.map((slide) => slide.name)
  },
  ExportDocPDF: async (target) => {
    await new Promise((r) => setTimeout(r, 800))
    return '/tmp/' + session(target).doc.split('/').pop().replace(/\.md$/, '.pdf')
  },
  ExportDoc: async (target) => {
    await new Promise((r) => setTimeout(r, 300))
    return '/tmp/' + session(target).doc.split('/').pop()
  },
  OpenExportedFile: (path, reveal) => console.debug('Preview: open export', path, reveal),
  ExportDeckPPTX: async (target) => {
    await new Promise((r) => setTimeout(r, 800))
    return '/tmp/' + session(target).name + '.pptx'
  },
  ExportDeckPDF: async (target) => {
    await new Promise((r) => setTimeout(r, 800))
    return '/tmp/' + session(target).name + '.pdf'
  },
  // A preview deck starts with two sample slides and a third that is being written.
  CreateDeck: async (pid, rid, agent, name, profileID) => {
    if (!name.trim()) return Promise.reject('Name the deck.')
    await backend.CreateSession(pid, rid, agent, name, '', false, null, '', '', profileID)
    const p = workspace(pid)
    p.sessions.find((s) => s.id === p.selectedSessionID).deck =
      'orchestra-outputs/decks/' +
      (name
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-|-$/g, '') || 'deck')
    return changed()
  },
  // A preview document starts with a short sample the agent appears to have written.
  CreateDoc: async (pid, rid, agent, name, profileID) => {
    if (!name.trim()) return Promise.reject('Name the document.')
    await backend.CreateSession(pid, rid, agent, name, '', false, null, '', '', profileID)
    const p = workspace(pid)
    p.sessions.find((s) => s.id === p.selectedSessionID).doc =
      'orchestra-outputs/docs/' +
      (name
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-|-$/g, '') || 'document') +
      '.md'
    return changed()
  },
  WriteDoc: (target, content, previous) => {
    const sess = session(target)
    if (previewDoc(sess.doc, sess.name) !== previous)
      return Promise.reject('The document changed while you were editing. Your last change was not saved.')
    previewDocs.set(sess.doc, content)
  },
  SessionFiles: (target, path) => {
    const sess = session(target)
    if (sess.doc && path === sess.doc)
      return { directory: false, entries: [], content: previewDoc(sess.doc, sess.name) }
    const deck = session(target).deck
    if (deck && path === deck)
      return {
        directory: true,
        entries: previewDeck(deck).map((slide) => ({ name: slide.name, path: deck + '/' + slide.name })),
      }
    if (deck && path.startsWith(deck + '/'))
      return {
        directory: false,
        entries: [],
        content: previewDeck(deck).find((slide) => deck + '/' + slide.name === path)?.content || '',
      }
    const tree = {
      '': [
        { name: 'frontend', path: 'frontend', directory: true },
        { name: 'README.md', path: 'README.md', directory: false },
      ],
      frontend: [{ name: 'src', path: 'frontend/src', directory: true }],
      'frontend/src': [{ name: 'App.vue', path: 'frontend/src/App.vue', directory: false }],
    }
    return tree[path]
      ? { directory: true, entries: tree[path] }
      : {
          directory: false,
          entries: [],
          content: path.endsWith('.md')
            ? [
                '# Orchestra',
                '',
                'Your workspace for coding agents. See the [website](https://theorchestra.dev) or [notes](docs/notes.md).',
                '',
                '## Plan',
                '',
                '- [x] Render Markdown files in the file view',
                '- [ ] Verify light, dark and custom themes',
                '',
                '> Previews are read-only and never run commands.',
                '',
                '| Step | Owner | Status |',
                '| --- | --- | --- |',
                '| Preview toggle | `FileView.vue` | Done |',
                '| Narrow windows with a very long table cell that should scroll horizontally | Agent | Pending |',
                '',
                '```go',
                'func readSessionFiles(root, relative string) (SessionFiles, error) { return SessionFiles{}, fmt.Errorf("a very long line of code that should scroll") }',
                '```',
                '',
              ].join('\n')
            : '<template>\n  <main>Orchestra</main>\n</template>\n',
        }
  },
  SessionBranch: (target) => session(target).worktreeBranch || 'main',
  SessionComparison: (target, sinceStart) => ({
    ...backend.SessionDiff(target),
    reference: sinceStart ? '' : 'origin/main',
  }),
  SessionDiff: (target) => {
    const s = session(target)
    if (s.agent === 'terminal')
      return {
        files: [],
        message: 'Terminal sessions don’t track changes. Agent sessions show what they changed here.',
      }
    const files = s.worktreeDirectory ? previewFiles : previewFiles.slice(1, 2)
    return {
      scope: s.worktreeDirectory ? 'worktree' : 'folder',
      directory:
        s.worktreeDirectory ||
        state.workspaces.flatMap((p) => p.repositories).find((r) => r.id === s.repositoryID)?.directory,
      base: s.worktreeDirectory ? '3f9c2a1b7d4e5f60718293a4b5c6d7e8f9012345' : 'HEAD',
      files: structuredClone(files),
      additions: files.reduce((n, f) => n + f.additions, 0),
      deletions: files.reduce((n, f) => n + f.deletions, 0),
      truncated: files.some((f) => f.truncated),
    }
  },
  SessionPullRequest: (target, activity) => {
    const s = session(target)
    const branch = s.worktreeBranch || 'main'
    if (!s.worktreeDirectory)
      return {
        checks: [],
        branch,
        message: `No pull request for ${branch} yet. Push the branch and open one to see its checks here.`,
      }
    const ci = (name, workflow, status, duration, jobID) => ({
      name,
      workflow,
      status,
      duration,
      jobID,
      url: 'https://github.com/example/orchestra/actions/runs/1/job/' + jobID,
    })
    return {
      branch,
      repository: 'example/orchestra',
      number: 43,
      url: 'https://github.com/example/orchestra/pull/43',
      title: 'Show pull request checks next to each session with a deliberately long title for narrow panes',
      state: 'open',
      conflicts: true,
      baseBranch: 'release/2026-10-a-very-long-base-branch-name',
      reference: gitHubReference(s.repositoryID, 43, 'https://github.com/example/orchestra/pull/43'),
      checks: [
        ci('changes', 'CI', 'success', '11s', 1),
        ci('server-tests (ubuntu-latest)', 'CI', 'failure', '7m 15s', 2),
        ci('build', 'Docker', 'pending', '2m 4s', 3),
        ci('lint', 'CI', 'success', '1m 43s', 4),
        ci('app-tests (macos)', 'A workflow with a very long name for compact windows', 'success', '5m 2s', 5),
        ci('deploy-preview', 'CI', 'skipped', '', 6),
      ],
      ...(activity
        ? {
            reviews: [
              {
                id: 1,
                state: 'CHANGES_REQUESTED',
                user: { login: 'reviewer' },
                submitted_at: new Date(Date.now() - 3600e3).toISOString(),
                body: 'Please cover the empty state.',
                body_html: '<p>Please cover the empty state.</p>',
                html_url: 'https://github.com/example/orchestra/pull/43#pullrequestreview-1',
              },
            ],
            comments: [
              {
                id: 2,
                user: { login: 'maintainer' },
                created_at: new Date(Date.now() - 600e3).toISOString(),
                body: 'Looks good once CI passes.',
                body_html: '<p>Looks good once CI passes.</p>',
                html_url: 'https://github.com/example/orchestra/pull/43#issuecomment-2',
              },
            ],
          }
        : {}),
    }
  },
  PullRequestCheckFailure: (_target, jobID) =>
    `Check: server-tests (ubuntu-latest)\nConclusion: failure\nURL: https://github.com/example/orchestra/actions/runs/1/job/${jobID}\n\nLog:\n\`\`\`\n--- FAIL: TestPreview (0.01s)\n\`\`\``,
  TerminalSnapshot: (target) => ({ id: target, start: 0, end: 0, data: '' }),
  WriteTerminal: () => {},
  ResizeTerminal: () => {},
  CloseSession: (target) => {
    for (const p of state.workspaces) {
      const i = p.sessions.findIndex((s) => s.id === target)
      if (i >= 0 && i < (p.scratchpadIndex || 0)) p.scratchpadIndex--
      p.sessions = p.sessions.filter((s) => s.id !== target)
      if (p.selectedSessionID === target) p.selectedSessionID = p.sessions[0]?.id || ''
    }
    return changed()
  },
  WorkItems: (pid, sid, status) => {
    const source = sourceFor(pid, sid)
    console.debug('Preview: work items refresh', pid, sid)
    if (source.provider === 'linear') {
      if (linearDisconnected.has(pid)) throw Error('Connect Linear in Edit Workspace → Work Items.')
      return status === 'closed' ? [] : [linearWorkItem(structuredClone(linearIssue), source)]
    }
    if (source.provider === 'jira') {
      if (!jiraConnected.has(pid)) throw Error('Connect Jira in Edit Workspace → Work Items.')
      return status === 'closed' ? [] : [jiraWorkItem(source)]
    }
    return structuredClone(repositoryItems(source.repositoryID))
      .filter(
        (i) => (status === 'all' || i.state === status) && Boolean(i.pull_request) === (source.kind === 'reviews'),
      )
      .map((i) => gitHubWorkItem(i, source))
  },
  ReviewStatus: (_pid, _sid, itemID) => {
    const number = gitHubNumber(itemID)
    const ci = (name, workflow, status, duration, jobID) => ({
      name,
      workflow,
      status,
      duration,
      jobID,
      url: 'https://github.com/example/orchestra/actions/runs/1/job/' + jobID,
    })
    const item = githubItems.find((i) => i.number === number)
    return {
      branch: 'feature/status',
      repository: 'example/orchestra',
      number,
      url: item?.html_url || 'https://github.com/example/orchestra/pull/' + number,
      title: item?.title || 'Pull request',
      state: 'open',
      checks: [
        ci('changes', 'CI', 'success', '11s', 1),
        ci('server-tests (ubuntu-latest)', 'CI', 'failure', '7m 15s', 2),
        ci('build', 'Docker', 'pending', '2m 4s', 3),
        ci('app-tests (macos)', 'A workflow with a very long name for compact windows', 'success', '5m 2s', 5),
      ],
    }
  },
  ReviewCheckFailure: (_pid, _sid, jobID) =>
    `Check: server-tests (ubuntu-latest)\nConclusion: failure\nURL: https://github.com/example/orchestra/actions/runs/1/job/${jobID}\n\nLog:\n\`\`\`\n--- FAIL: TestPreview (0.01s)\n\`\`\``,
  WorkItemDetail: (pid, sid, itemID) => {
    const source = sourceFor(pid, sid)
    if (source.provider === 'jira')
      return {
        ...jiraWorkItem(source),
        body: jiraIssue.description,
        comments: [
          {
            id: 'c1',
            author: { id: 'sam', login: 'Sam' },
            createdAt: new Date().toISOString(),
            body: 'Keep it **read-only** for now.',
          },
        ],
        prompt: `Work on this Jira issue: ${jiraIssue.url}\n${jiraIssue.identifier}: ${jiraIssue.title}\n\nIssue description (Markdown):\n${jiraIssue.description}`,
      }
    if (source.provider === 'linear')
      return {
        ...linearWorkItem(structuredClone(linearIssue), source),
        body: linearIssue.description,
        comments: [],
        prompt: `Work on this Linear issue: ${linearIssue.url}\n${linearIssue.identifier}: ${linearIssue.title}\n\nIssue description (Markdown):\n${linearIssue.description}`,
      }
    const number = gitHubNumber(itemID),
      review = source.kind === 'reviews',
      found = structuredClone(repositoryItems(source.repositoryID).find((i) => i.number === number))
    return {
      body: 'Keep each workspace’s processes and terminal scrollback alive when navigating between sessions.\n\n```\nSwitch workspaces → return to the same conversation\n```',
      bodyHTML:
        '<p>Keep each workspace’s processes and terminal scrollback alive when navigating between sessions.</p><pre><code>Switch workspaces → return to the same conversation</code></pre>',
      ...(found.body !== undefined ? { body: found.body, bodyHTML: found.body_html } : {}),
      ...gitHubWorkItem(found, source),
      ...(review
        ? {
            branches: { head: 'feature/status', base: 'main', changedFiles: 3, additions: 52, deletions: 12 },
            conflict: {
              number,
              title: found.title,
              url: found.pull_request?.html_url,
              base: 'main',
              head: 'feature/status',
              reference: gitHubReference(source.repositoryID, number, found.pull_request?.html_url),
            },
          }
        : {}),
      comments: [
        {
          id: '1',
          author: { login: 'reviewer' },
          createdAt: new Date().toISOString(),
          bodyHTML: '<p>The session owns the process and the view only renders it.</p>',
        },
      ],
      prompt: `${review ? 'Review this GitHub pull request' : 'Work on this GitHub issue'}: ${found.pull_request?.html_url || found.html_url}.`,
    }
  },
  WorkItemOptions: (pid, sid, field) => {
    if (sourceFor(pid, sid).provider === 'linear')
      return field === 'state'
        ? structuredClone(linearStates)
        : field === 'labels'
          ? linearLabels.map(linearLabel)
          : linearMembers.map((m) => ({ id: m.id, login: m.name }))
    return structuredClone(field === 'labels' ? labels : assignees)
  },
  UpdateWorkItem: (pid, sid, itemID, field, values) => {
    if (sourceFor(pid, sid).provider === 'linear') {
      if (field === 'state') linearIssue.state = linearStates.find((s) => s.id === values[0])
      if (field === 'assignees') linearIssue.assignee = linearMembers.find((m) => m.id === values[0]) || null
      if (field === 'labels') linearIssue.labels.nodes = linearLabels.filter((l) => values.includes(l.id))
      linearIssue.updatedAt = new Date().toISOString()
      return
    }
    const number = gitHubNumber(itemID)
    const target = repositoryItems(sourceFor(pid, sid).repositoryID).find((i) => i.number === number)
    if (field === 'body') {
      const escape = (text) =>
        text.replace(/[&<>"]/g, (c) => `&${{ '&': 'amp', '<': 'lt', '>': 'gt', '"': 'quot' }[c]};`)
      target.body = values[0]
      target.body_html =
        values[0] &&
        values[0]
          .split(/\n{2,}/)
          .map((p) => `<p>${escape(p)}</p>`)
          .join('')
      target.updated_at = new Date().toISOString()
      return
    }
    if (field === 'state') target.state_reason = values[0] === 'open' ? 'reopened' : values[1] || 'completed'
    target[field] =
      field === 'state'
        ? values[0]
        : (field === 'labels' ? labels : assignees).filter((o) =>
            values.includes(o[field === 'labels' ? 'name' : 'login']),
          )
    target.updated_at = new Date().toISOString()
  },
  SendRequest: (from, to, prompt) => {
    state.runs.push({
      id: id(),
      workspaceID: state.selectedWorkspaceID,
      fromSessionID: from,
      toSessionID: to,
      prompt,
      status: 'queued',
      response: '',
      createdAt: Date.now() / 1000 - 978307200,
    })
    return changed()
  },
  CancelRequest: (target) => {
    state.runs.find((r) => r.id === target).status = 'cancelled'
    return changed()
  },
  ExecuteRequest: (target) => {
    const run = state.runs.find((r) => r.id === target)
    run.status = 'running'
    const p = workspace(run.workspaceID)
    p.showsBoard = p.showsScratchpad = p.showsGitHub = p.showsReviews = false
    p.selectedSessionID = run.toSessionID
    return changed()
  },
}
