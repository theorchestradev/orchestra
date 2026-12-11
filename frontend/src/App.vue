<script setup>
import WorkspaceSources from './components/WorkspaceSources.vue'
import { computed, ref, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { call, on, copy, preview } from './shared/api'
import { mac, shortcutLabel } from './shared/platform'
import { appCommand } from './shared/shortcuts'
import { menuKeys } from './shared/menu'
import { sessionPath, worktreeName, appSymbol, appGroups, fileManager } from './shared/openIn'
import { conflictTask, executionRepository, workItemSession } from './shared/workItems'
import {
  workspaceTitle,
  needsGitRepository,
  repositories,
  sessionRepository,
  defaultRepository,
  hasWorkItems,
  hasReviews,
  repositoryLabel,
  workspaceAgent,
} from './shared/workspace'
import { findProfile, profileName, sessionProfile } from './shared/profiles'
import {
  palette,
  effectiveAppearance,
  agents,
  agentIcon,
  destination,
  adjacentItem,
  startupDestination,
  setSystemPalettes,
  setCustomThemes,
  customThemes,
  missingCustomTheme,
  accentForeground,
  diffTokens,
  syntaxTokens,
  translucencyTokens,
  activityLabel,
  visibleSidebarWorkspaces,
  isTerminal,
  workspaceRows,
  workspaceSidebarOrder,
  workspaceSidebarRows,
} from './shared/appearance'
import Icon from './components/Icon.vue'
import Modal from './components/Modal.vue'
import SessionFolderDialog from './components/SessionFolderDialog.vue'
import EmojiPicker from './components/EmojiPicker.vue'
import Settings from './components/Settings.vue'
import BranchNaming from './components/BranchNaming.vue'
import Automations from './components/Automations.vue'
import UsageConsent from './components/UsageConsent.vue'
import { track } from './shared/telemetry'
import CommandBar from './components/CommandBar.vue'
import Scratchpad from './components/Scratchpad.vue'
import Board from './components/Board.vue'
import Bot from './components/Bot.vue'
import { botColorStyle, botMascot } from './shared/bot'
import TerminalView from './components/Terminal.vue'
import ChatView from './components/Chat.vue'
import InterfaceChoice from './components/InterfaceChoice.vue'
import { supportsChat } from './shared/chat'
import SessionInterface from './components/SessionInterface.vue'
import WorkItems from './components/WorkItems.vue'
import Messages from './components/Messages.vue'
import StatusBar from './components/StatusBar.vue'
import SidebarList from './components/SidebarList.vue'
import ArcSpaces from './components/ArcSpaces.vue'
import ArcWorkspacePager from './components/ArcWorkspacePager.vue'
import SidebarGrouping from './components/SidebarGrouping.vue'
import { loadPullRequest, pullRequestKey, pullRequests } from './components/SessionPullRequest.vue'
import { sidebarGroupRows, sidebarGrouping } from './shared/sessionGroups'
import { stateIcons } from './shared/pullRequest'
import SessionDiff from './components/SessionDiff.vue'
import FileView from './components/FileView.vue'
import BrowserView from './components/BrowserView.vue'
import { browserEvent, browserHost, browserLabel } from './shared/browser.js'
import DocView from './components/DocView.vue'
import DeckView from './components/DeckView.vue'
import OpenInButton from './components/OpenInButton.vue'
import UpdateDialog from './components/UpdateDialog.vue'
import { pendingUpdate } from './shared/update'
import { sessionsNeedingYou, attentionSound } from './shared/attention'
// Work Items lists issues and Reviews lists pull requests, from the workspace's shown sources.
const gitHubCounts = ref({})
const gitHubViews = ['github', 'reviews']
const gitHubView = (id) =>
  id === 'reviews'
    ? { name: 'Reviews', icon: 'arrow.triangle.pull' }
    : { name: 'Work Items', icon: 'list.bullet.rectangle' }
const appState = ref({
  workspaces: [],
  profiles: [],
  runs: [],
  preferences: {
    appearance: 'system',
    appIcon: 'gold',
    theme: 'system',
    fullWidthPages: false,
    terminalFontFamily: '',
    terminalFontSize: 14,
    terminalFontSmoothing: true,
    terminalPaddingX: 12,
    terminalPaddingY: 8,
    sidebarWidth: 280,
    diffPaneWidth: 440,
    diffPaneOpen: false,
    docSplit: 0.4,
    deckSplit: 0.4,
    deckRailWidth: 168,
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
    attentionSound: false,
    openInApp: '',
    hideOpenInButton: false,
    showChatTools: false,
    hideUsageStatus: false,
    usageDetailed: false,
    keepLocalMainUpdated: false,
    keepSessionsRunning: false,
    manualErrorDismiss: false,
    keepAwake: false,
  },
})
// Update checks run in Go; the status bar offers a found release unless it was skipped.
const updateStatus = ref(null)
const update = computed(() => pendingUpdate(updateStatus.value, preferences.value))
// Shown when a new session worktree finds local main behind origin: { workspaceID, branch, behind }.
const localMainNotice = ref(null)
// Where Settings opens, when something other than General is asked for.
const settingsSection = ref(''),
  settingsFocus = ref('')
const loading = ref(true),
  error = ref(''),
  modal = ref(''),
  commandInitial = ref(''),
  menu = ref(null),
  // Where the session menu's Open in submenu shows, while it is open.
  openInMenu = ref(null),
  busy = ref(false)
const folderDialog = ref(null)
function openFolder(mode, workspace, folder = null, session = null) {
  folderDialog.value = { mode, workspace, folder, session }
  openModal('folder')
}
function folderMenu(event, workspace, folder) {
  event.preventDefault()
  const rect = event.currentTarget.getBoundingClientRect()
  menu.value = {
    kind: 'folder',
    workspace,
    folder,
    x: Math.min(event.clientX || rect.left, innerWidth - 230),
    y: Math.min(event.clientY || rect.bottom, innerHeight - 150),
  }
}
// Dropping onto a folder or one of its sessions files a session there; anything else places the
// dragged item among the workspace's top-level items, which the Store saves as its sidebar order.
async function moveSidebarRow(p, id, index) {
  const rows = workspaceSidebarRows(withOpenedFiles(p)),
    from = rows.findIndex((row) => row.id === id),
    target = rows[index],
    dragged = rows[from]
  if (!target || !dragged || target.id === id) return
  if (
    dragged.folderID ||
    (!dragged.folderHeader && !dragged.view && !dragged.scratchpad && !dragged.browser && !dragged.file)
  ) {
    const folderID = target.folderHeader ? target.id : target.folderID || ''
    if ((dragged.folderID || '') !== folderID && !(await action('SetSessionFolder', id, folderID))) return
    if (folderID) {
      if (!target.folderHeader)
        await action(
          'MoveSession',
          id,
          workspaceRows(p).findIndex((row) => row.id === target.id),
        )
      return
    }
  }
  // Leaving a folder replaced the state, so read the order from the current workspace.
  const current = appState.value.workspaces.find((w) => w.id === p.id)
  const top = current ? workspaceSidebarOrder(withOpenedFiles(current)) : [],
    order = top.map((row) => row.id),
    goal = target.folderID || target.id
  if (goal === id || !order.includes(id) || !order.includes(goal)) return
  order.splice(order.indexOf(id), 1)
  order.splice(order.indexOf(goal) + (index > from ? 1 : 0), 0, id)
  const files = new Map(top.filter((row) => row.file).map((row) => [row.id, row.file]))
  const previous = top.filter((row) => !row.file).map((row) => row.id)
  const saved = order.filter((id) => !files.has(id))
  if (saved.some((id, i) => id !== previous[i])) {
    if (!(await action('SetSidebarOrder', p.id, saved))) return
  }
  let after = null
  const sortedFiles = []
  for (const id of order) {
    const file = files.get(id)
    if (file) sortedFiles.push({ ...file, after })
    else after = id
  }
  openedFiles.value = [
    ...openedFiles.value.filter((file) => !files.has(file.id)),
    ...sortedFiles.filter((file) => openedFiles.value.some((open) => open.id === file.id)),
  ]
}
const workspaceName = ref(''),
  workspaceDescription = ref(''),
  workspaceEmoji = ref(''),
  directory = ref(''),
  renameID = ref(''),
  renameValue = ref(''),
  renameKind = ref(''),
  sessionID = ref(''),
  sessionWorkspaceID = ref(''),
  // The repository a new session works in.
  sessionRepositoryID = ref(''),
  // The profile a new session or an edited workspace uses; "" is Default.
  sessionProfileID = ref(''),
  workspaceProfileID = ref(''),
  workspaceAgentID = ref(''),
  formError = ref('')
const visitedTerminals = ref(new Set()),
  // Work Items and Reviews panes mount on first visit, keyed "<workspace id>:<destination>".
  visitedGitHub = ref(new Set()),
  terminalVersions = ref({}),
  sidebarHidden = ref(false)
const scratchpadView = ref(null),
  quitting = ref(false),
  newWorktree = ref(true),
  sessionAgent = ref(''),
  sessionInterfaceMode = ref(''),
  // New Session's branch name (empty names it after the session) and base (empty is the current commit).
  newBranch = ref(''),
  newBase = ref(''),
  // The branch and worktree folder New Session would create, from NewSessionBranch.
  newBranchPreview = ref(null),
  worktreeBranches = ref({ current: '', branches: [] }),
  // False when the New Session repository folder is not in a Git repository, so it cannot have worktrees.
  worktreeAvailable = ref(true),
  removeWorktree = ref(false),
  initializingGit = ref(false),
  gitInitialized = ref(false),
  offerGitInit = ref(false),
  // New Deck and New Document only need a name; the user describes the rest in the conversation.
  deckName = ref(''),
  docName = ref(''),
  // New Session's SSH host ("" runs on this computer), its folder there and what remote sessions offer.
  sessionHost = ref(''),
  remoteDirectory = ref(''),
  remoteOptions = ref({ hosts: [], agents: [] })
const activeSessionCount = computed(
  () => appState.value.workspaces.flatMap((p) => p.sessions).filter((s) => s.running).length,
)
// Sessions in the session host keep running after quitting while the preference is on.
const keptSessionCount = computed(() =>
  preferences.value.keepSessionsRunning
    ? appState.value.workspaces.flatMap((p) => p.sessions).filter((s) => s.running && s.background).length
    : 0,
)
// New Session lists the chosen workspace's agent first.
const defaultSessionAgent = computed(() => workspaceAgent(modalWorkspace.value, preferences.value))
const sessionAgents = computed(() =>
  [...agents]
    .filter((a) => modal.value !== 'session' || !sessionHost.value || remoteOptions.value.agents.includes(a.id))
    .sort((a, b) => Number(b.id === defaultSessionAgent.value) - Number(a.id === defaultSessionAgent.value)),
)
// Decks and documents need an agent that receives Orchestra's instructions when it starts.
const outputAgents = computed(() => sessionAgents.value.filter((agent) => agent.initialPrompt !== false))
// Remote sessions offer fewer agents, so a chosen agent missing there falls back to the first one.
function chooseSessionHost() {
  formError.value = ''
  if (!sessionAgents.value.some((a) => a.id === sessionAgent.value))
    sessionAgent.value = sessionAgents.value[0]?.id || ''
  if (sessionHost.value) sessionInterfaceMode.value = ''
}
const scratchpadWorkspaceID = ref('')
const scratchpadWorkspace = computed(() => appState.value.workspaces.find((p) => p.id === scratchpadWorkspaceID.value))
const removalWorkspaceID = ref('')
const removalWorkspace = computed(() => appState.value.workspaces.find((p) => p.id === removalWorkspaceID.value))
const workspace = computed(() => appState.value.workspaces.find((p) => p.id === appState.value.selectedWorkspaceID))
// Open file views are temporary UI state, scoped to the session folder that owns them.
const openedFiles = ref([]),
  activeFileID = ref(''),
  sidebarTab = ref('Changes')
const activeFile = computed(() =>
  openedFiles.value.find(
    (file) =>
      file.id === activeFileID.value &&
      file.workspaceID === workspace.value?.id &&
      workspace.value.sessions.some((s) => s.id === file.sessionID && s.directoryRevision === file.directoryRevision),
  ),
)
const globalView = ref('')
const botView = ref(null)
// Live state of each Browser view's native page, from "browser" events, keyed by view ID.
const browserStates = ref({}),
  browserSupported = ref(false)
const currentDestination = computed(() => globalView.value || activeFile.value?.id || destination(workspace.value))
const currentBrowser = computed(() =>
  globalView.value ? undefined : workspace.value?.browsers?.find((b) => b.id === currentDestination.value),
)
const session = computed(() =>
  globalView.value
    ? undefined
    : workspace.value?.sessions.find((s) => s.id === (activeFile.value?.sessionID || currentDestination.value)),
)
watch(
  () => [appState.value.selectedWorkspaceID, destination(workspace.value)].join(':'),
  () => {
    activeFileID.value = ''
    globalView.value = ''
  },
  { flush: 'sync' },
)
watch(
  () => appState.value.workspaces,
  (workspaces) => {
    openedFiles.value = openedFiles.value.filter((file) =>
      workspaces.some(
        (p) =>
          p.id === file.workspaceID &&
          p.sessions.some((s) => s.id === file.sessionID && s.directoryRevision === file.directoryRevision),
      ),
    )
  },
)
function openFile(path) {
  if (!session.value || !workspace.value) return
  const id = 'file:' + JSON.stringify([session.value.id, session.value.directoryRevision, path])
  if (!openedFiles.value.some((file) => file.id === id))
    openedFiles.value.push({
      id,
      workspaceID: workspace.value.id,
      sessionID: session.value.id,
      directoryRevision: session.value.directoryRevision,
      path,
    })
  activeFileID.value = id
}
function sharedDirectoryWarning(sess) {
  const peers = sess.sharedDirectory.map(({ id, name, status }) => `${name} (${id}, ${status})`).join(', ')
  return `Shared directory with ${peers}. The association is advisory. Agents and other processes can still write here.`
}
function fileDetail(file, workspace) {
  return [worktreeName(workspace.sessions.find((s) => s.id === file.sessionID)), file.path].filter(Boolean).join(' · ')
}
async function selectFile(file) {
  globalView.value = ''
  if (await action('Select', file.workspaceID, file.sessionID)) activeFileID.value = file.id
}
function fileMenu(event, file) {
  event.preventDefault()
  const rect = event.currentTarget.getBoundingClientRect()
  menu.value = {
    kind: 'file',
    file,
    x: Math.min(event.clientX ?? rect.left, innerWidth - 230),
    y: Math.min(event.clientY ?? rect.bottom, innerHeight - 48),
  }
}
function closeFile(file) {
  if (menu.value?.kind === 'file') menu.value = null
  openedFiles.value = openedFiles.value.filter((item) => item.id !== file.id)
  if (activeFileID.value === file.id) activeFileID.value = ''
  nextTick(() => document.querySelector('.sidebar .session-row.selected')?.focus())
}
const modalSession = computed(() =>
  appState.value.workspaces.flatMap((p) => p.sessions).find((s) => s.id === sessionID.value),
)
const modalWorkspace = computed(
  () => appState.value.workspaces.find((p) => p.id === sessionWorkspaceID.value) || workspace.value,
)
const modalRepository = computed(() =>
  repositories(modalWorkspace.value).find((r) => r.id === sessionRepositoryID.value),
)
const preferences = computed(() => appState.value.preferences)
// Views get the appearance shown, so System mode needs no handling outside Settings.
const shownPreferences = computed(() => ({
  ...preferences.value,
  appearance: effectiveAppearance(preferences.value.appearance),
}))
const telemetryStatus = ref({ available: false, reason: '', debug: false }),
  telemetryBusy = ref(false)
let telemetryRequest = Promise.resolve()
async function chooseTelemetry(enabled) {
  if (telemetryBusy.value) return
  telemetryBusy.value = true
  try {
    telemetryRequest = call('SetTelemetryConsent', enabled)
    apply(await telemetryRequest)
  } catch (e) {
    error.value = String(e)
  } finally {
    telemetryBusy.value = false
  }
}
watch(error, (value) => {
  if (value) track('error_shown', { code: 'operation_failed' })
})
// Restart the timeout for each error and cancel it when manual dismissal is enabled.
watch(
  [error, () => appState.value.error, () => preferences.value.manualErrorDismiss],
  ([localError, stateError, manual], _, onCleanup) => {
    if (manual || !(localError || stateError)) return
    const timer = setTimeout(() => {
      error.value = ''
      appState.value.error = ''
    }, 5000)
    onCleanup(() => clearTimeout(timer))
  },
)
// Custom themes are read again whenever a theme picker opens or the window gains focus.
const themeErrors = ref([]),
  themeDirectory = ref(''),
  themesLoaded = ref(false)
async function loadCustomThemes() {
  try {
    const result = await call('CustomThemes')
    setCustomThemes(result?.themes)
    themeErrors.value = result?.errors || []
    themeDirectory.value = result?.directory || ''
    themeErrors.value.forEach((e) => console.warn('Custom theme skipped: ' + e))
    themesLoaded.value = true
  } catch (e) {
    console.warn('Could not load custom themes: ' + e)
  }
}
watch(modal, (kind) => (kind === 'settings' || kind === 'command') && loadCustomThemes())
// Duplicate as Custom Theme wrote a new folder; load it before selecting, so the selection is not
// treated as a missing theme.
async function selectDuplicatedTheme(theme) {
  await loadCustomThemes()
  changePreferences({ ...preferences.value, theme: theme.id })
}
watch([() => preferences.value.theme, customThemes, themesLoaded, loading], () => {
  if (themesLoaded.value && !loading.value && missingCustomTheme(preferences.value.theme))
    changePreferences({ ...preferences.value, theme: 'system' })
})
// Translucency is in effect only while macOS Reduce Transparency is off, which can change while the
// app is in the background, so it is checked again when the window gains focus.
const translucent = ref(false),
  reduceTransparency = ref(false)
async function applyTranslucency() {
  const wanted = Boolean(preferences.value.translucent)
  try {
    translucent.value = await call('WindowTranslucency', wanted, preferences.value.windowOpacity || 78)
    reduceTransparency.value = wanted && !translucent.value
  } catch (e) {
    translucent.value = reduceTransparency.value = false
    console.warn('Could not change window translucency: ' + e)
  }
}
watch(() => [preferences.value.translucent, preferences.value.windowOpacity], applyTranslucency)
const appearance = computed(() => {
  const colors = palette(shownPreferences.value),
    dark = shownPreferences.value.appearance === 'dark'
  return {
    ...Object.fromEntries(Object.entries(colors).map(([key, value]) => ['--' + key, value])),
    ...diffTokens(shownPreferences.value),
    ...syntaxTokens(shownPreferences.value),
    ...translucencyTokens(preferences.value.windowOpacity),
    '--on-accent': accentForeground(colors.accent),
    '--control-thumb': palette({ theme: 'system', appearance: 'light' }).canvas,
    '--status-open': dark ? '#4ade80' : '#15803d',
    '--status-merged': dark ? '#c4a0ff' : '#8250df',
    '--status-deleted': dark ? '#f87171' : '#cf222e',
    '--status-warning': dark ? '#fbbf24' : '#9a6700',
  }
})
const sidebarWorkspaces = computed(() =>
  visibleSidebarWorkspaces(appState.value.workspaces, appState.value.selectedWorkspaceID, preferences.value.arcMode),
)
const sidebarWidth = computed(() => preferences.value.sidebarWidth || 280)
// Status and PR group sessions like the Board. Outside Arc Mode, any grouping but Project lists the
// sessions of every workspace together in one section.
const sidebarGroupBy = computed(() => sidebarGrouping(preferences.value.sidebarGroupBy, preferences.value.arcMode))
const allWorkspacesSection = { id: 'all-workspaces', grouped: true }
const sidebarSections = computed(() =>
  preferences.value.arcMode
    ? appState.value.workspaces
    : sidebarGroupBy.value === 'project'
      ? sidebarWorkspaces.value
      : [allWorkspacesSection],
)
const sessionWorkspaces = computed(
  () => new Map(appState.value.workspaces.flatMap((p) => (p.sessions || []).map((s) => [s.id, p]))),
)
const pullRequestState = (session) => pullRequests.get(pullRequestKey(session))?.state
const withOpenedFiles = (p) => ({ ...p, openedFiles: openedFiles.value.filter((file) => file.workspaceID === p.id) })
function sidebarRows(p) {
  if (!p.grouped && sidebarCanReorder.value) return workspaceSidebarRows(withOpenedFiles(p))
  const workspaces = p.grouped ? appState.value.workspaces : [p]
  return [
    ...(p.grouped ? [] : workspaceSidebarOrder(p).filter((row) => row.view || row.scratchpad)),
    ...sidebarGroupRows(workspaces, sidebarGroupBy.value, pullRequestState),
    ...workspaces.flatMap((w) => workspaceSidebarOrder(w).filter((row) => row.browser)),
    ...openedFiles.value
      .filter((file) => p.grouped || file.workspaceID === p.id)
      .map((file) => ({ id: file.id, file })),
  ]
}
// Grouped rows follow status and pull requests instead of a saved order, so they cannot be dragged.
const sidebarCanReorder = computed(() => sidebarGroupBy.value === 'project' || sidebarGroupBy.value === 'none')
const fileWorkspace = (p, file) =>
  p.grouped ? appState.value.workspaces.find((w) => w.id === file.workspaceID) || { sessions: [] } : p
// The grouped section mixes workspaces, so its rows also name theirs.
const sessionPlace = (p, w, session) =>
  [p.grouped && w.name, repositoryLabel(w, session), worktreeName(session)].filter(Boolean).join(' · ')
function chooseSidebarGrouping(id) {
  // Arc Mode's None is the original sidebar, so leaving Arc Mode keeps workspace sections.
  const value = id === 'project' || (id === 'none' && preferences.value.arcMode) ? '' : id
  changePreferences({ ...preferences.value, sidebarGroupBy: value })
}
// Status and PR groups need each session's pull request. They load one at a time, like the Board's.
watch(
  () =>
    sidebarGroupBy.value === 'status' || sidebarGroupBy.value === 'pr'
      ? sidebarWorkspaces.value
          .flatMap((p) => (p.sessions || []).filter((s) => sessionRepository(p, s)?.gitHub).map(pullRequestKey))
          .join(',')
      : '',
  async (keys, _, onCleanup) => {
    let cancelled = false
    onCleanup(() => (cancelled = true))
    if (!keys) return
    for (const p of sidebarWorkspaces.value)
      for (const session of p.sessions || []) {
        if (cancelled) return
        if (sessionRepository(p, session)?.gitHub && !pullRequests.has(pullRequestKey(session)))
          await loadPullRequest(session).catch(() => {})
      }
  },
  { immediate: true },
)
// Decks and documents already fill the window beside their conversation, so they have no side pane.
const hasSidePane = computed(() => Boolean(session.value && !session.value.deck && !session.value.doc))
const showsDiff = computed(() => Boolean(preferences.value.diffPaneOpen && hasSidePane.value))
// Codex reports a user interrupt as waiting, so a session the user just typed in stays quiet.
const lastKey = {}
const chime = attentionSound(() => new Audio('/sounds/attention.wav').play().catch(() => {}))
function announce(previous, next) {
  if (!preferences.value.attentionSound) return
  const watching = (s) => s.id === session.value?.id && !modal.value && document.hasFocus()
  if (sessionsNeedingYou(previous, next, (s) => watching(s) || Date.now() - (lastKey[s.id] || 0) < 2000).length) chime()
}
function apply(state) {
  if (state?.workspaces) {
    const localPrefs = appState.value.preferences
    announce(appState.value.workspaces, state.workspaces)
    appState.value = { ...state, profiles: state.profiles || [], runs: state.runs || [] }
    if (preferencePending)
      appState.value.preferences = {
        ...localPrefs,
        telemetryEnabled: state.preferences.telemetryEnabled,
        telemetryChoiceMade: state.preferences.telemetryChoiceMade,
        telemetryInstallID: state.preferences.telemetryInstallID,
      }
  }
  return state
}
async function action(method, ...args) {
  try {
    return apply(await call(method, ...args))
  } catch (e) {
    error.value = String(e)
    return null
  }
}
function openModal(kind, p = workspace.value, initialCommand = '') {
  if (kind === 'settings') settingsSection.value = 'General'
  if (kind === 'command') commandInitial.value = initialCommand
  if (kind === 'command' && modal.value !== kind) track('feature_used', { feature: 'command_bar' })
  menu.value = null
  formError.value = ''
  modal.value = kind
  if (kind === 'workspace') {
    workspaceName.value = ''
    workspaceDescription.value = ''
    directory.value = ''
  }
  if (kind === 'session') {
    newWorktree.value = true
    newBranch.value = newBase.value = ''
    worktreeBranches.value = { current: '', branches: [] }
    gitInitialized.value = offerGitInit.value = false
    worktreeAvailable.value = true
    if (p) sessionWorkspaceID.value = p.id
    sessionAgent.value = sessionAgents.value[0].id
    sessionInterfaceMode.value = ''
    sessionRepositoryID.value = defaultRepository(modalWorkspace.value)?.id || ''
    sessionProfileID.value = findProfile(appState.value.profiles, p?.profileID) ? p.profileID : ''
    sessionHost.value = remoteDirectory.value = ''
    call('RemoteOptions')
      .then((options) => (remoteOptions.value = options))
      .catch(() => {})
    checkWorktree(modalWorkspace.value?.id, sessionRepositoryID.value)
  }
  if (kind === 'doc') {
    if (p) sessionWorkspaceID.value = p.id
    sessionAgent.value = outputAgents.value[0].id
    sessionRepositoryID.value = defaultRepository(modalWorkspace.value)?.id || ''
    sessionProfileID.value = findProfile(appState.value.profiles, p?.profileID) ? p.profileID : ''
    docName.value = ''
  }
  if (kind === 'deck') {
    if (p) sessionWorkspaceID.value = p.id
    sessionAgent.value = outputAgents.value[0].id
    sessionRepositoryID.value = defaultRepository(modalWorkspace.value)?.id || ''
    sessionProfileID.value = findProfile(appState.value.profiles, p?.profileID) ? p.profileID : ''
    deckName.value = ''
  }
}
// Worktrees, branches and Git initialization belong to the chosen repository.
function chooseSessionRepository() {
  newBranch.value = newBase.value = ''
  worktreeBranches.value = { current: '', branches: [] }
  gitInitialized.value = offerGitInit.value = false
  worktreeAvailable.value = newWorktree.value = true
  formError.value = ''
  checkWorktree(modalWorkspace.value?.id, sessionRepositoryID.value)
}
const choosingRepository = (id, repositoryID) =>
  modal.value === 'session' && modalWorkspace.value?.id === id && sessionRepositoryID.value === repositoryID
// The status bar's usage popover opens Settings at Usage or Profiles; other entry points start at General.
function openSettings(section) {
  openModal('settings')
  settingsSection.value = section
}
async function checkWorktree(id, repositoryID) {
  if (!id || !repositoryID) return
  const available = await call('CanCreateWorktree', id, repositoryID).catch(() => true)
  if (!choosingRepository(id, repositoryID)) return
  worktreeAvailable.value = available
  // Initialize Git Repository stays reachable now that the worktree error no longer appears.
  offerGitInit.value = !available
  if (!available) newWorktree.value = false
  else loadWorktreeBranches(id, repositoryID)
}
async function loadWorktreeBranches(id, repositoryID) {
  const branches = await call('WorktreeBranches', id, repositoryID).catch(() => null)
  if (branches && choosingRepository(id, repositoryID)) worktreeBranches.value = branches
}
// New Session shows the branch and worktree folder it would create; creating checks them again.
let branchPreviewRequest = 0
watch(
  () =>
    modal.value === 'session' && newWorktree.value && worktreeAvailable.value && modalWorkspace.value
      ? [modalWorkspace.value.id, sessionRepositoryID.value, sessionAgent.value, newBranch.value]
      : null,
  async (args) => {
    const token = ++branchPreviewRequest
    if (!args) return (newBranchPreview.value = null)
    // Typing a branch name waits for a pause before Git checks it.
    await new Promise((resolve) => setTimeout(resolve, 150))
    if (token !== branchPreviewRequest) return
    const result = await call('NewSessionBranch', ...args.slice(0, 3), '', null, args[3]).catch(() => null)
    if (token === branchPreviewRequest) newBranchPreview.value = result
  },
  { deep: true },
)
async function setWorkspaceBranchNaming(id, naming) {
  try {
    apply(await call('SetWorkspaceBranchNaming', id, naming))
  } catch (e) {
    error.value = String(e)
  }
}
// The status bar toggle and the command switch to the opposite of what is shown, leaving System.
function toggleAppearance() {
  changePreferences({
    ...preferences.value,
    appearance: shownPreferences.value.appearance === 'light' ? 'dark' : 'light',
  })
}
const automationsKey = ref(0)
function openAutomations() {
  automationsKey.value++
  closeModal()
  globalView.value = 'automations'
  activeFileID.value = ''
  menu.value = null
  nextTick(() => document.querySelector('.automations-page h1')?.focus())
}
// The sidebar shows the bot by the name and color chosen in Settings, with its unread replies.
const botProfile = ref({ name: 'Bot', color: '', mascot: '', unread: false })
const sidebarBotMascot = computed(() => botMascot(botProfile.value.mascot))
function applyBotProfile(bot) {
  if (!bot) return
  botProfile.value = {
    name: bot.name || 'Bot',
    color: bot.color || '',
    mascot: bot.mascot || '',
    unread: Boolean(bot.unread),
  }
  readBot()
}
// Replies count as read once the bot is on screen in the focused window.
function readBot() {
  if (botProfile.value.unread && globalView.value === 'bot' && !modal.value && document.hasFocus())
    call('MarkBotRead').catch(() => {})
}
watch([globalView, modal], readBot)
function openBot() {
  closeModal()
  globalView.value = 'bot'
  activeFileID.value = ''
  menu.value = null
}
function command(kind) {
  if (kind === 'automations') return openAutomations()
  if (kind === 'bot') return openBot()
  if (kind === 'previous' || kind === 'next') {
    navigate(kind === 'next' ? 1 : -1)
    return
  }
  if (kind === 'previousWorkspace' || kind === 'nextWorkspace') {
    switchWorkspace(kind === 'nextWorkspace' ? 1 : -1)
    return
  }
  if (kind === 'command' && modal.value === 'command') {
    closeModal()
    return
  }
  if (kind === 'statusBar') {
    changePreferences({ ...preferences.value, hideStatusBar: !preferences.value.hideStatusBar })
    return
  }
  if (kind === 'sidebar') {
    toggleSidebar()
    return
  }
  if (kind === 'files') {
    toggleFiles()
    return
  }
  if (kind === 'switchInterface') {
    // Switching resumes the same conversation, so a launched session needs the agent's conversation ID.
    const sess = session.value
    if (!sess || modal.value || busy.value || !supportsChat(sess.agent) || (sess.hasLaunched && !sess.agentSessionID))
      return
    switchInterface(sess, sess.interfaceMode === 'chat' ? 'cli' : 'chat')
    return
  }
  if (kind === 'pullRequest') {
    togglePullRequest()
    return
  }
  if (kind === 'diff') {
    if (globalView.value === 'bot' && !modal.value) return botView.value?.togglePanel()
    toggleDiff()
    return
  }
  if (kind === 'update') {
    checkForUpdates()
    return
  }
  if (kind === 'session' && !workspace.value) return
  openModal(kind)
}
async function runCommand({ command: kind, item }) {
  closeModal()
  if (kind === 'goto') return item.globalBoard ? openBoard() : select(item.workspace, item.destination)
  if (kind === 'board' || kind === 'github' || kind === 'reviews' || kind === 'scratchpad')
    return kind === 'board' ? openBoard() : select(workspace.value, kind)
  if (kind === 'theme') return changePreferences({ ...preferences.value, theme: item.theme })
  if (kind === 'appearance') return toggleAppearance()
  if (kind === 'terminal') return newTerminal(workspace.value)
  if (kind === 'browser') return newBrowser(workspace.value)
  if (kind === 'openIn') return openIn(session.value, item.app)
  if (kind === 'switchInterface') return switchInterface(session.value, item.mode)
  if (kind === 'renameSession') return edit(session.value.id, session.value.name, 'Session')
  if (kind === 'copyPath') return copyPath(workspace.value, session.value)
  if (kind === 'closeSession') return closeSession(workspace.value, session.value)
  if (kind === 'session' || kind === 'worktreeSession') {
    sessionWorkspaceID.value = workspace.value.id
    await createSession(item.agent, '', kind === 'worktreeSession')
    if (formError.value) {
      error.value = formError.value
      formError.value = ''
    }
    return
  }
  await nextTick()
  command(kind)
}
// Workspaces follow the sidebar order and wrap around, opening where each was left.
function switchWorkspace(step) {
  const workspaces = appState.value.workspaces
  if (modal.value || !workspaces.length) return
  const index = workspaces.findIndex((p) => p.id === workspace.value?.id)
  const next =
    workspaces[
      index < 0 ? (step > 0 ? 0 : workspaces.length - 1) : (index + step + workspaces.length) % workspaces.length
    ]
  if (next.id !== workspace.value?.id) select(next, 'workspace')
}
function navigate(step) {
  if (modal.value) return
  const item = adjacentItem(
    sidebarWorkspaces.value.map((p) => ({
      ...withOpenedFiles(p),
      isExpanded: preferences.value.arcMode || p.isExpanded,
    })),
    workspace.value?.id,
    currentDestination.value,
    step,
    preferences.value.hideBoard,
  )
  if (item) item.globalBoard ? openBoard() : select(item.workspace, item.destination)
}
function toggleSidebar() {
  if (modal.value) return
  const hiding = !sidebarHidden.value,
    inSidebar = document.activeElement?.closest('.sidebar')
  sidebarHidden.value = hiding
  if (hiding && inSidebar) nextTick(() => document.querySelector('.show-sidebar')?.focus())
}
// The pane's open state is a preference, so it follows the user across sessions and restarts.
function toggleFiles() {
  if (modal.value || !hasSidePane.value) return
  if (showsDiff.value && sidebarTab.value === 'Files') {
    toggleDiff()
    return
  }
  sidebarTab.value = 'Files'
  if (!showsDiff.value) toggleDiff()
}
function togglePullRequest() {
  if (modal.value || !hasSidePane.value || !sessionRepository(workspace.value, session.value)?.gitHub) return
  if (showsDiff.value && sidebarTab.value === 'PR') {
    toggleDiff()
    return
  }
  sidebarTab.value = 'PR'
  track('feature_used', { feature: 'pull_request_view' })
  if (!showsDiff.value) toggleDiff()
}
function toggleDiff() {
  if (modal.value || (session.value && !hasSidePane.value)) return
  const closing = preferences.value.diffPaneOpen,
    inPane = document.activeElement?.closest('.diff-pane')
  changePreferences({ ...preferences.value, diffPaneOpen: !closing })
  if (!closing) track('feature_used', { feature: 'diff_view' })
  if (closing && inPane) closeModal()
}
async function keepLocalMainUpToDate() {
  const { workspaceID, repositoryID } = localMainNotice.value
  localMainNotice.value = null
  await action('KeepLocalMainUpToDate', workspaceID, repositoryID)
}
function dismissLocalMainNotice() {
  const { workspaceID } = localMainNotice.value
  localMainNotice.value = null
  action('DismissLocalMainNotice', workspaceID)
}
function openGitSettings() {
  localMainNotice.value = null
  openModal('settings')
  settingsSection.value = 'Source Control'
  settingsFocus.value = 'keepLocalMainUpdated'
}
function closeModal() {
  settingsSection.value = ''
  settingsFocus.value = ''
  modal.value = ''
  formError.value = ''
  nextTick(() => {
    if (!modal.value)
      document.querySelector('.terminal-pane:not([style*="display: none"]) .xterm-helper-textarea')?.focus()
  })
}
async function select(p, dest) {
  globalView.value = ''
  menu.value = null
  const file = openedFiles.value.find((file) => file.id === dest && file.workspaceID === p.id)
  if (file) return selectFile(file)
  activeFileID.value = ''
  const state = await action('Select', p.id, dest)
  if (gitHubViews.includes(dest)) visitedGitHub.value.add(p.id + ':' + dest)
  const sess = p.sessions.find((s) => s.id === dest)
  if (sess) {
    visitedTerminals.value.add(sess.id)
    if (
      sess.restored &&
      sess.interfaceMode !== 'chat' &&
      (!sess.hasLaunched || sess.agentSessionID || isTerminal(sess))
    )
      await start(sess, false)
  }
  return state
}
async function openBoard() {
  activeFileID.value = ''
  menu.value = null
  const target = workspace.value || appState.value.workspaces[0]
  if (target) await action('Select', target.id, 'board')
  globalView.value = 'board'
}
async function start(sess, newConversation) {
  busy.value = true
  try {
    await call('StartSession', sess.id, newConversation, 100, 32)
    terminalVersions.value[sess.id] = (terminalVersions.value[sess.id] || 0) + 1
    visitedTerminals.value.add(sess.id)
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
  }
}
// A running session stops and resumes its conversation in the other interface, or with another model.
const switchInterface = (sess, mode) => restartWith(sess, () => call('SetSessionMode', sess.id, mode))
const changeModel = (sess, { model, effort }) =>
  restartWith(sess, () => call('SetSessionModel', sess.id, model, effort))
// A rejected change still resumes the session it stopped.
async function restartWith(sess, change) {
  let stopped = false
  busy.value = true
  try {
    if (sess.running) {
      apply(await call('StopSession', sess.id))
      stopped = true
    }
    apply(await change())
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
  }
  if (stopped) await start(sess, false)
}
async function chooseFolder() {
  try {
    const result = await call('ChooseFolder')
    if (result) {
      directory.value = result
      if (!workspaceName.value.trim()) workspaceName.value = result.split('/').filter(Boolean).at(-1)
    }
  } catch (e) {
    formError.value = String(e)
  }
}
async function createWorkspace() {
  busy.value = true
  try {
    apply(await call('CreateWorkspace', workspaceName.value, directory.value, workspaceDescription.value))
    closeModal()
    await detectAll()
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = false
  }
}
async function createSession(
  agent,
  prompt = '',
  createWorktree = false,
  name = '',
  // The item a Work on or Review session comes from.
  workItem = null,
  model = '',
  effort = '',
  profileID = (modalWorkspace.value || workspace.value)?.profileID || '',
  branch = '',
  base = '',
  // Empty starts in the repository New Session chose last.
  repositoryID = '',
  interfaceMode = '',
) {
  busy.value = true
  try {
    const state = apply(
      await call(
        'CreateSession',
        modalWorkspace.value?.id || workspace.value.id,
        repositoryID,
        agent,
        name,
        prompt,
        createWorktree,
        workItem,
        model,
        effort,
        profileID,
        branch,
        base,
        interfaceMode,
      ),
    )
    visitedTerminals.value.add(state.workspaces.find((p) => p.id === state.selectedWorkspaceID).selectedSessionID)
    closeModal()
  } catch (e) {
    formError.value = String(e)
    offerGitInit.value = needsGitRepository(e) || !worktreeAvailable.value
  } finally {
    busy.value = false
  }
}
async function createDoc() {
  busy.value = true
  try {
    const state = apply(
      await call(
        'CreateDoc',
        modalWorkspace.value.id,
        sessionRepositoryID.value,
        sessionAgent.value,
        docName.value,
        sessionProfileID.value,
      ),
    )
    visitedTerminals.value.add(state.workspaces.find((p) => p.id === state.selectedWorkspaceID).selectedSessionID)
    closeModal()
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = false
  }
}
async function createDeck() {
  busy.value = true
  try {
    const state = apply(
      await call(
        'CreateDeck',
        modalWorkspace.value.id,
        sessionRepositoryID.value,
        sessionAgent.value,
        deckName.value,
        sessionProfileID.value,
      ),
    )
    visitedTerminals.value.add(state.workspaces.find((p) => p.id === state.selectedWorkspaceID).selectedSessionID)
    closeModal()
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = false
  }
}
async function createRemoteSession() {
  busy.value = true
  try {
    const state = apply(
      await call(
        'CreateRemoteSession',
        modalWorkspace.value?.id || workspace.value.id,
        sessionRepositoryID.value,
        sessionAgent.value,
        '',
        sessionHost.value,
        remoteDirectory.value,
        '',
        '',
      ),
    )
    visitedTerminals.value.add(state.workspaces.find((p) => p.id === state.selectedWorkspaceID).selectedSessionID)
    closeModal()
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = false
  }
}
// Only on request: the session options stay as chosen, and the worktree still needs a first commit.
async function initializeGit() {
  if (busy.value) return
  busy.value = initializingGit.value = true
  try {
    apply(await call('InitializeGitRepository', modalWorkspace.value.id, sessionRepositoryID.value))
    formError.value = ''
    offerGitInit.value = false
    gitInitialized.value = true
    // Initializing here means the user wants a worktree, so offer it again as the note describes.
    worktreeAvailable.value = newWorktree.value = true
    loadWorktreeBranches(modalWorkspace.value.id, sessionRepositoryID.value)
    // The button goes away, so keep keyboard focus inside the dialog.
    nextTick(() => document.querySelector('#session-repository, #session-agent')?.focus())
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = initializingGit.value = false
  }
}
async function newTerminal(p) {
  menu.value = null
  sessionWorkspaceID.value = p.id
  await createSession('terminal')
  if (formError.value) {
    error.value = formError.value
    formError.value = ''
  }
}
// A new Browser view starts empty, with its address field focused.
function newBrowser(p, address = '') {
  menu.value = null
  globalView.value = ''
  activeFileID.value = ''
  return action('CreateBrowser', p.id, address)
}
async function closeBrowser(b) {
  menu.value = null
  if (await action('CloseBrowser', b.id)) delete browserStates.value[b.id]
}
function browserMenu(event, p, b) {
  event.preventDefault()
  const rect = event.currentTarget.getBoundingClientRect()
  menu.value = {
    kind: 'browser',
    workspace: p,
    browser: b,
    x: Math.min(event.clientX ?? rect.left, innerWidth - 230),
    y: Math.min(event.clientY ?? rect.bottom, innerHeight - 200),
  }
}
function browserMoveIndex(p, b, step) {
  const rows = workspaceSidebarRows(withOpenedFiles(p))
  const from = rows.findIndex((row) => row.id === b.id)
  if (from < 0) return -1
  if (sidebarCanReorder.value && (preferences.value.arcMode || sidebarGroupBy.value === 'project'))
    return rows[from + step] ? from + step : -1
  const browsers = rows.filter((row) => row.browser)
  const neighbor = browsers[browsers.indexOf(rows[from]) + step]
  return rows.indexOf(neighbor)
}
function moveBrowser(p, b, step) {
  menu.value = null
  const index = browserMoveIndex(p, b, step)
  if (index >= 0) moveSidebarRow(p, b.id, index)
}
const browserURL = (b) => browserStates.value[b.id]?.url || b.url || ''
// Pages open only http(s) here; other addresses go to the app the system chooses for them.
function openExternally(url) {
  menu.value = null
  if (!url) return
  if (preview) window.open(url, '_blank', 'noopener,noreferrer')
  else call('OpenURL', url).catch((e) => (error.value = String(e)))
}
function onBrowserEvent(e) {
  if (e.kind === 'popup') {
    const p = appState.value.workspaces.find((p) => p.browsers?.some((b) => b.id === e.id))
    if (p) newBrowser(p, e.url)
    return
  }
  browserEvent(browserStates.value, e)
}
// item is the detail Work Items or Reviews shows; its provider writes the session's task.
function workOn(item, choice = {}) {
  const repositoryID = executionRepository(workspace.value, item, choice.repositoryID)
  if (!repositoryID) {
    error.value = 'Choose an execution repository.'
    return
  }
  const { name, reference } = workItemSession(item)
  return startWorkItemSession(reference, repositoryID, item.prompt, name, choice)
}
// Like Review, this only starts a new session; it never types into an existing one. The
// conflict carries the reference to the pull request that the Store gives it.
function resolveConflicts(conflict, choice = {}) {
  const task = conflictTask(conflict)
  const reference = { ...conflict.reference, title: `Resolve conflicts ${conflict.title || ''}` }
  return startWorkItemSession(reference, conflict.repositoryID, task.prompt, task.name, choice)
}
async function startWorkItemSession(reference, repositoryID, prompt, name, choice) {
  if (busy.value) return
  sessionWorkspaceID.value = workspace.value.id
  await createSession(
    choice.agent || workspaceAgent(workspace.value, preferences.value),
    prompt,
    true,
    name,
    reference,
    choice.model,
    choice.effort,
    choice.profileID,
    choice.branch || '',
    '',
    repositoryID,
  )
  if (formError.value) {
    error.value = formError.value
    formError.value = ''
  }
}
function edit(id, name, kind, description = '', emoji = '', profileID = '', agent = '') {
  workspaceProfileID.value = profileID
  workspaceAgentID.value = agent
  renameID.value = id
  renameValue.value = name
  renameKind.value = kind
  workspaceDescription.value = description
  workspaceEmoji.value = emoji
  if (kind === 'Workspace') {
    openSettings('workspace:' + id)
    return
  }
  openModal('rename')
  nextTick(() => document.querySelector('.rename-dialog input[autofocus]')?.select())
}
function editWorkspaceSettings(p) {
  if (busy.value) return
  edit(p.id, p.name, 'Workspace', p.description || '', p.emoji || '', p.profileID || '', p.defaultAgent || '')
}
// Serialize workspace edits so rapid changes cannot apply older state last.
let workspaceSettingsSave = Promise.resolve()
function saveWorkspaceSettings(field = 'details') {
  const id = renameID.value
  const name = renameValue.value.trim()
  if (field === 'details' && !name) {
    formError.value = 'Workspace name is required.'
    return
  }
  const method = field === 'profile' ? 'SetWorkspaceProfile' : field === 'agent' ? 'SetWorkspaceAgent' : 'EditWorkspace'
  const args =
    field === 'profile'
      ? [id, workspaceProfileID.value]
      : field === 'agent'
        ? [id, workspaceAgentID.value]
        : [id, name, workspaceDescription.value, workspaceEmoji.value]
  formError.value = ''
  workspaceSettingsSave = workspaceSettingsSave.then(async () => {
    try {
      apply(await call(method, ...args))
    } catch (e) {
      error.value = String(e)
    }
  })
}
async function rename() {
  if (busy.value || !renameValue.value.trim()) return
  busy.value = true
  try {
    let state = await (renameKind.value === 'Workspace'
      ? call('EditWorkspace', renameID.value, renameValue.value, workspaceDescription.value, workspaceEmoji.value)
      : call(renameKind.value === 'Scratchpad' ? 'RenameScratchpad' : 'Rename', renameID.value, renameValue.value))
    const edited = state.workspaces?.find((p) => p.id === renameID.value)
    if (renameKind.value === 'Workspace' && edited && (edited.profileID || '') !== workspaceProfileID.value)
      state = await call('SetWorkspaceProfile', renameID.value, workspaceProfileID.value)
    if (renameKind.value === 'Workspace' && edited && (edited.defaultAgent || '') !== workspaceAgentID.value)
      state = await call('SetWorkspaceAgent', renameID.value, workspaceAgentID.value)
    apply(state)
    if (modal.value !== 'settings') closeModal()
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = false
  }
}
function scratchpadMenu(event, p) {
  event.preventDefault()
  const rect = event.currentTarget.getBoundingClientRect()
  menu.value = {
    kind: 'scratchpad',
    workspace: p,
    x: Math.min(event.clientX ?? rect.left, innerWidth - 230),
    y: Math.min(event.clientY ?? rect.bottom, innerHeight - 200),
  }
}
function deleteScratchpad(p) {
  scratchpadWorkspaceID.value = p.id
  openModal('deleteScratchpad')
}
// Add Repository adds a local folder; removing one keeps the folder and needs its sessions closed.
async function addRepository(p) {
  menu.value = null
  const fail = (e) => (modal.value === 'rename' ? (formError.value = String(e)) : (error.value = String(e)))
  try {
    const folder = await call('ChooseFolder')
    if (!folder) return
    apply(await call('AddRepository', p.id, folder))
  } catch (e) {
    fail(e)
  }
}
async function removeRepository(p, repo) {
  try {
    apply(await call('RemoveRepository', p.id, repo.id))
  } catch (e) {
    formError.value = String(e)
  }
}
const repositorySessionCount = (p, repo) => p.sessions.filter((s) => s.repositoryID === repo.id).length
const editedWorkspace = computed(() =>
  renameKind.value === 'Workspace' ? appState.value.workspaces.find((p) => p.id === renameID.value) : null,
)
function removeWorkspace(p) {
  removalWorkspaceID.value = p.id
  openModal('removeWorkspace')
}
async function confirmRemoveWorkspace() {
  const p = removalWorkspace.value
  if (!p || busy.value) return
  busy.value = true
  try {
    apply(await call('RemoveWorkspace', p.id))
    for (const view of gitHubViews) visitedGitHub.value.delete(p.id + ':' + view)
    for (const sess of p.sessions) {
      visitedTerminals.value.delete(sess.id)
      delete terminalVersions.value[sess.id]
    }
    closeModal()
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = false
  }
}
async function confirmDeleteScratchpad() {
  busy.value = true
  try {
    scratchpadDrafts.delete(scratchpadWorkspaceID.value)
    apply(await call('DeleteScratchpad', scratchpadWorkspaceID.value))
    closeModal()
  } catch (e) {
    formError.value = String(e)
  } finally {
    busy.value = false
  }
}
function sessionMenu(event, p, sess) {
  event.preventDefault()
  const rect = event.currentTarget.getBoundingClientRect()
  menu.value = {
    kind: 'session',
    workspace: p,
    session: sess,
    x: Math.min(event.clientX ?? rect.left, innerWidth - 230),
    y: Math.min(event.clientY ?? rect.bottom, innerHeight - 330),
  }
}
function workspaceMenu(event, p, kind) {
  const rect = event.currentTarget.getBoundingClientRect()
  menu.value = {
    kind,
    workspace: p,
    x: Math.min(rect.left, innerWidth - 230),
    y: Math.min(
      rect.bottom + 3,
      innerHeight -
        (kind === 'workspace'
          ? 230 + appState.value.profiles.length * 30 + (appState.value.profiles.length ? 70 : 0)
          : 150),
    ),
  }
}
// Signing in runs in a terminal session; Settings closes so the user can complete it there.
function loggingIn(state) {
  apply(state)
  visitedTerminals.value.add(state.workspaces.find((p) => p.id === state.selectedWorkspaceID).selectedSessionID)
  closeModal()
}
function messages(p, sess) {
  sessionID.value = sess.id
  sessionWorkspaceID.value = p.id
  openModal('messages')
}
function openInbox() {
  const pending = (sess) =>
    appState.value.runs.some((r) => r.toSessionID === sess.id && ['queued', 'needsAttention'].includes(r.status))
  const sessions = appState.value.workspaces.flatMap((p) => p.sessions.map((sess) => ({ p, sess })))
  const target =
    sessions.find(({ sess }) => sess.id === session.value?.id && pending(sess)) ||
    sessions.find(({ sess }) => pending(sess))
  if (target) messages(target.p, target.sess)
}
async function closeSession(p, sess) {
  menu.value = null
  sessionID.value = sess.id
  sessionWorkspaceID.value = p.id
  removeWorktree.value = preferences.value.confirmSessionClose && !sess.adoptedDirectory && !sess.ownedWorktreeShared
  if (preferences.value.confirmSessionClose) openModal('close')
  else await confirmClose()
}
async function confirmClose() {
  const id = sessionID.value
  const result = await action('CloseSession', id, removeWorktree.value && !modalSession.value?.ownedWorktreeShared)
  if (result) {
    visitedTerminals.value.delete(id)
    closeModal()
  }
}
let scratchpadQueue = Promise.resolve(true)
// Saves queued from one editor share a base revision; each successful save forwards it.
const scratchpadForwards = new Map()
// Edits rejected after their editor closed reopen in the editor instead of being lost.
const scratchpadDrafts = new Map()
async function saveScratchpad(id, text, base) {
  let revision = base.revision
  const p = appState.value.workspaces.find((p) => p.id === id)
  if (!p?.hasScratchpad) return true
  p.scratchpadText = text
  scratchpadQueue = scratchpadQueue
    .then(() => {
      while (scratchpadForwards.has(id + ':' + revision)) revision = scratchpadForwards.get(id + ':' + revision)
      return call('SaveScratchpad', id, text, revision)
    })
    .then((saved) => {
      if (saved !== revision) scratchpadForwards.set(id + ':' + revision, saved)
      const current = appState.value.workspaces.find((p) => p.id === id)
      if (current && saved > (current.scratchpadRevision || 0)) current.scratchpadRevision = saved
      return true
    })
    .catch(async (e) => {
      if (!appState.value.workspaces.find((p) => p.id === id)?.hasScratchpad) return true
      // An agent changed the Scratchpad first. The editor reconciles with the stored text.
      if (!String(e).includes('changed since it was read')) error.value = String(e)
      else {
        if (scratchpadView.value?.workspaceID !== id) scratchpadDrafts.set(id, { text, base })
        apply(await call('State').catch(() => null))
      }
      return false
    })
  return scratchpadQueue
}
function requestQuit(state) {
  if (state?.workspaces) apply(state)
  if (quitting.value || modal.value === 'quit') return
  if (preferences.value.confirmQuit && activeSessionCount.value) {
    openModal('quit')
    return
  }
  finishQuit()
}
async function finishQuit(stopSessions = false) {
  if (quitting.value) return
  quitting.value = true
  try {
    const draft = scratchpadView.value?.takeDraft()
    if (draft && !(await saveScratchpad(draft.id, draft.text, draft.base))) return
    if (!(await scratchpadQueue)) return
    await preferenceQueue
    await telemetryRequest
    await call('ConfirmQuit', stopSessions)
  } catch (e) {
    error.value = String(e)
  } finally {
    quitting.value = false
  }
}

let preferenceQueue = Promise.resolve()
function changePreferences(value) {
  appState.value.preferences = { ...value }
  preferencePending++
  preferenceQueue = preferenceQueue
    .then(() => call('SetPreferences', value))
    .catch((e) => (error.value = String(e)))
    .finally(() => preferencePending--)
}
// The dialog shows the check's progress and result; automatic checks only update the status bar.
function checkForUpdates() {
  openModal('update')
  call('CheckForUpdates')
    .then((status) => (updateStatus.value = status))
    .catch((e) => (error.value = String(e)))
}
// Install When I Quit stages the verified update; Install and Restart then quits through the
// normal flow, which settles pending writes before Go stops sessions and swaps the app.
async function installUpdate(restart) {
  const version = updateStatus.value?.available?.version
  let status
  try {
    status = await call('InstallUpdate', version, restart)
  } catch (e) {
    error.value = String(e)
    return
  }
  updateStatus.value = status
  if (status.staged !== version) return
  closeModal()
  if (restart) finishQuit()
}
function skipUpdate(version) {
  changePreferences({ ...preferences.value, skippedUpdate: version })
  closeModal()
}
// Turning Beta on or off changes which releases count, so check again once it is saved.
watch(
  () => preferences.value.betaUpdates,
  (_, previous) => {
    if (previous === undefined || !updateStatus.value?.supported) return
    preferenceQueue
      .then(() => call('CheckForUpdates'))
      .then((status) => (updateStatus.value = status))
      .catch(() => {})
  },
)
// Long menus move up to stay inside the window.
watch(menu, async (value) => {
  openInMenu.value = null
  if (value) {
    await nextTick()
    const el = document.querySelector('.context-menu')
    const overflow = (el?.getBoundingClientRect().bottom || 0) - (innerHeight - 8)
    if (overflow > 0) value.y = Math.max(8, value.y - overflow)
    el?.querySelector('button:not(:disabled)')?.focus()
  }
})
// Apps can be installed while Orchestra is in the background, so the list is read on focus too,
// at most every 30 seconds.
const openInApps = ref([])
let openInAppsRead = 0
async function loadOpenInApps() {
  if (Date.now() - openInAppsRead < 30000) return
  openInAppsRead = Date.now()
  try {
    openInApps.value = (await call('OpenInApps')) || []
  } catch (e) {
    console.warn('Could not list apps: ' + e)
  }
}
// Favicons in a workspace's first repository replace the folder symbol when it has no emoji. They are
// read when workspaces are added or their first repository changes, and on focus at most every 30 seconds.
const workspaceIcons = ref({})
let workspaceIconsRead = 0
async function loadWorkspaceIcons(force) {
  if (force !== true && Date.now() - workspaceIconsRead < 30000) return
  workspaceIconsRead = Date.now()
  try {
    workspaceIcons.value = (await call('WorkspaceIcons')) || {}
  } catch (e) {
    console.warn('Could not read workspace icons: ' + e)
  }
}
watch(
  () => appState.value.workspaces?.map((p) => p.id + '\0' + repositories(p)[0]?.directory).join('\n'),
  () => loadWorkspaceIcons(true),
)
// Go resolves the folder from the session; the app used becomes the Open in button's default.
async function openIn(sess, app) {
  menu.value = null
  try {
    await call('OpenSessionIn', sess.id, app)
    if (preferences.value.openInApp !== app) changePreferences({ ...preferences.value, openInApp: app })
  } catch (e) {
    error.value = String(e)
  }
}
// Each session's chat or terminal, so a slide comment can go to its prompt.
const promptViews = {}
function promptView(sess, view) {
  if (view) promptViews[sess.id] = view
  else delete promptViews[sess.id]
}
// A chat keeps the comment in its draft; a terminal prompt needs the running agent.
function addToPrompt(sess, text) {
  const view = promptViews[sess.id]
  if (!view || (sess.interfaceMode !== 'chat' && !sess.running) || !view.insert(text))
    error.value = 'Start the session to add the comment to its prompt.'
}
function copyPath(p, sess) {
  menu.value = null
  copy(sessionPath(p, sess)).catch((e) => (error.value = String(e)))
}
// The submenu opens beside its item, on the left when the right side has no room, and stays in the window.
async function showOpenInMenu(event, focus) {
  const rect = event.currentTarget.getBoundingClientRect()
  if (!openInMenu.value) {
    openInMenu.value = { x: rect.right + 2, y: rect.top - 5 }
    await nextTick()
  }
  const el = document.querySelector('.open-in-submenu')
  if (!el) return
  const width = el.offsetWidth,
    height = el.offsetHeight
  openInMenu.value = {
    x: rect.right + 2 + width <= innerWidth - 8 ? rect.right + 2 : Math.max(8, rect.left - width - 2),
    y: Math.max(8, Math.min(rect.top - 5, innerHeight - height - 8)),
  }
  if (focus) el.querySelector('button')?.focus()
}
function hideOpenInMenu(restoreFocus) {
  openInMenu.value = null
  if (restoreFocus) document.querySelector('.open-in-item')?.focus()
}
// Moving to another item of the session menu closes the submenu.
function contextMenuKeys(event) {
  if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) openInMenu.value = null
  menuKeys(event)
}
function closeOpenInMenuFrom(event) {
  const item = event.target.closest('button')
  if (item && !item.classList.contains('open-in-item')) openInMenu.value = null
}
function openInMenuKeys(event) {
  if (event.key === 'Escape' || event.key === 'ArrowLeft') {
    event.preventDefault()
    event.stopPropagation()
    hideOpenInMenu(true)
  } else {
    event.stopPropagation()
    menuKeys(event)
  }
}
let unsubs = [],
  resizeCleanup
