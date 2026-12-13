<script setup>
import { computed, ref, watch } from 'vue'
import { agents, agentIcon, activityLabel, isTerminal } from '../shared/appearance'
import { repositoryLabel, sessionRepository } from '../shared/workspace'
import { loadPullRequest, pullRequestKey, pullRequests } from './SessionPullRequest.vue'
import { stateLabels } from '../shared/pullRequest'
import Icon from './Icon.vue'

const props = defineProps({ workspaces: Array, currentWorkspaceId: String, appearance: String })
defineEmits(['select', 'create'])
const workspaceFilter = ref('')
const createWorkspace = computed(
  () =>
    props.workspaces.find((workspace) => workspace.id === workspaceFilter.value) ||
    props.workspaces.find((workspace) => workspace.id === props.currentWorkspaceId) ||
    props.workspaces[0],
)
const cards = computed(() =>
  (props.workspaces || [])
    .filter((workspace) => !workspaceFilter.value || workspace.id === workspaceFilter.value)
    .flatMap((workspace) =>
      (workspace.sessions || []).filter((session) => !isTerminal(session)).map((session) => ({ workspace, session })),
    ),
)
const columns = computed(() => {
  const groups = [
    { id: 'ready', name: 'Ready', sessions: [] },
    { id: 'progress', name: 'Running', sessions: [] },
    { id: 'needs', name: 'Needs you', sessions: [] },
    { id: 'stopped', name: 'Stopped', sessions: [] },
  ]
  for (const card of cards.value) {
    const { session } = card
    const active = session.running && !session.restored
    const id = active
      ? session.activity === 'waiting'
        ? 'needs'
        : 'progress'
      : session.hasLaunched
        ? 'stopped'
        : 'ready'
    groups.find((group) => group.id === id).sessions.push(card)
  }
  return groups
})
const count = computed(() => cards.value.length)
// Pull requests load one at a time so a large Board doesn't start a GitHub request per session at once.
watch(
  () =>
    cards.value
      .map(({ workspace, session }) => (sessionRepository(workspace, session)?.gitHub ? pullRequestKey(session) : ''))
      .join(','),
  async (_, __, onCleanup) => {
    let cancelled = false
    onCleanup(() => {
      cancelled = true
    })
    for (const { workspace, session } of cards.value) {
      if (cancelled) break
      if (sessionRepository(workspace, session)?.gitHub && !pullRequests.has(pullRequestKey(session)))
        await loadPullRequest(session).catch(() => {})
    }
  },
  { immediate: true },
)
function branch(session) {
  return (
    pullRequests.get(pullRequestKey(session))?.branch || (session.adoptedDirectory ? '' : session.worktreeBranch) || ''
  )
}
function pullRequestLabel(session) {
  const pr = pullRequests.get(pullRequestKey(session))
  const state = stateLabels[pr?.state]
  return pr?.number && state ? `PR #${pr.number} · ${state}` : ''
}
function place(card) {
  return [card.workspace.name, repositoryLabel(card.workspace, card.session)].filter(Boolean).join(' · ')
}
function agentName(session) {
  return agents.find((agent) => agent.id === session.agent)?.name || session.agent
}
function status(session) {
  if (session.restored)
    return !session.hasLaunched ? 'Ready to start' : session.agentSessionID ? 'Ready to resume' : 'Ready to restart'
  if (!session.running) return session.hasLaunched ? 'Session ended' : 'Ready to start'
  return activityLabel(session.activity)
}
</script>