// Store owns persisted sidebar order; pointer dragging only previews it.
function orderOf(kind, group) {
  const p = appState.value.workspaces.find((p) => p.id === group)
  return (kind === 'workspace' ? appState.value.workspaces : p ? workspaceSidebarOrder(p) : []).map((item) => item.id)
}
function move(kind, id, index, group) {
  if (kind === 'workspace') return action('MoveWorkspace', id, index)
  const order = orderOf(kind, group).filter((item) => item !== id)
  order.splice(index, 0, id)
  return action('SetSidebarOrder', group, order)
}
function moveBy(kind, group, id, step) {
  menu.value = null
  const ids = orderOf(kind, group),
    index = ids.indexOf(id) + step
  if (index >= 0 && index < ids.length) move(kind, id, index, group)
}
function dragSidebar(event) {
  const start = event.clientX,
    width = sidebarWidth.value
  const move = (e) => {
    appState.value.preferences.sidebarWidth = Math.max(220, Math.min(400, width + e.clientX - start))
  }
  const stop = () => {
    removeEventListener('pointermove', move)
    removeEventListener('pointerup', stop)
    changePreferences({ ...preferences.value })
    resizeCleanup = null
  }
  addEventListener('pointermove', move)
  addEventListener('pointerup', stop)
  resizeCleanup = stop
}
function keys(event) {
  if (event.key === 'Escape') {
    menu.value = null
    if (modal.value === 'settings') closeModal()
    else if (!modal.value) error.value = ''
    return
  }
  if (!event.metaKey && !event.ctrlKey) return
  if (preview && event.key.toLowerCase() === 'q') {
    event.preventDefault()
    requestQuit()
    return
  }
  const id = appCommand(event)
  if (id) {
    event.preventDefault()
    command(id)
  }
}
async function detectAll() {
  await Promise.allSettled(appState.value.workspaces.map((p) => action('DetectRepository', p.id)))
}
watch(
  currentDestination,
  (value) => {
    if (gitHubViews.includes(value) && workspace.value) visitedGitHub.value.add(workspace.value.id + ':' + value)
    if (session.value && (!session.value.restored || session.value.interfaceMode === 'chat'))
      visitedTerminals.value.add(session.value.id)
  },
  { immediate: true },
)
onMounted(async () => {
  unsubs = [
    on('state', apply),
    on('command', command),
    on('browser', onBrowserEvent),
    on('quit-request', requestQuit),
    on('update', (status) => (updateStatus.value = status)),
    on('local-main-behind', (notice) => (localMainNotice.value = notice)),
    on('bot', applyBotProfile),
  ]
  addEventListener('keydown', keys)
  addEventListener('focus', readBot)
  addEventListener('focus', loadCustomThemes)
  addEventListener('focus', applyTranslucency)
  addEventListener('focus', loadOpenInApps)
  addEventListener('focus', loadWorkspaceIcons)
  loadOpenInApps()
  call('BrowserSupported')
    .then((value) => (browserSupported.value = value))
    .catch(() => {})
  try {
    setSystemPalettes(await call('SystemPalettes'))
    await loadCustomThemes()
    apply(await call('State'))
    call('BotState')
      .then(applyBotProfile)
      .catch(() => {})
    call('UpdateStatus')
      .then((status) => (updateStatus.value = status))
      .catch(() => {})
    telemetryStatus.value = await call('TelemetryStatus')
    await detectAll()
    const initialView = startupDestination(workspace.value, preferences.value)
    if (initialView) await select(workspace.value, initialView)
    if (gitHubViews.includes(currentDestination.value) && workspace.value)
      visitedGitHub.value.add(workspace.value.id + ':' + currentDestination.value)
  } catch (e) {
    error.value = String(e)
  } finally {
    loading.value = false
  }
})
// Preferences update optimistically; backend serializes writes and publishes the same values.
let preferencePending = 0
onBeforeUnmount(() => {
  unsubs.forEach((fn) => fn?.())
  removeEventListener('keydown', keys)
  removeEventListener('focus', loadCustomThemes)
  removeEventListener('focus', readBot)
  removeEventListener('focus', applyTranslucency)
  removeEventListener('focus', loadOpenInApps)
  removeEventListener('focus', loadWorkspaceIcons)
  resizeCleanup?.()
})
</script>
<template>
  <div
    class="app-shell"
    :class="{
      'chrome-over-overlay': modal === 'command',
      translucent,
      'rounded-viewport': preferences.roundedViewport,
      'full-width-pages': preferences.fullWidthPages,
      'native-titlebar': !mac,
      'has-usage-consent': !loading && !preferences.telemetryChoiceMade,
    }"
    :style="{
      ...appearance,
      colorScheme: shownPreferences.appearance,
      '--sidebar-width': sidebarWidth + 'px',
      '--ui-font-scale': { smaller: 0.85, small: 0.925, large: 1.1, larger: 1.2 }[preferences.uiFontSize] || 1,
    }"
    :data-appearance="shownPreferences.appearance"
    :data-theme="preferences.theme"
    @pointerdown="menu = null"
  >
    <aside
      v-show="!sidebarHidden && modal !== 'settings'"
      class="sidebar"
      :class="{ 'arc-sidebar': preferences.arcMode }"
    >
      <div class="sidebar-titlebar" data-wails-drag>
        <span v-if="preview" class="preview-label">Visual preview</span
        ><button
          class="icon-button sidebar-toggle"
          aria-label="Hide Sidebar"
          title="Hide Sidebar"
          @click="toggleSidebar"
        >
          <Icon name="sidebar.left" :size="16" />
        </button>
      </div>
      <nav class="sidebar-global" aria-label="Global navigation">
        <button
          v-if="!preferences.hideSearch"
          class="sidebar-row command-search-row"
          aria-label="Search"
          title="Search"
          @click="openModal('command', workspace, 'goto')"
        >
          <Icon name="magnifyingglass" :size="15" /><span>Search</span><kbd>{{ shortcutLabel('⌘K') }}</kbd>
        </button>
        <button
          v-if="!preferences.hideAutomations"
          class="sidebar-row"
          :class="{ selected: globalView === 'automations' }"
          :aria-current="globalView === 'automations' ? 'page' : undefined"
          @click="openAutomations"
        >
          <Icon name="bot" :size="15" /><span>Automations</span>
        </button>
        <button
          v-if="!preferences.hideBoard"
          class="sidebar-row"
          :class="{ selected: globalView === 'board' || currentDestination === 'board' }"
          :aria-current="globalView === 'board' || currentDestination === 'board' ? 'page' : undefined"
          @click="openBoard"
        >
          <Icon name="board" :size="15" /><span>Board</span>
        </button>
        <button
          v-if="!preferences.hideBot"
          class="sidebar-row"
          :class="{ selected: globalView === 'bot' }"
          :aria-current="globalView === 'bot' ? 'page' : undefined"
          :aria-label="botProfile.unread ? `${botProfile.name}, unread reply` : undefined"
          @click="openBot"
        >
          <img v-if="sidebarBotMascot.image" class="sidebar-bot-mascot" :src="sidebarBotMascot.image" alt="" />
          <Icon
            v-else
            name="bot.message"
            :size="15"
            :style="botProfile.color ? { color: botProfile.color } : undefined"
          /><span class="truncate">{{ botProfile.name }}</span
          ><i v-if="botProfile.unread" class="bot-unread" :style="botColorStyle(botProfile.color)" aria-hidden="true" />
        </button>
      </nav>
      <div v-if="!preferences.arcMode" class="sidebar-heading">
        <strong>Workspaces</strong
        ><span class="sidebar-heading-actions"
          ><SidebarGrouping :value="sidebarGroupBy" @change="chooseSidebarGrouping" /><button
            class="icon-button"
            aria-label="New Workspace"
            title="New Workspace"
            @click="openModal('workspace')"
          >
            <Icon name="plus" :size="16" /></button
        ></span>
      </div>
      <div class="sidebar-workspaces" :class="{ 'workspace-list': !preferences.arcMode }">
        <component
          :is="preferences.arcMode ? ArcWorkspacePager : SidebarList"
          :items="sidebarSections"
          :selected-id="sidebarWorkspaces[0]?.id"
          handle=".workspace-title"
          kind="workspace-sort-list"
          :reorder="(id, index) => move('workspace', id, index)"
          :select-workspace="preferences.arcMode ? (p) => select(p, 'workspace') : undefined"
          :create-workspace="preferences.arcMode ? () => openModal('workspace') : undefined"
          :open-settings="preferences.arcMode ? () => openModal('settings') : undefined"
          ><template #default="{ item: p }"
            ><section class="workspace-group" :class="{ 'all-workspaces': p.grouped }">
              <div v-if="!p.grouped" class="workspace-heading">
                <button
                  class="workspace-title"
                  :title="
                    [
                      p.description,
                      repositories(p)
                        .map((r) => r.directory)
                        .join('\n'),
                    ]
                      .filter(Boolean)
                      .join('\n\n')
                  "
                  @click="select(p, 'workspace')"
                >
                  <span v-if="p.emoji" class="workspace-emoji" aria-hidden="true">{{ p.emoji }}</span
                  ><img
                    v-else-if="workspaceIcons[p.id]"
                    class="workspace-icon"
                    :src="workspaceIcons[p.id]"
                    alt=""
                  /><Icon v-else :name="p.isExpanded ? 'folder' : 'folder.fill'" :size="16" /><span>{{
                    p.name
                  }}</span></button
                ><button
                  v-if="!preferences.arcMode"
                  class="icon-button hover-control"
                  :aria-label="(p.isExpanded ? 'Collapse ' : 'Expand ') + p.name"
                  @click="action('ToggleWorkspace', p.id)"
                >
                  <Icon :name="p.isExpanded ? 'chevron.down' : 'chevron.right'" :size="9" /></button
                ><span class="spacer" /><button
                  class="icon-button hover-control"
                  :aria-label="'Options for ' + p.name"
                  @pointerdown.stop
                  @click.stop="workspaceMenu($event, p, 'workspace')"
                >
                  <Icon name="ellipsis" /></button
                ><SidebarGrouping
                  v-if="preferences.arcMode"
                  class="hover-control"
                  :value="sidebarGroupBy"
                  arc-mode
                  @change="chooseSidebarGrouping"
                /><button
                  class="icon-button hover-control"
                  :aria-label="'Add to ' + p.name"
                  @pointerdown.stop
                  @click.stop="workspaceMenu($event, p, 'add')"
                >
                  <Icon name="plus" :size="14" />
                </button>
              </div>
              <div v-if="preferences.arcMode || p.grouped || p.isExpanded" class="workspace-children">
                <SidebarList
                  :items="sidebarRows(p)"
                  handle=".session-row,.scratchpad-row,.session-folder-row,.github-view-row,.browser-row,.file-row"
                  kind="session-sort-list"
                  :reorder="sidebarCanReorder && !p.grouped ? (id, index) => moveSidebarRow(p, id, index) : undefined"
                  ><template #default="{ item: sess }"
                    ><div v-if="sess.groupHeader" class="sidebar-group-heading" role="heading" aria-level="3">
                      <Icon v-if="sess.by === 'pr'" :name="stateIcons[sess.group] || 'circle.slash'" :size="12" /><i
                        v-else
                        class="stage-dot"
                        :class="sess.group"
                        aria-hidden="true"
                      /><span class="truncate">{{ sess.name }}</span
                      ><span class="sidebar-item-count"
                        >{{ sess.count
                        }}<span class="visually-hidden">{{ sess.count === 1 ? ' session' : ' sessions' }}</span></span
                      >
                    </div>
                    <button
                      v-else-if="sess.view"
                      class="sidebar-row github-view-row"
                      :class="{ selected: workspace?.id === p.id && currentDestination === sess.id }"
                      @click="select(p, sess.id)"
                    >
                      <Icon :name="gitHubView(sess.id).icon" :size="15" /><span class="truncate">{{
                        gitHubView(sess.id).name
                      }}</span>
                      <span
                        v-if="preferences.showWorkItemCounts && gitHubCounts[p.id + ':' + sess.id] != null"
                        class="sidebar-item-count"
                        >{{ gitHubCounts[p.id + ':' + sess.id] }}</span
                      ></button
                    ><button
                      v-else-if="sess.folderHeader"
                      class="sidebar-row session-folder-row"
                      :aria-expanded="!sess.collapsed"
                      :title="sess.name"
                      @click="action('ToggleSessionFolder', sess.id)"
                      @contextmenu="folderMenu($event, p, sess)"
                      @keydown.shift.f10.prevent="folderMenu($event, p, sess)"
                    >
                      <Icon :name="sess.collapsed ? 'chevron.right' : 'chevron.down'" :size="9" />
                      <Icon :name="sess.collapsed ? 'folder.fill' : 'folder'" :size="15" />
                      <span class="truncate">{{ sess.name }}</span>
                      <span class="sidebar-item-count">{{
                        p.sessions.filter((session) => session.folderID === sess.id).length
                      }}</span></button
                    ><button
                      v-else-if="sess.scratchpad"
                      class="sidebar-row scratchpad-row"
                      :class="{ selected: workspace?.id === p.id && currentDestination === 'scratchpad' }"
                      @click="select(p, 'scratchpad')"
                      @contextmenu="scratchpadMenu($event, p)"
                      @keydown.shift.f10.prevent="scratchpadMenu($event, p)"
                    >
                      <Icon name="note.text" :size="15" /><span class="truncate">{{
                        p.scratchpadName || 'Scratchpad'
                      }}</span></button
                    ><template v-else-if="sess.browser">
                      <button
                        v-for="b in [sess.browser]"
                        :key="b.id"
                        class="sidebar-row browser-row"
                        :class="{ selected: workspace?.id === sess.workspace.id && currentDestination === b.id }"
                        :title="browserLabel(b, browserStates[b.id]) + (browserURL(b) ? ' — ' + browserURL(b) : '')"
                        :aria-current="
                          workspace?.id === sess.workspace.id && currentDestination === b.id ? 'page' : undefined
                        "
                        @click="select(sess.workspace, b.id)"
                        @contextmenu="browserMenu($event, sess.workspace, b)"
                        @keydown.shift.f10.prevent="browserMenu($event, sess.workspace, b)"
                      >
                        <span
                          v-if="browserStates[b.id]?.loading"
                          class="spinner browser-spinner"
                          aria-hidden="true"
                        /><Icon v-else name="globe" :size="15" /><span class="session-name"
                          ><span class="truncate">{{ browserLabel(b, browserStates[b.id]) }}</span
                          ><small v-if="browserHost(browserURL(b))" class="truncate">{{
                            browserHost(browserURL(b))
                          }}</small
                          ><span v-if="browserStates[b.id]?.loading" class="visually-hidden">, loading</span></span
                        >
                      </button> </template
                    ><template v-else-if="sess.file">
                      <button
                        v-for="file in [sess.file]"
                        :key="file.id"
                        class="sidebar-row file-row"
                        :class="{ selected: activeFile?.id === file.id }"
                        :title="fileDetail(file, fileWorkspace(p, file))"
                        :aria-current="activeFile?.id === file.id ? 'page' : undefined"
                        @click="selectFile(file)"
                        @contextmenu="fileMenu($event, file)"
                        @keydown.shift.f10.prevent="fileMenu($event, file)"
                      >
                        <Icon name="note.text" :size="15" /><span class="session-name"
                          ><span class="truncate">{{ file.path.split('/').at(-1) }}</span
                          ><small class="truncate">{{
                            worktreeName(fileWorkspace(p, file)?.sessions.find((s) => s.id === file.sessionID)) ||
                            file.path
                          }}</small></span
                        >
                      </button> </template
                    ><template v-else
                      ><template v-for="w in [p.grouped ? sessionWorkspaces.get(sess.id) : p]" :key="w.id"
                        ><button
                          class="sidebar-row session-row"
                          :class="{
                            selected: workspace?.id === w.id && currentDestination === sess.id,
                            'folder-session': !!sess.folderID,
                          }"
                          :title="
                            (repositoryLabel(w, sess) ? repositoryLabel(w, sess) + ' — ' : '') +
                            (worktreeName(sess) ? sessionPath(w, sess) + ' — ' : '') +
                            sess.name +
                            ' — Profile: ' +
                            profileName(appState.profiles, sess.profileID) +
                            ' — ' +
                            (isTerminal(sess)
                              ? sess.restored
                                ? 'Select to start a new shell'
                                : 'Terminal'
                              : sess.restored
                                ? 'Select to start or resume'
                                : activityLabel(sess.activity))
                          "
                          @click="select(w, sess.id)"
                          @contextmenu="sessionMenu($event, w, sess)"
                          @keydown.shift.f10.prevent="sessionMenu($event, w, sess)"
                        >
                          <span class="session-icon"
                            ><span class="session-glyph" :class="{ cut: sessionProfile(appState.profiles, w, sess) }"
                              ><Icon v-if="isTerminal(sess)" name="terminal" :size="12" /><img
                                v-else
                                :src="agentIcon(sess.agent, shownPreferences.appearance)"
                                alt="" /></span
                            ><span
                              v-if="sessionProfile(appState.profiles, w, sess)"
                              class="profile-badge"
                              :class="{ missing: sessionProfile(appState.profiles, w, sess).missing }"
                              role="img"
                              :aria-label="'Profile: ' + sessionProfile(appState.profiles, w, sess).name"
                              :title="sessionProfile(appState.profiles, w, sess).name"
                              >{{ sessionProfile(appState.profiles, w, sess).symbol }}</span
                            ></span
                          ><span class="session-name"
                            ><span
                              ><Icon
                                v-if="sess.deck || sess.doc"
                                class="session-kind"
                                :name="sess.deck ? 'presentation' : 'doc.text'"
                                :size="12"
                              /><span v-if="sess.deck || sess.doc" class="visually-hidden">{{
                                sess.deck ? 'Deck: ' : 'Document: '
                              }}</span
                              >{{ sess.name }}</span
                            ><span v-if="!sess.restored && sess.exitMessage" class="visually-hidden">, ended</span
                            ><small v-if="sess.restored">{{
                              !sess.hasLaunched || isTerminal(sess)
                                ? 'Ready to start'
                                : sess.agentSessionID
                                  ? 'Ready to resume'
                                  : 'Resume unavailable'
                            }}</small
                            ><small v-if="sessionPlace(p, w, sess)" class="truncate">{{
                              sessionPlace(p, w, sess)
                            }}</small></span
                          ><span
                            v-if="
                              appState.runs.filter((r) => r.toSessionID === sess.id && r.status === 'queued').length
                            "
                            class="count unread"
                            >{{
                              appState.runs.filter((r) => r.toSessionID === sess.id && r.status === 'queued').length
                            }}</span
                          ><span
                            v-if="sess.sharedDirectory?.length"
                            class="shared-directory-badge"
                            :title="sharedDirectoryWarning(sess)"
                          >
                            <Icon name="exclamationmark.triangle" :size="13" />
                            <span class="visually-hidden">{{ sharedDirectoryWarning(sess) }}</span>
                          </span>
                          <i v-if="!isTerminal(sess)" class="activity-dot" :class="sess.activity" /></button
                        ><!-- prettier-ignore-attribute @click --><button
                          v-if="sess.statusNeedsSetup"
                          class="status-help"
                          @click="sessionID=sess.id;openModal('status')"
                        >
                          Enable Codex status…
                        </button></template
                      ></template
                    ></template
                  ></SidebarList
                >
              </div>
            </section></template
          ></component
        >
      </div>
      <ArcSpaces
        v-if="preferences.arcMode"
        :workspaces="appState.workspaces"
        :workspace-icons="workspaceIcons"
        :selected-id="sidebarWorkspaces[0]?.id"
        :settings-open="modal === 'settings'"
        :reorder="(id, index) => move('workspace', id, index)"
        @select="select($event, 'workspace')"
        @options="workspaceMenu($event.event, $event.workspace, 'workspace')"
        @settings="openModal('settings')"
        @create="openModal('workspace')"
      />
      <div v-if="!preferences.arcMode" class="sidebar-footer">
        <button class="sidebar-row" :class="{ selected: modal === 'settings' }" @click="openModal('settings')">
          <Icon name="gearshape" :size="14" />Settings
        </button>
      </div>
      <div class="sidebar-resizer" @pointerdown.prevent="dragSidebar" />
    </aside>
    <main
      v-show="modal !== 'settings'"
      class="content"
      :class="{ 'sidebar-hidden': sidebarHidden, 'modal-open': modal }"
    >
      <div class="content-drag" data-wails-drag />
      <button
        v-if="sidebarHidden"
        class="icon-button sidebar-toggle show-sidebar"
        aria-label="Show Sidebar"
        title="Show Sidebar"
        @click="toggleSidebar"
      >
        <Icon name="sidebar.left" :size="16" />
      </button>
      <div class="content-body">
        <div v-if="loading" class="empty-state"><span class="spinner" /></div>
        <Automations
          v-else-if="globalView === 'automations'"
          :state="appState"
          :appearance="shownPreferences.appearance"
          :key="automationsKey"
          @session="select($event.workspace, $event.id)"
          @state="apply"
        />
        <Bot ref="botView" v-else-if="globalView === 'bot'" @settings="openSettings('Bot')" />
        <Board
          v-else-if="globalView === 'board' || currentDestination === 'board'"
          :workspaces="appState.workspaces"
          :current-workspace-id="workspace?.id || ''"
          :appearance="shownPreferences.appearance"
          @select="select($event.workspace, $event.session.id)"
          @create="openModal('session', $event)"
        />
        <div v-else-if="!workspace" class="empty-state">
          <Icon name="folder" :size="48" />
          <h2>No Workspace Selected</h2>
          <p>Create or select a workspace to access its sessions.</p>
          <button class="standard-button" @click="openModal('workspace')">New Workspace</button>
        </div>
        <template v-else
          ><Scratchpad
            ref="scratchpadView"
            v-if="currentDestination === 'scratchpad'"
            :key="workspace.id"
            :workspace="workspace"
            :draft="scratchpadDrafts.get(workspace.id)"
            @vue:mounted="scratchpadDrafts.delete(workspace.id)"
            @save="saveScratchpad"
            @mode="(id, mode) => action('SetScratchpadMode', id, mode)"
          />
          <template v-for="p in appState.workspaces" :key="p.id"
            ><template v-for="view in gitHubViews" :key="view"
              ><div
                v-if="
                  (preferences.showWorkItemCounts || visitedGitHub.has(p.id + ':' + view)) &&
                  (view === 'reviews' ? hasReviews(p) : hasWorkItems(p))
                "
                v-show="workspace?.id === p.id && currentDestination === view"
                class="github-pane"
              >
                <WorkItems
                  :workspace="p"
                  :counts-enabled="preferences.showWorkItemCounts"
                  @count="gitHubCounts[p.id + ':' + view] = $event"
                  :kind="view === 'reviews' ? 'reviews' : 'workItems'"
                  :refresh-interval="preferences.gitHubRefreshInterval"
                  :default-agent="workspaceAgent(p, preferences)"
                  :profiles="appState.profiles"
                  :visible="workspace?.id === p.id && currentDestination === view && !modal"
                  @work="workOn"
                  @resolve="resolveConflicts"
                  @session="(sess) => select(p, sess.id)"
                  @error="error = $event"
                /></div></template
          ></template>
          <div v-if="currentDestination === 'empty'" class="empty-state">
            <Icon name="terminal" :size="48" />
            <h2>No Sessions</h2>
            <p>Choose a repository and an agent to start a session in this workspace.</p>
            <button class="standard-button" @click="openModal('session')">New Session</button>
          </div>
          <BrowserView
            v-if="currentBrowser"
            :key="currentBrowser.id"
            :browser="currentBrowser"
            :live="browserStates[currentBrowser.id]"
            :supported="browserSupported"
            :hidden="Boolean(modal || menu)"
            @external="openExternally"
            @dismiss="(id) => browserStates[id] && (browserStates[id].notice = null)"
          />
          <FileView v-if="activeFile" :file="activeFile" :session="session" @close="closeFile(activeFile)" />
          <div v-if="session?.restored && session.interfaceMode !== 'chat' && !activeFile" class="empty-state">
            <div class="session-tools">
              <SessionInterface :session="session" :busy="busy" @mode="switchInterface(session, $event)" />
              <OpenInButton
                v-if="!preferences.hideOpenInButton"
                :apps="openInApps"
                :last="preferences.openInApp"
                :visible="!modal"
                @open="openIn(session, $event)"
                @copy="copyPath(workspace, session)"
              />
            </div>
            <Icon name="terminal" :size="48" />
            <h2>
              {{
                !session.hasLaunched
                  ? 'Session Ready to Start'
                  : session.agentSessionID
                    ? 'Session Ready to Resume'
                    : 'Conversation Unavailable'
              }}
            </h2>
            <p>
              {{
                !session.hasLaunched
                  ? session.host
                    ? `Start ${session.name} in ${sessionPath(workspace, session)}.`
                    : `Start ${session.name} in ${worktreeName(session) ? 'its worktree (' + worktreeName(session) + ')' : 'the ' + (sessionRepository(workspace, session)?.name || 'repository') + ' folder'}.`
                  : session.host
                    ? `Reconnect ${session.name} on ${sessionPath(workspace, session)}.`
                    : session.agentSessionID
                      ? `Resume ${session.name} in ${worktreeName(session) ? 'its worktree (' + worktreeName(session) + ')' : 'the ' + (sessionRepository(workspace, session)?.name || 'repository') + ' folder'}.`
                      : 'Orchestra could not capture this agent’s conversation ID. Starting again creates a new conversation.'
              }}
            </p>
            <button
              class="standard-button"
              :disabled="busy"
              @click="start(session, session.hasLaunched && !session.agentSessionID && !session.host)"
            >
              {{
                !session.hasLaunched
                  ? 'Start Session'
                  : session.host
                    ? 'Reconnect'
                    : session.agentSessionID
                      ? 'Resume Session'
                      : 'Start New Conversation'
              }}
            </button>
          </div>
        </template>
        <template v-for="p in appState.workspaces" :key="'terminals-' + p.id"
          ><template v-for="sess in p.sessions" :key="sess.id"
            ><section
              v-if="
                (visitedTerminals.has(sess.id) || session?.id === sess.id) &&
                (!sess.restored || sess.interfaceMode === 'chat')
              "
              v-show="workspace?.id === p.id && currentDestination === sess.id"
              class="terminal-pane"
            >
              <div v-if="sess.restored || sess.exitMessage" class="exit-banner">
                <span>{{ sess.exitMessage || (sess.hasLaunched ? 'Session stopped' : 'Ready to start') }}</span
                ><button v-if="isTerminal(sess)" class="standard-button" :disabled="busy" @click="start(sess, true)">
                  Start New Shell</button
                ><template v-else
                  ><button
                    v-if="!sess.hasLaunched || sess.agentSessionID || (sess.host && sess.restored)"
                    class="standard-button"
                    :disabled="busy"
                    @click="start(sess, false)"
                  >
                    {{
                      !sess.hasLaunched ? 'Start Session' : sess.host && sess.restored ? 'Reconnect' : 'Resume Session'
                    }}</button
                  ><button v-else class="standard-button" :disabled="busy" @click="start(sess, true)">
                    Start New Conversation
                  </button></template
                >
              </div>
              <div class="terminal-row">
                <div class="terminal-stack">
                  <!-- Chat keeps its view clear; the command bar switches interfaces and opens the folder. -->
                  <div v-if="sess.interfaceMode !== 'chat'" class="session-tools">
                    <SessionInterface
                      v-if="!sess.host"
                      :session="sess"
                      :busy="busy"
                      @mode="switchInterface(sess, $event)"
                    /><OpenInButton
                      v-if="!preferences.hideOpenInButton && !sess.host"
                      :apps="openInApps"
                      :last="preferences.openInApp"
                      :visible="workspace?.id === p.id && currentDestination === sess.id && !modal"
                      @open="openIn(sess, $event)"
                      @copy="copyPath(p, sess)"
                    />
                  </div>
                  <ChatView
                    v-if="sess.interfaceMode === 'chat'"
                    :key="'chat-' + sess.id + '-' + (terminalVersions[sess.id] || 0)"
                    :session="sess"
                    :appearance="shownPreferences.appearance"
                    :show-tools="!!preferences.showChatTools"
                    :visible="workspace?.id === p.id && currentDestination === sess.id && !modal"
                    @error="error = $event"
                    @key="lastKey[sess.id] = Date.now()"
                    @model="changeModel(sess, $event)"
                    :ref="(view) => promptView(sess, view)"
                  /><TerminalView
                    v-else
                    :key="sess.id + '-' + (terminalVersions[sess.id] || 0)"
                    :session="sess"
                    :preferences="shownPreferences"
                    :translucent="translucent"
                    :visible="modal !== 'settings' && workspace?.id === p.id && currentDestination === sess.id"
                    @error="error = $event"
                    @key="lastKey[sess.id] = Date.now()"
                    :ref="(view) => promptView(sess, view)"
                  />
                </div>
                <DocView
                  v-if="sess.doc"
                  :session="sess"
                  :agent="agents.find((agent) => agent.id === sess.agent)?.name || sess.agent"
                  :visible="modal !== 'settings' && workspace?.id === p.id && currentDestination === sess.id"
                  :split="preferences.docSplit || 0.4"
                  @resize="Object.assign(appState.preferences, $event)"
                  @resized="changePreferences({ ...preferences })"
                  @error="error = $event"
                />
                <DeckView
                  v-if="sess.deck"
                  :session="sess"
                  :visible="modal !== 'settings' && workspace?.id === p.id && currentDestination === sess.id"
                  :split="preferences.deckSplit || 0.4"
                  :rail-width="preferences.deckRailWidth || 168"
                  :rail-hidden="!!preferences.deckRailHidden"
                  @resize="Object.assign(appState.preferences, $event)"
                  @resized="changePreferences({ ...preferences })"
                  @error="error = $event"
                  @comment="addToPrompt(sess, $event)"
                />
              </div></section></template
        ></template>
      </div>
      <SessionDiff
        v-if="showsDiff && !session.host"
        :key="session.id + '-' + (session.directoryRevision || 0)"
        :session="session"
        :selected-path="activeFile?.path"
        :tab="sidebarTab"
        :tab-order="preferences.sidebarTabs"
        :repository="sessionRepository(workspace, session)?.gitHub"
        :default-agent="workspaceAgent(workspace, preferences)"
        :profiles="appState.profiles"
        :profile-id="workspace?.profileID || ''"
        @tab="sidebarTab = $event"
        @reorder="changePreferences({ ...preferences, sidebarTabs: $event })"
        @resolve="(conflict, choice) => resolveConflicts({ ...conflict, repositoryID: session.repositoryID }, choice)"
        @open-file="openFile"
        :width="preferences.diffPaneWidth || 440"
        @close="toggleDiff"
        @resize="appState.preferences.diffPaneWidth = $event"
        @resized="changePreferences({ ...preferences })"
      />
    </main>
    <UsageConsent
      v-if="!loading && !preferences.telemetryChoiceMade"
      :status="telemetryStatus"
      :busy="telemetryBusy"
      @choose="chooseTelemetry"
    />
    <StatusBar
      v-if="!preferences.hideStatusBar && modal !== 'settings'"
      :workspaces="appState.workspaces"
      :runs="appState.runs"
      :workspace="globalView ? null : workspace"
      :workspace-icon="workspaceIcons[workspace?.id]"
      :session="session"
      :profiles="appState.profiles"
      :destination="currentDestination"
      :preferences="shownPreferences"
      :update="update"
      :update-ready="Boolean(updateStatus?.staged)"
      @update="openModal('update')"
      @inbox="openInbox"
      @settings="openSettings"
      @change="changePreferences({ ...preferences, ...$event })"
    />
    <div
      v-if="menu"
      class="context-menu"
      role="menu"
      @keydown="contextMenuKeys"
      @pointerover="closeOpenInMenuFrom"
      :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
      @pointerdown.stop
    >
      <template v-if="menu.kind === 'add'"
        ><button role="menuitem" @click="openModal('session', menu.workspace)">
          <Icon name="terminal" :size="14" />Session</button
        ><button role="menuitem" @click="newTerminal(menu.workspace)">
          <Icon name="terminal" :size="14" />Terminal</button
        ><button role="menuitem" @click="newBrowser(menu.workspace)"><Icon name="globe" :size="14" />Browser</button>
        <hr />
        <button role="menuitem" @click="openModal('doc', menu.workspace)">
          <Icon name="doc.text" :size="14" />Document</button
        ><button role="menuitem" @click="openModal('deck', menu.workspace)">
          <Icon name="presentation" :size="14" />Deck</button
        ><button role="menuitem" @click="select(menu.workspace, 'scratchpad')">
          <Icon name="note.text" :size="14" />Scratchpad
        </button>
        <hr />
        <button role="menuitem" @click="openFolder('create', menu.workspace)">
          <Icon name="folder" :size="14" />Folder
        </button></template
      ><template v-else-if="menu.kind === 'folder'">
        <button role="menuitem" @click="openFolder('rename', menu.workspace, menu.folder)">Rename Folder…</button>
        <hr />
        <button role="menuitem" class="destructive" @click="openFolder('delete', menu.workspace, menu.folder)">
          Delete Folder…
        </button> </template
      ><template v-else-if="menu.kind === 'browser'"
        ><button
          role="menuitem"
          :disabled="!browserURL(menu.browser)"
          @click="openExternally(browserURL(menu.browser))"
        >
          <Icon name="arrow.up.right.square" :size="14" />Open in External Browser</button
        ><button
          role="menuitem"
          :disabled="!browserURL(menu.browser)"
          @click="copy(browserURL(menu.browser)).then(() => (menu = null))"
        >
          <Icon name="doc.on.doc" :size="14" />Copy Address</button
        ><button
          role="menuitem"
          :disabled="browserMoveIndex(menu.workspace, menu.browser, -1) < 0"
          @click="moveBrowser(menu.workspace, menu.browser, -1)"
        >
          Move Up</button
        ><button
          role="menuitem"
          :disabled="browserMoveIndex(menu.workspace, menu.browser, 1) < 0"
          @click="moveBrowser(menu.workspace, menu.browser, 1)"
        >
          Move Down
        </button>
        <hr />
        <button role="menuitem" class="destructive" @click="closeBrowser(menu.browser)">
          <Icon name="xmark" :size="14" />Close Browser
        </button></template
      ><template v-else-if="menu.kind === 'file'">
        <button role="menuitem" @click="closeFile(menu.file)">
          <Icon name="xmark" :size="14" />Close File
        </button></template
      ><template v-else-if="menu.kind === 'workspace'"
        ><button
          role="menuitem"
          @click="
            edit(
              menu.workspace.id,
              menu.workspace.name,
              'Workspace',
              menu.workspace.description,
              menu.workspace.emoji,
              menu.workspace.profileID || '',
              menu.workspace.defaultAgent || '',
            )
          "
        >
          Edit Workspace…</button
        ><button role="menuitem" @click="addRepository(menu.workspace)">Add Repository…</button
        ><button
          role="menuitem"
          :disabled="appState.workspaces[0]?.id === menu.workspace.id"
          @click="moveBy('workspace', '', menu.workspace.id, -1)"
        >
          Move Up</button
        ><button
          role="menuitem"
          :disabled="appState.workspaces.at(-1)?.id === menu.workspace.id"
          @click="moveBy('workspace', '', menu.workspace.id, 1)"
        >
          Move Down
        </button>
        <template v-if="appState.profiles.length"
          ><hr />
          <span class="menu-heading" aria-hidden="true">Profile for New Sessions</span
          ><button
            v-for="profile in [{ id: '', name: 'Default' }, ...appState.profiles]"
            :key="profile.id"
            role="menuitemradio"
            :aria-checked="(menu.workspace.profileID || '') === profile.id"
            :aria-label="'Profile for new sessions: ' + profile.name"
            @click="action('SetWorkspaceProfile', menu.workspace.id, profile.id).then(() => (menu = null))"
          >
            <Icon v-if="(menu.workspace.profileID || '') === profile.id" name="checkmark" :size="12" /><i
              v-else
              class="menu-check-space"
            /><span class="truncate">{{ profile.emoji ? profile.emoji + ' ' : '' }}{{ profile.name }}</span>
          </button></template
        >
        <hr />
        <button role="menuitem" class="destructive" @click="removeWorkspace(menu.workspace)">
          <Icon name="trash" :size="14" />Remove Workspace…
        </button></template
      >
      <template v-else-if="menu.kind === 'scratchpad'"
        ><button
          role="menuitem"
          @click="edit(menu.workspace.id, menu.workspace.scratchpadName || 'Scratchpad', 'Scratchpad')"
        >
          Edit Scratchpad…</button
        ><button
          role="menuitem"
          :disabled="orderOf('session', menu.workspace.id)[0] === 'scratchpad'"
          @click="moveBy('session', menu.workspace.id, 'scratchpad', -1)"
        >
          Move Up</button
        ><button
          role="menuitem"
          :disabled="orderOf('session', menu.workspace.id).at(-1) === 'scratchpad'"
          @click="moveBy('session', menu.workspace.id, 'scratchpad', 1)"
        >
          Move Down
        </button>
        <hr />
        <button role="menuitem" class="destructive" @click="deleteScratchpad(menu.workspace)">
          <Icon name="trash" :size="14" />Delete Scratchpad…
        </button></template
      >
      <template v-else
        ><button role="menuitem" @click="edit(menu.session.id, menu.session.name, 'Session')">Edit Session…</button
        ><button
          v-if="menu.workspace.folders?.length"
          role="menuitem"
          @click="openFolder('move', menu.workspace, null, menu.session)"
        >
          Move to Folder…</button
        ><template v-if="isTerminal(menu.session)"
          ><!-- prettier-ignore-attribute @click --><button
            v-if="menu.session.activity === 'ended'"
            role="menuitem"
            @click="start(menu.session,true);menu=null"
          >
            Start New Shell
          </button></template
        ><template v-else
          ><!-- prettier-ignore-attribute @click --><button
            v-if="menu.session.activity === 'ended'"
            role="menuitem"
            :disabled="!menu.session.agentSessionID"
            @click="start(menu.session,false);menu=null"
          >
            Resume Session</button
          ><button role="menuitem" @click="messages(menu.workspace, menu.session)">Messages…</button
          ><!-- prettier-ignore-attribute @click --><button
            v-if="menu.session.running"
            role="menuitem"
            @click="action('StopSession',menu.session.id);menu=null"
          >
            Stop Session
          </button></template
        ><!-- prettier-ignore-attribute @click --><button
          role="menuitem"
          @click="copy(menu.session.id).catch(e=>error=String(e));menu=null"
        >
          Copy Session ID
        </button>
        <button role="menuitem" disabled>
          <span class="truncate">Profile: {{ profileName(appState.profiles, menu.session.profileID) }}</span>
        </button>
        <hr />
        <button
          role="menuitem"
          class="open-in-item"
          aria-haspopup="menu"
          :aria-expanded="!!openInMenu"
          @click="showOpenInMenu($event, true)"
          @pointerenter="showOpenInMenu($event, false)"
          @keydown.right.prevent="showOpenInMenu($event, true)"
        >
          <Icon name="macwindow" :size="14" />Open in<Icon class="submenu-chevron" name="chevron.right" :size="10" />
        </button>
        <hr />
        <button role="menuitem" class="destructive" @click="closeSession(menu.workspace, menu.session)">
          <Icon name="trash" :size="14" />Close Session…
        </button></template
      >
    </div>
    <div
      v-if="menu?.kind === 'session' && openInMenu"
      class="context-menu open-in-menu open-in-submenu"
      role="menu"
      aria-label="Open in"
      :style="{ left: openInMenu.x + 'px', top: openInMenu.y + 'px' }"
      @keydown="openInMenuKeys"
      @pointerdown.stop
    >
      <template v-for="group in appGroups(openInApps)" :key="group.kind"
        ><div role="group" :aria-label="group.label">
          <button v-for="app in group.apps" :key="app.id" role="menuitem" @click="openIn(menu.session, app.id)">
            <img v-if="app.icon" :src="app.icon" alt="" /><Icon v-else :name="appSymbol(app)" :size="14" /><span
              class="truncate"
              >{{ app.name }}</span
            >
          </button>
        </div>
        <hr
      /></template>
      <button
        v-for="app in openInApps.filter((a) => a.id === fileManager)"
        :key="app.id"
        role="menuitem"
        @click="openIn(menu.session, app.id)"
      >
        <img v-if="app.icon" :src="app.icon" alt="" /><Icon v-else name="folder" :size="14" /><span class="truncate">{{
          app.name
        }}</span></button
      ><button role="menuitem" @click="copyPath(menu.workspace, menu.session)">
        <Icon name="doc.on.doc" :size="14" />Copy Path
      </button>
    </div>
    <section v-if="localMainNotice" class="local-main-notice" role="status" aria-labelledby="local-main-notice-title">
      <button class="notice-close" aria-label="Dismiss notice" @click="dismissLocalMainNotice">
        <Icon name="xmark" :size="10" />
      </button>
      <Icon name="info.circle" :size="18" />
      <div>
        <h3 id="local-main-notice-title">
          Local {{ localMainNotice.branch }} is behind origin/{{ localMainNotice.branch }}
        </h3>
        <p>
          Local {{ localMainNotice.branch }} is {{ localMainNotice.behind }}
          {{ localMainNotice.behind === 1 ? 'commit' : 'commits' }} behind, so new worktrees and diffs against it may
          use stale history. Let Orchestra keep it up to date automatically. Change this anytime in
          <button class="notice-link" @click="openGitSettings">Settings › Keep Local Main Up to Date</button>
        </p>
        <footer>
          <button class="standard-button primary" @click="keepLocalMainUpToDate">
            Keep {{ localMainNotice.branch }} Up to Date
          </button>
        </footer>
      </div>
    </section>
    <div v-if="error || appState.error" class="error-toast" role="alert">
      <span>{{ error || appState.error }}</span><!-- prettier-ignore-attribute @click --><button
        class="icon-button"
        aria-label="Dismiss error"
        @click="error='';appState.error=''"
      >
        <Icon name="xmark" :size="12" />
      </button>
    </div>
    <Settings
      v-if="modal === 'settings'"
      @resize="dragSidebar"
      :preferences="preferences"
      :theme-errors="themeErrors"
      :theme-directory="themeDirectory"
      :reduce-transparency="reduceTransparency"
      :profiles="appState.profiles"
      :workspace="workspace"
      :usage-profile-id="(session || workspace)?.profileID || ''"
      :initial-section="settingsSection"
      :initial-focus="settingsFocus"
      @change="changePreferences"
      @state="apply"
      @login="loggingIn"
      :telemetry-status="telemetryStatus"
      :telemetry-busy="telemetryBusy"
      @consent="chooseTelemetry"
      @duplicated="selectDuplicatedTheme"
      @check-updates="checkForUpdates"
      @close="closeModal"
      :workspaces="appState.workspaces"
      :workspace-busy="busy"
      :workspace-icons="workspaceIcons"
      @workspace-settings="editWorkspaceSettings"
      ><template #workspace
        ><div v-if="editedWorkspace" class="settings-groups workspace-settings">
          <section class="settings-group">
            <h3 class="settings-group-title">Workspace</h3>
            <div class="settings-card">
              <div class="setting-row">
                <label for="workspace-emoji">Emoji</label
                ><span class="emoji-input"
                  ><EmojiPicker
                    id="workspace-emoji"
                    :value="workspaceEmoji"
                    @pick="((workspaceEmoji = $event), saveWorkspaceSettings())" /><button
                    v-if="workspaceEmoji"
                    class="icon-button"
                    aria-label="Clear Emoji"
                    title="Clear Emoji"
                    @click="((workspaceEmoji = ''), saveWorkspaceSettings())"
                  >
                    <Icon name="xmark" :size="10" /></button
                ></span>
              </div>
              <div class="setting-row">
                <label for="workspace-name">Workspace Name</label
                ><input
                  id="workspace-name"
                  autocorrect="off"
                  autocapitalize="off"
                  v-model="renameValue"
                  @change="saveWorkspaceSettings()"
                  @keydown.enter.prevent="$event.target.blur()"
                />
              </div>
              <div class="setting-row">
                <label for="workspace-description">Description (optional)</label
                ><textarea
                  id="workspace-description"
                  autocorrect="off"
                  autocapitalize="off"
                  v-model="workspaceDescription"
                  @change="saveWorkspaceSettings()"
                  class="description-field"
                  rows="3"
                  maxlength="500"
                  placeholder="What this workspace is, or why it is here"
                />
              </div>
            </div>
          </section>
          <section
            v-if="editedWorkspace"
            class="repository-settings settings-group"
            aria-labelledby="repositories-heading"
          >
            <header>
              <h3 id="repositories-heading" class="settings-group-title">Repositories</h3>
              <button type="button" class="standard-button" :disabled="busy" @click="addRepository(editedWorkspace)">
                <Icon name="plus" :size="12" />Add Repository…
              </button>
            </header>
            <ul class="settings-card">
              <li v-for="repo in repositories(editedWorkspace)" :key="repo.id">
                <span class="repository-fields"
                  ><strong class="truncate">{{ repo.name }}</strong
                  ><small class="muted caption truncate" :title="repo.directory"
                    >{{ repo.directory }}{{ repo.gitHub ? ' · ' + repo.gitHub : '' }}</small
                  ><small
                    v-if="repositories(editedWorkspace).length > 1 && repositorySessionCount(editedWorkspace, repo)"
                    :id="'repository-sessions-' + repo.id"
                    class="muted caption"
                    >Close its {{ repositorySessionCount(editedWorkspace, repo) }}
                    {{ repositorySessionCount(editedWorkspace, repo) === 1 ? 'session' : 'sessions' }} to remove
                    it.</small
                  ></span
                ><button
                  type="button"
                  class="standard-button"
                  :disabled="
                    busy ||
                    repositories(editedWorkspace).length < 2 ||
                    repositorySessionCount(editedWorkspace, repo) > 0
                  "
                  :aria-label="'Remove ' + repo.name + ' from the workspace'"
                  :aria-describedby="
                    repositorySessionCount(editedWorkspace, repo) ? 'repository-sessions-' + repo.id : undefined
                  "
                  :title="
                    repositories(editedWorkspace).length < 2
                      ? 'A workspace needs at least one repository.'
                      : 'Removes it from the workspace. The folder stays on disk.'
                  "
                  @click="removeRepository(editedWorkspace, repo)"
                >
                  Remove
                </button>
              </li>
            </ul>
          </section>
          <section class="settings-group">
            <h3 class="settings-group-title">New Sessions</h3>
            <div class="settings-card">
              <div class="setting-row session-profile">
                <span>
                  <label for="workspace-agent">Default Agent</label>
                  <small id="workspace-agent-description" class="muted caption"
                    >New sessions preselect this agent.</small
                  >
                </span>
                <div class="theme-select general-select">
                  <select
                    id="workspace-agent"
                    v-model="workspaceAgentID"
                    @change="saveWorkspaceSettings('agent')"
                    aria-describedby="workspace-agent-description"
                  >
                    <option value="">
                      Use Default ({{ agents.find((a) => a.id === preferences.defaultAgent)?.name }})
                    </option>
                    <option v-for="agent in agents" :key="agent.id" :value="agent.id">{{ agent.name }}</option></select
                  ><Icon name="chevron.up.chevron.down" :size="10" />
                </div>
              </div>
              <div v-if="appState.profiles.length" class="setting-row session-profile">
                <span>
                  <label for="workspace-profile">Profile</label>
                  <small id="workspace-profile-description" class="muted caption"
                    >New sessions use these accounts.</small
                  >
                </span>
                <div class="theme-select general-select">
                  <select
                    id="workspace-profile"
                    v-model="workspaceProfileID"
                    @change="saveWorkspaceSettings('profile')"
                    aria-describedby="workspace-profile-description"
                  >
                    <option value="">Default</option>
                    <option v-for="profile in appState.profiles" :key="profile.id" :value="profile.id">
                      {{ profile.emoji ? profile.emoji + ' ' : '' }}{{ profile.name }}
                    </option></select
                  ><Icon name="chevron.up.chevron.down" :size="10" />
                </div>
              </div>
            </div>
          </section>
          <BranchNaming
            :id="'workspace-branch-naming-' + editedWorkspace.id"
            :naming="editedWorkspace.branchNaming || null"
            :inherited="preferences.branchNaming || {}"
            @change="setWorkspaceBranchNaming(editedWorkspace.id, $event)"
          />
          <div>
            <WorkspaceSources
              v-if="editedWorkspace"
              :key="editedWorkspace.id"
              :workspace="editedWorkspace"
              @state="apply"
            />
          </div>
          <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        </div></template
      ></Settings
    >
    <Modal v-if="modal === 'command'" kind="command" label="Command Bar" @close="closeModal"
      ><CommandBar
        :initial-command="commandInitial"
        :preferences="shownPreferences"
        :workspaces="appState.workspaces"
        :workspace="workspace"
        :sidebar-hidden="sidebarHidden"
        :session="session"
        :apps="openInApps"
        @run="runCommand"
    /></Modal>
    <Modal v-else-if="modal === 'workspace'" label="New Workspace" @close="closeModal"
      ><form class="workspace-dialog" @submit.prevent="createWorkspace">
        <h2>New Workspace</h2>
        <label
          >Workspace Name<input
            autocorrect="off"
            autocapitalize="off"
            v-model="workspaceName"
            autofocus
            placeholder="Name"
            aria-label="Workspace Name" /></label
        ><label
          >Description (optional)<textarea
            autocorrect="off"
            autocapitalize="off"
            v-model="workspaceDescription"
            class="description-field"
            rows="3"
            maxlength="500"
            placeholder="What this workspace is, or why it is here"
            aria-label="Description (optional)"
          />
        </label>
        <div class="folder-field">
          <h3>Repository</h3>
          <p v-if="directory" class="muted">{{ directory }}</p>
          <p v-else class="muted caption">A local folder, usually a Git repository. Add more in Edit Workspace.</p>
          <button type="button" class="standard-button" @click="chooseFolder">
            {{ directory ? 'Change Folder…' : 'Choose Folder…' }}
          </button>
        </div>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <footer>
          <button type="button" class="standard-button" @click="closeModal">Cancel</button
          ><button
            type="submit"
            class="standard-button primary"
            :disabled="busy || !workspaceName.trim() || !directory"
          >
            Create Workspace
          </button>
        </footer>
      </form></Modal
    >
    <Modal v-else-if="modal === 'session'" label="New Session" @close="!busy && closeModal()"
      ><form
        class="session-dialog"
        @submit.prevent="
          sessionHost
            ? createRemoteSession()
            : createSession(
                sessionAgent,
                '',
                newWorktree,
                '',
                null,
                '',
                '',
                sessionProfileID,
                newBranch,
                newBase,
                sessionRepositoryID,
                sessionInterfaceMode,
              )
        "
      >
        <h2>New Session</h2>
        <div>
          <p>Choose an agent for {{ workspaceTitle(modalWorkspace) }}.</p>
          <p class="muted caption workspace-path">
            {{ sessionHost ? sessionHost + ':' + (remoteDirectory || '…') : modalRepository?.directory }}
          </p>
        </div>
        <div v-if="repositories(modalWorkspace).length > 1" class="setting-row session-profile">
          <label for="session-repository">Repository</label>
          <div class="theme-select general-select">
            <select
              id="session-repository"
              v-model="sessionRepositoryID"
              :disabled="busy"
              autofocus
              @change="chooseSessionRepository"
            >
              <option v-for="repo in repositories(modalWorkspace)" :key="repo.id" :value="repo.id">
                {{ repo.name }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <div v-if="remoteOptions.hosts.length" class="setting-row session-profile">
          <div>
            <label for="session-host">Run On</label>
            <p class="muted caption">Hosts from ~/.ssh/config</p>
          </div>
          <div class="theme-select general-select">
            <select id="session-host" v-model="sessionHost" :disabled="busy" @change="chooseSessionHost">
              <option value="">This Computer</option>
              <option v-for="host in remoteOptions.hosts" :key="host" :value="host">{{ host }}</option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <template v-if="sessionHost">
          <div class="setting-row session-profile">
            <label for="session-remote-directory">Remote Folder</label>
            <input
              id="session-remote-directory"
              v-model="remoteDirectory"
              class="session-branch"
              :disabled="busy"
              placeholder="~/project"
              required
              spellcheck="false"
              autocorrect="off"
              autocapitalize="off"
              autocomplete="off"
              aria-describedby="session-remote-description"
            />
          </div>
          <p id="session-remote-description" class="muted caption">
            The agent runs in tmux on {{ sessionHost }} and keeps running if the connection drops or Orchestra quits.
            Worktrees, Changes, Files and agent status are not available for remote sessions yet.
          </p>
        </template>
        <div class="setting-row session-profile">
          <label for="session-agent">Agent</label>
          <div class="theme-select session-agent">
            <img :src="agentIcon(sessionAgent, shownPreferences.appearance)" alt="" />
            <select
              id="session-agent"
              v-model="sessionAgent"
              @change="sessionInterfaceMode = ''"
              :disabled="busy"
              :autofocus="repositories(modalWorkspace).length < 2"
            >
              <option v-for="agent in sessionAgents" :key="agent.id" :value="agent.id">
                {{ agent.name }}{{ agent.id === defaultSessionAgent ? ' (Default)' : '' }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <div v-if="supportsChat(sessionAgent) && !sessionHost" class="setting-row session-profile">
          <div>
            <span>Interface</span>
            <p class="muted caption">Default: {{ preferences.chatAgents?.includes(sessionAgent) ? 'Chat' : 'CLI' }}</p>
          </div>
          <InterfaceChoice
            label="New session interface"
            :model-value="sessionInterfaceMode || (preferences.chatAgents?.includes(sessionAgent) ? 'chat' : 'cli')"
            :disabled="busy"
            @update:model-value="sessionInterfaceMode = $event"
          />
        </div>
        <label v-if="!sessionHost" class="worktree-option" for="new-worktree"
          ><input
            id="new-worktree"
            v-model="newWorktree"
            type="checkbox"
            :disabled="busy || !worktreeAvailable"
            aria-label="Create a new worktree"
            aria-describedby="worktree-description"
          /><span
            ><strong>Create a new worktree</strong
            ><small v-if="!worktreeAvailable" id="worktree-description" class="muted"
              >Worktrees require a Git repository. This folder isn’t one, so the session starts in it.</small
            ><small v-else id="worktree-description" class="muted"
              >Start on a new branch. Uncommitted changes stay in the original folder. Closing the session removes the
              worktree unless you choose to keep it.</small
            ></span
          ></label
        >
        <template v-if="newWorktree && worktreeAvailable && !sessionHost">
          <div class="setting-row session-profile">
            <label for="session-branch">Branch Name</label>
            <input
              autocorrect="off"
              id="session-branch"
              v-model="newBranch"
              class="session-branch"
              :disabled="busy"
              :placeholder="newBranchPreview?.branch || 'Named after the session'"
              spellcheck="false"
              autocapitalize="off"
              autocomplete="off"
              :aria-invalid="!!newBranchPreview?.error"
              aria-describedby="session-branch-preview"
            />
          </div>
          <p id="session-branch-preview" class="muted caption branch-preview-line" aria-live="polite">
            <template v-if="newBranchPreview?.error"
              ><span class="error">{{ newBranchPreview.error }}</span></template
            ><template v-else-if="newBranchPreview"
              ><Icon name="arrow.triangle.branch" :size="12" /><span class="visually-hidden">Branch</span
              ><code>{{ newBranchPreview.branch }}</code
              ><Icon name="folder" :size="12" /><span class="visually-hidden">Worktree folder</span
              ><code :title="newBranchPreview.directory">{{ newBranchPreview.folder }}</code
              ><span v-if="newBranchPreview.fallback">{{ newBranchPreview.fallback }}</span></template
            >
          </p>
          <div class="setting-row session-profile">
            <label for="session-base">Start From</label>
            <div class="theme-select general-select">
              <select id="session-base" v-model="newBase" :disabled="busy">
                <option value="">
                  {{ worktreeBranches.current ? worktreeBranches.current + ' (current)' : 'Current commit' }}
                </option>
                <option v-for="branch in worktreeBranches.branches" :key="branch" :value="branch">
                  {{ branch }}
                </option></select
              ><Icon name="chevron.up.chevron.down" :size="10" />
            </div>
          </div>
        </template>
        <div v-if="appState.profiles.length && !sessionHost" class="setting-row session-profile">
          <label for="session-profile">Profile</label>
          <div class="theme-select general-select">
            <select id="session-profile" v-model="sessionProfileID" :disabled="busy">
              <option value="">Default</option>
              <option v-for="profile in appState.profiles" :key="profile.id" :value="profile.id">
                {{ profile.emoji ? profile.emoji + ' ' : '' }}{{ profile.name }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <p v-if="busy && newWorktree && !initializingGit && !sessionHost" class="muted caption" role="status">
          Creating worktree…
        </p>
        <p v-if="busy && sessionHost" class="muted caption" role="status">Checking {{ sessionHost }}…</p>
        <p v-if="initializingGit" class="muted caption" role="status">Initializing Git…</p>
        <p v-if="gitInitialized" class="muted caption" role="status">
          Git is initialized. A worktree starts from a commit, so commit the repository’s files first, then create the
          session again.
        </p>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <div v-if="offerGitInit && !sessionHost" class="git-init">
          <p class="muted caption" id="git-init-description">
            Runs git init in this repository folder. Files stay as they are, and nothing is staged or committed.
          </p>
          <button
            type="button"
            class="standard-button"
            :disabled="busy"
            aria-describedby="git-init-description"
            @click="initializeGit"
          >
            Initialize Git Repository
          </button>
        </div>
        <footer>
          <button type="button" class="standard-button" :disabled="busy" @click="closeModal">Cancel</button
          ><button
            type="submit"
            class="standard-button primary"
            :disabled="busy || !sessionAgent || (!!sessionHost && !remoteDirectory.trim())"
          >
            Create Session
          </button>
        </footer>
      </form></Modal
    >
    <Modal v-else-if="modal === 'doc'" label="New Document" @close="!busy && closeModal()"
      ><form class="session-dialog doc-dialog" @submit.prevent="createDoc">
        <h2>New Document</h2>
        <div>
          <p>
            The agent writes a Markdown document that appears beside your conversation with it, where you can edit it
            too.
          </p>
          <p class="muted caption workspace-path">
            {{
              repositories(modalWorkspace).find((repo) => repo.id === sessionRepositoryID)?.directory
            }}/orchestra-outputs/docs
          </p>
        </div>
        <div class="setting-row session-profile">
          <label for="doc-name">Name</label>
          <input
            id="doc-name"
            v-model="docName"
            class="session-branch"
            :disabled="busy"
            placeholder="Editor RFC"
            autocomplete="off"
            autofocus
          />
        </div>
        <div v-if="repositories(modalWorkspace).length > 1" class="setting-row session-profile">
          <label for="doc-repository">Repository</label>
          <div class="theme-select general-select">
            <select id="doc-repository" v-model="sessionRepositoryID" :disabled="busy">
              <option v-for="repo in repositories(modalWorkspace)" :key="repo.id" :value="repo.id">
                {{ repo.name }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <div class="setting-row session-profile">
          <label for="doc-agent">Agent</label>
          <div class="theme-select session-agent">
            <img :src="agentIcon(sessionAgent, shownPreferences.appearance)" alt="" />
            <select id="doc-agent" v-model="sessionAgent" :disabled="busy">
              <option v-for="agent in outputAgents" :key="agent.id" :value="agent.id">
                {{ agent.name }}{{ agent.id === defaultSessionAgent ? ' (Default)' : '' }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <div v-if="appState.profiles.length" class="setting-row session-profile">
          <label for="doc-profile">Profile</label>
          <div class="theme-select general-select">
            <select id="doc-profile" v-model="sessionProfileID" :disabled="busy">
              <option value="">Default</option>
              <option v-for="profile in appState.profiles" :key="profile.id" :value="profile.id">
                {{ profile.emoji ? profile.emoji + ' ' : '' }}{{ profile.name }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <footer>
          <button type="button" class="standard-button" :disabled="busy" @click="closeModal">Cancel</button
          ><button type="submit" class="standard-button primary" :disabled="busy || !sessionAgent || !docName.trim()">
            Create Document
          </button>
        </footer>
      </form></Modal
    >
    <Modal v-else-if="modal === 'deck'" label="New Deck" @close="!busy && closeModal()"
      ><form class="session-dialog" @submit.prevent="createDeck">
        <h2>New Deck</h2>
        <div>
          <p>The agent writes one HTML file per slide, and the slides appear beside your conversation with it.</p>
          <p class="muted caption workspace-path">
            {{
              repositories(modalWorkspace).find((repo) => repo.id === sessionRepositoryID)?.directory
            }}/orchestra-outputs/decks
          </p>
        </div>
        <div class="setting-row session-profile">
          <label for="deck-name">Name</label>
          <input
            id="deck-name"
            v-model="deckName"
            class="session-branch"
            :disabled="busy"
            placeholder="Quarterly Review"
            autocomplete="off"
            autofocus
          />
        </div>
        <div v-if="repositories(modalWorkspace).length > 1" class="setting-row session-profile">
          <label for="deck-repository">Repository</label>
          <div class="theme-select general-select">
            <select id="deck-repository" v-model="sessionRepositoryID" :disabled="busy">
              <option v-for="repo in repositories(modalWorkspace)" :key="repo.id" :value="repo.id">
                {{ repo.name }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <div class="setting-row session-profile">
          <label for="deck-agent">Agent</label>
          <div class="theme-select session-agent">
            <img :src="agentIcon(sessionAgent, shownPreferences.appearance)" alt="" />
            <select id="deck-agent" v-model="sessionAgent" :disabled="busy">
              <option v-for="agent in outputAgents" :key="agent.id" :value="agent.id">
                {{ agent.name }}{{ agent.id === defaultSessionAgent ? ' (Default)' : '' }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <div v-if="appState.profiles.length" class="setting-row session-profile">
          <label for="deck-profile">Profile</label>
          <div class="theme-select general-select">
            <select id="deck-profile" v-model="sessionProfileID" :disabled="busy">
              <option value="">Default</option>
              <option v-for="profile in appState.profiles" :key="profile.id" :value="profile.id">
                {{ profile.emoji ? profile.emoji + ' ' : '' }}{{ profile.name }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" />
          </div>
        </div>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <footer>
          <button type="button" class="standard-button" :disabled="busy" @click="closeModal">Cancel</button
          ><button type="submit" class="standard-button primary" :disabled="busy || !sessionAgent || !deckName.trim()">
            Create Deck
          </button>
        </footer>
      </form></Modal
    >
    <Modal
      v-else-if="modal === 'rename'"
      :label="'Edit ' + (renameKind === 'Workspace' ? 'Workspace' : renameKind)"
      @close="closeModal"
      ><div class="rename-dialog">
        <h2>Edit {{ renameKind === 'Workspace' ? 'Workspace' : renameKind }}</h2>
        <label
          >{{ renameKind === 'Scratchpad' ? 'Scratchpad Name' : 'Display Name'
          }}<input
            v-model="renameValue"
            @keydown.enter.prevent="rename"
            autofocus
            :aria-label="renameKind === 'Scratchpad' ? 'Scratchpad Name' : 'Display Name'"
        /></label>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <footer>
          <button type="button" class="standard-button" @click="closeModal">Cancel</button
          ><button
            type="button"
            data-default-action
            class="standard-button primary"
            :disabled="busy || !renameValue.trim()"
            @click="rename"
          >
            Save
          </button>
        </footer>
      </div></Modal
    >
    <Modal v-else-if="modal === 'removeWorkspace'" label="Remove Workspace" @close="!busy && closeModal()"
      ><div class="close-dialog">
        <h2>Remove {{ workspaceTitle(removalWorkspace) || 'Workspace' }}?</h2>
        <p>
          This removes the workspace, its sessions and scratchpad from Orchestra. Its repository folders and their files
          will stay on disk.
        </p>
        <p v-if="removalWorkspace?.sessions.some((s) => s.running)" class="muted">
          Running sessions in this workspace will be stopped.
        </p>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <footer>
          <button class="standard-button" :disabled="busy" @click="closeModal">Cancel</button
          ><button
            class="standard-button destructive"
            data-default-action
            :disabled="busy || !removalWorkspace"
            @click="confirmRemoveWorkspace"
          >
            {{ busy ? 'Removing…' : 'Remove Workspace' }}
          </button>
        </footer>
      </div></Modal
    >
    <SessionFolderDialog v-else-if="modal === 'folder'" v-bind="folderDialog" @state="apply" @close="closeModal" />
    <Modal v-else-if="modal === 'deleteScratchpad'" label="Delete Scratchpad" @close="closeModal"
      ><div class="close-dialog">
        <h2>Delete {{ scratchpadWorkspace?.scratchpadName || 'Scratchpad' }}?</h2>
        <p>This will delete the scratchpad and its notes from this workspace. This action cannot be undone.</p>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <footer>
          <button class="standard-button" :disabled="busy" @click="closeModal">Cancel</button
          ><button
            class="standard-button destructive"
            data-default-action
            :disabled="busy"
            @click="confirmDeleteScratchpad"
          >
            Delete Scratchpad
          </button>
        </footer>
      </div></Modal
    >
    <Modal v-else-if="modal === 'close'" label="Close Session" @close="closeModal"
      ><div class="close-dialog">
        <h2>Close {{ modalSession?.name || 'Session' }}?</h2>
        <p>
          This will stop the terminal process and remove the session from this workspace. This action cannot be undone.
        </p>
        <label v-if="modalSession?.worktreeDirectory" class="worktree-option" for="close-worktree"
          ><input
            id="close-worktree"
            v-model="removeWorktree"
            type="checkbox"
            aria-label="Remove the owned worktree"
            :disabled="modalSession.ownedWorktreeShared"
            aria-describedby="close-worktree-description"
          /><span
            ><strong>Remove the worktree</strong
            ><small id="close-worktree-description" class="muted"
              ><template v-if="modalSession.ownedWorktreeShared"
                >Another session is associated with this checkout. </template
              >Deletes the checkout at {{ modalSession.worktreeDirectory }}. Sessions with uncommitted changes stay
              open. The {{ modalSession.worktreeBranch }} branch is kept if it has unmerged commits.</small
            ></span
          ></label
        >
        <footer>
          <button class="standard-button" @click="closeModal">Cancel</button
          ><button class="standard-button destructive" data-default-action @click="confirmClose">Close Session</button>
        </footer>
      </div></Modal
    >
    <Modal v-else-if="modal === 'quit'" label="Quit Orchestra" @close="!quitting && closeModal()"
      ><div class="close-dialog">
        <h2>Quit Orchestra?</h2>
        <p v-if="keptSessionCount">
          {{ keptSessionCount }} running {{ keptSessionCount === 1 ? 'session keeps' : 'sessions keep' }} running in the
          background and {{ keptSessionCount === 1 ? 'reconnects' : 'reconnect' }} when you reopen Orchestra.
          <template v-if="activeSessionCount > keptSessionCount">
            {{ activeSessionCount - keptSessionCount }}
            {{ activeSessionCount - keptSessionCount === 1 ? 'session will' : 'sessions will' }} stop.
          </template>
        </p>
        <p v-else>
          {{ activeSessionCount }} running {{ activeSessionCount === 1 ? 'session will' : 'sessions will' }} be stopped.
          Saved workspaces and notes will be available when you reopen Orchestra.
        </p>
        <footer>
          <button class="standard-button" :disabled="quitting" @click="closeModal">Cancel</button
          ><button
            v-if="keptSessionCount"
            class="standard-button destructive"
            :disabled="quitting"
            @click="finishQuit(true)"
          >
            Stop Sessions and Quit</button
          ><button
            class="standard-button"
            :class="keptSessionCount ? 'primary' : 'destructive'"
            data-default-action
            :disabled="quitting"
            @click="finishQuit(false)"
          >
            {{ quitting ? 'Saving…' : 'Quit Orchestra' }}
          </button>
        </footer>
      </div></Modal
    >
    <Modal v-else-if="modal === 'update'" label="Software Update" @close="closeModal"
      ><UpdateDialog
        :status="updateStatus"
        :preferences="preferences"
        :running-sessions="activeSessionCount"
        @check="checkForUpdates"
        @skip="skipUpdate"
        @install="installUpdate"
        @cancel="call('CancelUpdateInstall')"
        @close="closeModal"
    /></Modal>
    <Modal v-else-if="modal === 'status'" label="Enable Codex Status" @close="closeModal"
      ><div class="close-dialog">
        <h2>Enable Codex Status</h2>
        <p>
          Codex has not sent status events. In its terminal, review and trust the Orchestra hooks at startup, or type
          /hooks to review them now. Then submit a prompt to update the indicator.
        </p>
        <footer><button class="standard-button" data-default-action @click="closeModal">OK</button></footer>
      </div></Modal
    >
    <Modal
      v-else-if="modal === 'messages' && modalSession && modalWorkspace"
      label="Session Messages"
      kind="messages"
      @close="closeModal"
      ><!-- prettier-ignore-attribute @execute --><Messages
        :session="modalSession"
        :workspace="modalWorkspace"
        :runs="appState.runs"
        :preferences="shownPreferences"
        @state="apply"
        @execute="visitedTerminals.add($event.workspaces.find(p=>p.id===$event.selectedWorkspaceID).selectedSessionID);closeModal()"
        @close="closeModal"
    /></Modal>
  </div>
</template>