<template>
  <section class="agent-board content-page" aria-labelledby="board-title">
    <header class="board-header">
      <div>
        <h1 id="board-title">Board</h1>
        <p>{{ count }} {{ count === 1 ? 'session' : 'sessions' }}</p>
      </div>
      <label class="board-workspace-filter">
        <span>Workspace</span>
        <select v-model="workspaceFilter" aria-label="Filter Board by workspace">
          <option value="">All Workspaces</option>
          <option v-for="workspace in workspaces" :key="workspace.id" :value="workspace.id">
            {{ workspace.name }}
          </option>
        </select>
      </label>
      <button class="standard-button" :disabled="!createWorkspace" @click="$emit('create', createWorkspace)">
        <Icon name="plus" :size="12" />New Session
      </button>
    </header>
    <div class="board-columns" tabindex="0" aria-label="Session columns">
      <section v-for="column in columns" :key="column.id" class="board-column" :aria-labelledby="'board-' + column.id">
        <header>
          <i class="stage-dot" :class="column.id" aria-hidden="true" />
          <h2 :id="'board-' + column.id">{{ column.name }}</h2>
          <span class="board-count">{{ column.sessions.length }}</span>
        </header>
        <div class="board-cards">
          <button
            v-for="card in column.sessions"
            :key="card.session.id"
            class="board-card"
            :title="
              [card.session.name, branch(card.session), place(card), status(card.session)].filter(Boolean).join('\n')
            "
            :aria-label="'Open ' + card.session.name + ' in ' + card.workspace.name + ' — ' + status(card.session)"
            @click="$emit('select', card)"
          >
            <strong class="board-card-title">{{ card.session.name }}</strong>
            <span v-if="branch(card.session)" class="board-card-branch"
              ><Icon name="arrow.triangle.branch" :size="12" />{{ branch(card.session) }}</span
            >
            <span class="board-card-place"><Icon name="folder" :size="11" />{{ place(card) }}</span>
            <span v-if="pullRequestLabel(card.session)" class="board-card-branch">
              <Icon name="arrow.triangle.pull" :size="12" />{{ pullRequestLabel(card.session) }}
            </span>
            <span class="board-card-status">
              <span
                class="activity-dot"
                :class="card.session.restored || !card.session.running ? 'unknown' : card.session.activity"
                aria-hidden="true"
              />
              <img :src="agentIcon(card.session.agent, appearance)" alt="" />
              <span>{{ agentName(card.session) }} · {{ status(card.session) }}</span>
            </span>
          </button>
          <p v-if="!column.sessions.length" class="board-empty">No sessions</p>
        </div>
      </section>
    </div>
  </section>
</template>

<style scoped>
.agent-board {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  color: var(--text);
  background: var(--canvas);
}
.board-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 16px;
  padding: 26px 24px 18px;
}
.board-header h1 {
  font-size: 20px;
}
.board-header p,
.board-empty {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.5;
}
.board-header p {
  margin-top: 4px;
}
.board-header .standard-button {
  flex-shrink: 0;
}
.board-workspace-filter {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
  color: var(--muted);
  font-size: 12px;
}
.board-workspace-filter select {
  min-width: 160px;
  max-width: min(260px, 32vw);
  padding: 7px 10px;
  color: var(--text);
}
.board-columns {
  display: grid;
  grid-template-columns: repeat(4, minmax(170px, 1fr));
  /* Columns fill the page's height and each scrolls its own cards. */
  grid-template-rows: minmax(0, 1fr);
  align-items: stretch;
  gap: 12px;
  padding: 0 24px 24px;
  overflow-x: auto;
  overflow-y: hidden;
  min-height: 0;
  flex: 1;
}
.board-column {
  display: flex;
  flex-direction: column;
  background: var(--sidebar);
  border-radius: 14px;
  padding: 14px 0 0 10px;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}
.board-column > header {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 0 16px 12px 6px;
}
.board-column h2 {
  flex: 1;
  min-width: 0;
  font-size: 14px;
  font-weight: 500;
  overflow-wrap: anywhere;
}
.board-count {
  color: var(--muted);
  font:
    11px ui-monospace,
    SFMono-Regular,
    Menlo,
    monospace;
}
/* The scrollbar keeps its gutter at the column's edge, so cards keep one width. */
.board-cards {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
  padding-bottom: 10px;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
}
.board-cards > * {
  flex-shrink: 0;
}
.board-card {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 8px;
  width: 100%;
  padding: 13px 14px;
  text-align: left;
  color: var(--text);
  background: var(--canvas);
  border: 1px solid var(--rule);
  border-radius: 12px;
  overflow-wrap: anywhere;
}
.board-card:hover {
  background: var(--selection);
}
.board-card:focus-visible,
.board-columns:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
.board-card-title {
  font-size: 13px;
  font-weight: 500;
  line-height: 1.35;
}
.board-card-branch,
.board-card-place,
.board-card-status {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  color: var(--muted);
  font:
    10.5px/1.4 ui-monospace,
    SFMono-Regular,
    Menlo,
    monospace;
}
.board-card-branch :deep(.symbol),
.board-card-place :deep(.symbol) {
  flex-shrink: 0;
}
.board-card-place {
  align-self: start;
  max-width: 100%;
  padding: 3px 9px;
  border: 1px solid var(--rule);
  border-radius: 20px;
  background: var(--surface);
}
.board-card-status {
  margin-top: 2px;
  padding-top: 10px;
  border-top: 1px solid var(--rule);
}
.board-card-status img {
  width: 13px;
  height: 13px;
  flex-shrink: 0;
}
.board-card-status .activity-dot {
  flex-shrink: 0;
}
.board-empty {
  padding: 18px 0;
  text-align: center;
}
</style>
