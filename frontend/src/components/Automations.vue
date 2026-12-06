<script setup>
import { computed, ref, watch, nextTick, onBeforeUnmount } from 'vue'
import { call } from '../shared/api'
import { menuKeys } from '../shared/menu'
import Icon from './Icon.vue'
import { agents, agentIcon } from '../shared/appearance'
import { repositories, workspaceTitle } from '../shared/workspace'
const props = defineProps({
  state: Object,
  appearance: { type: String, default: 'dark' },
})
const emit = defineEmits(['state', 'session'])
const actionMenu = ref(null),
  menuElement = ref(null),
  menuPosition = ref({})
let menuTrigger
function placeMenu() {
  if (!menuElement.value || !menuTrigger) return
  const r = menuTrigger.getBoundingClientRect()
  menuPosition.value = {
    left:
      Math.max(
        8,
        Math.min(r.right - menuElement.value.offsetWidth, window.innerWidth - menuElement.value.offsetWidth - 8),
      ) + 'px',
    top: Math.max(8, Math.min(r.bottom + 4, window.innerHeight - menuElement.value.offsetHeight - 8)) + 'px',
  }
}
function outsideMenu(event) {
  if (!menuElement.value?.contains(event.target) && !menuTrigger?.contains(event.target)) closeMenu()
}
function listenMenu(on) {
  const method = on ? 'addEventListener' : 'removeEventListener'
  document[method]('pointerdown', outsideMenu, true)
  window[method]('resize', closeMenu)
  document[method]('scroll', closeMenu, true)
}
function closeMenu(restoreFocus = false) {
  actionMenu.value = null
  listenMenu(false)
  if (restoreFocus === true) menuTrigger?.focus()
}
async function toggleMenu(event, item) {
  const wasOpen = actionMenu.value?.id === item.id
  closeMenu()
  if (wasOpen) return
  menuTrigger = event.currentTarget
  actionMenu.value = item
  listenMenu(true)
  await nextTick()
  placeMenu()
  menuElement.value?.querySelector('button')?.focus()
}
function menuKey(event) {
  if (event.key === 'Escape' || event.key === 'Tab') {
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
    }
    closeMenu(true)
  } else menuKeys(event)
}
function menuAction(kind) {
  const item = props.state.automations?.find((item) => item.id === actionMenu.value?.id)
  closeMenu(true)
  if (!item) return
  if (kind === 'history') showHistory(item)
  else if (kind === 'edit') edit(item)
  else if (kind === 'run') runNow(item.id)
  else remove(item.id)
}
onBeforeUnmount(() => listenMenu(false))
const query = ref(''),
  filter = ref('all'),
  notice = ref('')
const filtered = computed(() =>
  (props.state.automations || []).filter((item) => {
    if (filter.value !== 'all' && item.enabled !== (filter.value === 'enabled')) return false
    const workspace = props.state.workspaces.find((p) => p.id === item.workspaceID)
    const repository = repositories(workspace).find((r) => r.id === item.repositoryID)
    return [item.name, item.prompt, agentName(item.agent), workspaceTitle(workspace), repository?.name]
      .join(' ')
      .toLowerCase()
      .includes(query.value.trim().toLowerCase())
  }),
)
watch(
  () => filtered.value.map((item) => item.id).join(':'),
  () => closeMenu(),
)
function clearFilters() {
  query.value = ''
  filter.value = 'all'
}
function agentName(id) {
  return agents.find((a) => a.id === id)?.name || id
}
function context(item) {
  const workspace = props.state.workspaces.find((p) => p.id === item.workspaceID)
  return [
    workspaceTitle(workspace) || 'Workspace unavailable',
    repositories(workspace).find((r) => r.id === item.repositoryID)?.name,
  ]
    .filter(Boolean)
    .join(' · ')
}
const tab = ref('configuration'),
  confirmingClear = ref(false)
const history = computed(() => props.state.automations?.find((item) => item.id === draft.value?.id))
const runs = computed(() => [...(history.value?.runs || [])].reverse())
function showHistory(item) {
  edit(item)
  tab.value = 'runs'
}
function selectTab(value) {
  tab.value = value
  confirmingClear.value = false
}
function tabKeys(event) {
  const keys = ['ArrowLeft', 'ArrowRight', 'Home', 'End']
  if (!keys.includes(event.key) || busy.value) return
  event.preventDefault()
  selectTab(
    event.key === 'Home'
      ? 'configuration'
      : event.key === 'End'
        ? 'runs'
        : tab.value === 'runs'
          ? 'configuration'
          : 'runs',
  )
  nextTick(() => document.getElementById('automation-tab-' + tab.value)?.focus())
}
function runWorkspace(run) {
  return props.state.workspaces.find((p) => p.sessions?.some((session) => session.id === run.sessionID))
}
function openRun(run) {
  const workspace = runWorkspace(run)
  if (!workspace) return
  cancel()
  emit('session', { workspace, id: run.sessionID })
}
function runStatus(run) {
  return (
    {
      starting: 'Starting session',
      started: 'Session started',
      failed: 'Launch failed',
      unknown: 'Launch result unknown',
    }[run.status] || 'Launch result unknown'
  )
}
async function clearHistory() {
  busy.value = true
  error.value = ''
  try {
    emit('state', await call('ClearAutomationHistory', draft.value.id))
    confirmingClear.value = false
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
  }
}
const draft = ref(null),
  error = ref(''),
  busy = ref(false)
const templates = [
  {
    name: 'Morning repository review',
    icon: 'sun.max',
    description: 'Start the day with recent changes, risks and next steps.',
    days: [1, 2, 3, 4, 5],
    time: '09:00',
    prompt:
      'Review repository activity from the last day. Summarize the main changes, flag potential regressions and suggest the most useful next steps. Include file references where relevant. Do not modify files.',
  },
  {
    name: 'Find potential bugs',
    icon: 'magnifyingglass',
    description: 'Look through recent changes for bugs worth investigating.',
    days: [1, 2, 3, 4, 5],
    time: '10:00',
    prompt:
      'Inspect recent commits for concrete bugs and regressions. Trace the affected code paths and report actionable findings with file references, impact and suggested fixes. Prioritize evidence over speculation. Do not modify files.',
  },
  {
    name: 'Review test coverage',
    icon: 'checkmark.circle',
    description: 'Spot important behaviors that need better tests.',
    days: [1],
    time: '09:00',
    prompt:
      'Review recent code changes and their tests. Identify important behaviors and edge cases that are not covered. Suggest a short prioritized list of meaningful tests, explaining what each would catch. Do not modify files.',
  },
  {
    name: 'Weekly changelog',
    icon: 'note.text',
    description: 'Turn this week’s commits into a readable release summary.',
    days: [5],
    time: '16:00',
    prompt:
      'Summarize the last seven days of commits as a draft changelog. Group user-visible changes into features, improvements and fixes, and link to relevant commits. Call out breaking changes if any. Do not modify files or publish anything.',
  },
  {
    name: 'Documentation check',
    icon: 'book',
    description: 'Find documentation that no longer matches the code.',
    days: [3],
    time: '09:00',
    prompt:
      'Compare recent code changes with the repository documentation. Find outdated instructions, missing configuration details and examples that no longer match the implementation. Report specific documentation updates with file references. Do not modify files.',
  },
  {
    name: 'Dependency health check',
    icon: 'shield',
    description: 'Review dependencies for maintenance and security concerns.',
    days: [1],
    time: '10:00',
    prompt:
      'Review dependency manifests and lockfiles for maintenance and security concerns. Use available audit tools without installing or updating dependencies. Report confirmed issues, evidence and practical next steps, and clearly note anything you could not verify. Do not modify files.',
  },
]
function useTemplate(template) {
  edit()
  Object.assign(draft.value, {
    name: template.name,
    prompt: template.prompt,
    days: [...template.days],
    time: template.time,
  })
}
const weekdays = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
const frequency = ref('weekly')
// Interval automations repeat every N minutes; the backend enforces the same bounds.
const minInterval = 5
const maxInterval = 7 * 24 * 60
const intervalAmount = ref(30)
const intervalUnit = ref('minutes')
const intervalMinutes = computed(() => Number(intervalAmount.value) * (intervalUnit.value === 'hours' ? 60 : 1))
const workspace = computed(() => props.state.workspaces.find((p) => p.id === draft.value?.workspaceID))
function edit(item) {
  closeMenu()
  tab.value = 'configuration'
  error.value = ''
  notice.value = ''
  frequency.value = item?.interval
    ? 'interval'
    : !item || item.days?.length
      ? item?.days?.length === 7
        ? 'daily'
        : 'weekly'
      : 'once'
  const hours = item?.interval && item.interval % 60 === 0
  intervalUnit.value = hours ? 'hours' : 'minutes'
  intervalAmount.value = item?.interval ? (hours ? item.interval / 60 : item.interval) : 30
  draft.value = item
    ? JSON.parse(JSON.stringify(item))
    : {
        id: '',
        name: '',
        workspaceID: props.state.selectedWorkspaceID || props.state.workspaces[0]?.id || '',
        repositoryID: '',
        agent: props.state.preferences.defaultAgent || 'claude',
        prompt: '',
        enabled: true,
        days: [1, 2, 3, 4, 5],
        time: '09:00',
        date: '',
        timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      }
  if (!item) chooseRepository()
  nextTick(() => document.querySelector('.automation-detail-heading h1')?.focus())
}
function cancel() {
  draft.value = null
  error.value = ''
  confirmingClear.value = false
  nextTick(() => document.querySelector('.automations-heading h1')?.focus())
}
function chooseRepository() {
  draft.value.repositoryID = repositories(workspace.value)[0]?.id || ''
}
async function submitConfiguration() {
  selectTab('configuration')
  await nextTick()
  document.getElementById('automation-configuration-form')?.requestSubmit()
}
async function save() {
  busy.value = true
  error.value = ''
  try {
    const previousIDs = new Set((props.state.automations || []).map((item) => item.id))
    const savedState = await call('SaveAutomation', {
      ...draft.value,
      days: frequency.value === 'daily' ? [0, 1, 2, 3, 4, 5, 6] : frequency.value === 'weekly' ? draft.value.days : [],
      interval: frequency.value === 'interval' ? intervalMinutes.value : 0,
    })
    const saved = savedState.automations.find((item) =>
      draft.value.id ? item.id === draft.value.id : !previousIDs.has(item.id),
    )
    emit('state', savedState)
    if (saved) draft.value = JSON.parse(JSON.stringify(saved))
    notice.value = 'Automation saved.'
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
  }
}
async function runNow(id) {
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    emit('state', await call('RunAutomation', id))
    notice.value = 'Automation started.'
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
  }
}
async function remove(id) {
  busy.value = true
  error.value = ''
  try {
    emit('state', await call('DeleteAutomation', id))
    notice.value = 'Automation deleted.'
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
  }
}
function dateLabel(value) {
  return value && !value.startsWith('0001-')
    ? new Date(value).toLocaleString(undefined, {
        year: 'numeric',
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      })
    : ''
}
function intervalLabel(minutes) {
  if (minutes % 60) return `Every ${minutes} minutes`
  return minutes === 60 ? 'Every hour' : `Every ${minutes / 60} hours`
}
function schedule(item) {
  if (item.interval) return intervalLabel(item.interval)
  const days = [...new Set(item.days || [])].sort().join(',')
  const label =
    days === '0,1,2,3,4,5,6'
      ? 'Every day'
      : days === '1,2,3,4,5'
        ? 'Weekdays'
        : item.days?.length
          ? item.days.map((d) => weekdays[d]).join(', ')
          : item.date
  return `${label} · ${item.time}`
}
</script>
<template>
  <section class="automations-page content-page" aria-label="Automations">
    <template v-if="!draft">
      <header class="automations-heading">
        <div>
          <h1 tabindex="-1">Automations</h1>
        </div>
        <button class="standard-button primary" :disabled="!state.workspaces.length || busy" @click="edit()">
          <Icon name="plus" :size="13" />New Automation
        </button>
      </header>
      <div v-if="state.automations?.length" class="automations-toolbar">
        <label class="automation-search"
          ><Icon name="magnifyingglass" :size="14" /><input
            v-model="query"
            type="search"
            aria-label="Search automations"
            placeholder="Search automations…"
            autocorrect="off"
            autocapitalize="off"
            spellcheck="false"
        /></label>
        <div class="theme-select general-select">
          <select v-model="filter" aria-label="Filter automations">
            <option value="all">All automations</option>
            <option value="enabled">Enabled</option>
            <option value="disabled">Disabled</option></select
          ><Icon name="chevron.up.chevron.down" :size="10" />
        </div>
      </div>
      <p v-if="error && !draft" class="error" role="alert">{{ error }}</p>
      <p v-if="notice" class="automation-notice" role="status">{{ notice }}</p>
      <div class="automation-list" :class="{ 'is-empty': !state.automations?.length }" :aria-busy="busy">
        <div v-if="!state.automations?.length" class="automation-empty">
          <Icon name="bot" :size="36" />
          <h2>No automations yet</h2>
          <p>
            {{
              state.workspaces.length
                ? 'Put recurring work on autopilot. Start with a template or create your own.'
                : 'Add a workspace to create your first automation.'
            }}
          </p>
          <button class="standard-button" :disabled="!state.workspaces.length || busy" @click="edit()">
            Create from Scratch
          </button>
          <div class="automation-template-heading">Templates</div>
          <div class="automation-templates" aria-label="Automation templates">
            <button
              v-for="template in templates"
              :key="template.name"
              class="automation-template"
              :disabled="!state.workspaces.length || busy"
              @click="useTemplate(template)"
            >
              <Icon :name="template.icon" :size="19" />
              <span class="automation-template-name">{{ template.name }}</span>
              <span class="automation-template-description">{{ template.description }}</span>
              <span class="automation-template-schedule"><Icon name="clock" :size="12" />{{ schedule(template) }}</span>
            </button>
          </div>
        </div>
        <div v-else-if="!filtered.length" class="automation-empty">
          <Icon name="magnifyingglass" :size="30" />
          <h2>No matching automations</h2>
          <p>Try another search or status.</p>
          <button class="standard-button" @click="clearFilters">Clear Filters</button>
        </div>
        <article v-for="item in filtered" :key="item.id" class="automation-row">
          <div class="automation-identity">
            <img class="automation-agent" :src="agentIcon(item.agent, appearance)" :alt="agentName(item.agent)" />
            <div class="automation-details">
              <div class="automation-title">
                <h2>
                  <button
                    class="automation-title-button"
                    :title="item.prompt"
                    :aria-label="'Open ' + item.name"
                    @click="edit(item)"
                  >
                    {{ item.name }}
                  </button>
                </h2>
                <span v-if="!item.enabled" class="automation-status">Disabled</span>
              </div>
              <p class="automation-context">{{ agentName(item.agent) }} · {{ context(item) }}</p>
              <p v-if="item.lastError" class="error" role="alert">{{ item.lastError }}</p>
            </div>
          </div>
          <p class="automation-schedule" :title="item.interval ? undefined : 'Time zone: ' + item.timeZone">
            <Icon name="clock" :size="12" />{{ schedule(item) }}
          </p>
          <div
            class="automation-next-run"
            :title="dateLabel(item.lastRun) ? 'Last started: ' + dateLabel(item.lastRun) : undefined"
          >
            <span>Next run</span><time v-if="item.enabled" :datetime="item.nextRun">{{ dateLabel(item.nextRun) }}</time
            ><span v-else>—</span>
          </div>
          <div class="automation-actions">
            <button
              class="icon-button"
              :disabled="busy"
              :aria-label="'Options for ' + item.name"
              title="Automation options"
              aria-haspopup="menu"
              :aria-expanded="actionMenu?.id === item.id"
              @click.stop="toggleMenu($event, item)"
              @keydown.down.prevent="toggleMenu($event, item)"
            >
              <Icon name="ellipsis" :size="16" />
            </button>
          </div>
        </article>
      </div>
      <p class="automations-footnote">
        Orchestra must be open to start automations. Missed runs execute once when it reopens.
      </p>
    </template>
    <Teleport to=".app-shell">
      <div
        v-if="actionMenu"
        ref="menuElement"
        class="context-menu automation-menu"
        role="menu"
        :aria-label="'Options for ' + actionMenu.name"
        :style="menuPosition"
        @pointerdown.stop
        @keydown="menuKey"
      >
        <button role="menuitem" @click="menuAction('history')">View Runs</button>
        <button role="menuitem" @click="menuAction('edit')">Edit</button>
        <button role="menuitem" @click="menuAction('run')">Run Now</button>
        <hr role="separator" />
        <button role="menuitem" class="destructive" @click="menuAction('delete')">Delete</button>
      </div>
    </Teleport>
    <template v-if="draft">
      <nav class="automation-breadcrumb" aria-label="Breadcrumb">
        <ol>
          <li><button :disabled="busy" @click="cancel">Automations</button></li>
          <li aria-hidden="true">/</li>
          <li aria-current="page" :title="history?.name || 'New Automation'">
            {{ history?.name || 'New Automation' }}
          </li>
        </ol>
      </nav>
      <header class="automation-detail-heading">
        <div>
          <h1 tabindex="-1" :title="history?.name">{{ history?.name || 'New Automation' }}</h1>
          <div v-if="history" class="automation-heading-meta">
            <span class="automation-history-help">{{ context(history) }}</span>
          </div>
        </div>
        <div class="automation-heading-actions">
          <button v-if="history" class="standard-button" :disabled="busy" @click="runNow(history.id)">Run Now</button>
          <button
            type="button"
            @click="submitConfiguration"
            class="standard-button primary"
            :disabled="busy || (frequency === 'weekly' && !draft.days.length)"
          >
            {{ busy ? 'Saving…' : 'Save' }}
          </button>
        </div>
      </header>
      <div v-if="history" class="automation-tabs" role="tablist" aria-label="Automation sections" @keydown="tabKeys">
        <button
          v-for="value in ['configuration', 'runs']"
          :id="'automation-tab-' + value"
          :key="value"
          role="tab"
          :aria-selected="tab === value"
          :aria-controls="'automation-panel-' + value"
          :tabindex="tab === value ? 0 : -1"
          :disabled="busy"
          @click="selectTab(value)"
        >
          {{ value === 'runs' ? 'Runs' : 'Configuration' }}
        </button>
      </div>
      <p v-if="notice" role="status" class="automation-notice">{{ notice }}</p>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <div
        v-if="history"
        v-show="tab === 'runs'"
        id="automation-panel-runs"
        role="tabpanel"
        aria-labelledby="automation-tab-runs"
        tabindex="0"
        class="automation-history"
      >
        <p class="automation-history-help">
          Records session launches, not whether the agent completed its task. History is kept until you clear it or
          delete the automation.
        </p>
        <p v-if="!runs.length" class="automation-history-help">No runs recorded yet.</p>
        <ol v-else class="automation-runs">
          <li v-for="run in runs" :key="run.id">
            <div class="automation-run-heading">
              <time :datetime="run.startedAt">{{ dateLabel(run.startedAt) }}</time
              ><span>{{ runStatus(run) }}</span>
            </div>
            <p class="automation-history-help">
              {{
                run.trigger === 'scheduled'
                  ? 'Scheduled'
                  : run.trigger === 'manual'
                    ? 'Run now'
                    : 'Imported last known run · Trigger and original configuration unavailable'
              }}
            </p>
            <p v-if="run.error" class="error">{{ run.error }}</p>
            <details v-if="run.trigger !== 'legacy'">
              <summary>{{ run.name }} · {{ agentName(run.agent) }}</summary>
              <pre>{{ run.prompt }}</pre>
            </details>
            <button v-if="runWorkspace(run)" class="standard-button" @click="openRun(run)">Open Session</button>
            <p v-else-if="run.sessionID" class="automation-history-help">Session deleted</p>
          </li>
        </ol>
        <footer v-if="runs.length">
          <template v-if="confirmingClear"
            ><p>Clear all run records? Sessions will be kept.</p>
            <button class="standard-button" :disabled="busy" @click="confirmingClear = false">Cancel</button
            ><button class="standard-button destructive" :disabled="busy" @click="clearHistory">
              Clear History
            </button></template
          >
          <button v-else class="standard-button" @click="confirmingClear = true">Clear History…</button>
        </footer>
      </div>
      <div
        v-show="tab === 'configuration'"
        id="automation-panel-configuration"
        :role="history ? 'tabpanel' : undefined"
        :aria-labelledby="history ? 'automation-tab-configuration' : undefined"
        class="automation-editor"
      >
        <form
          id="automation-configuration-form"
          @submit.prevent="save"
          @keydown.enter="
            ($event.metaKey || $event.ctrlKey) && ($event.preventDefault(), $event.currentTarget.requestSubmit())
          "
        >
          <fieldset :disabled="busy" class="settings-groups general-settings">
            <section class="settings-group" aria-labelledby="automation-general-title">
              <h2 id="automation-general-title" class="settings-group-title">General</h2>
              <div class="settings-card">
                <div class="setting-row">
                  <label for="automation-name">Name</label>
                  <input
                    id="automation-name"
                    v-model="draft.name"
                    class="automation-field automation-name-field"
                    autofocus
                    required
                    placeholder="e.g. Morning repository review"
                    autocorrect="off"
                    autocapitalize="off"
                  />
                </div>
                <div class="setting-row">
                  <div>
                    <label for="automation-enabled">Enabled</label>
                    <p class="muted caption">Disabled automations keep their configuration but never start.</p>
                  </div>
                  <button
                    id="automation-enabled"
                    type="button"
                    class="switch"
                    :class="{ on: draft.enabled }"
                    role="switch"
                    :aria-checked="!!draft.enabled"
                    aria-label="Enabled"
                    @click="draft.enabled = !draft.enabled"
                  >
                    <span />
                  </button>
                </div>
              </div>
            </section>
            <section class="settings-group" aria-labelledby="automation-trigger-title">
              <h2 id="automation-trigger-title" class="settings-group-title">Trigger</h2>
              <div class="settings-card">
                <div class="setting-row">
                  <div>
                    <label for="automation-frequency">Schedule</label>
                    <p class="muted caption">
                      {{
                        frequency === 'interval'
                          ? `The first run starts one interval after saving. The minimum is ${minInterval} minutes.`
                          : 'Time zone: ' + draft.timeZone
                      }}
                    </p>
                  </div>
                  <div class="theme-select general-select">
                    <select id="automation-frequency" v-model="frequency">
                      <option value="once">Once</option>
                      <option value="daily">Every day</option>
                      <option value="weekly">Selected weekdays</option>
                      <option value="interval">Repeat at an interval</option></select
                    ><Icon name="chevron.up.chevron.down" :size="10" />
                  </div>
                </div>
                <div v-if="frequency === 'interval'" class="setting-row">
                  <label for="automation-interval">Repeat Every</label>
                  <div class="automation-interval-controls">
                    <input
                      id="automation-interval"
                      v-model.number="intervalAmount"
                      type="number"
                      class="automation-field automation-interval"
                      :min="intervalUnit === 'hours' ? 1 : minInterval"
                      :max="intervalUnit === 'hours' ? maxInterval / 60 : maxInterval"
                      step="1"
                      required
                    />
                    <div class="theme-select general-select automation-interval-unit">
                      <select v-model="intervalUnit" aria-label="Interval unit">
                        <option value="minutes">minutes</option>
                        <option value="hours">hours</option></select
                      ><Icon name="chevron.up.chevron.down" :size="10" />
                    </div>
                  </div>
                </div>
                <div v-if="frequency === 'once'" class="setting-row">
                  <label for="automation-date">Date</label>
                  <input id="automation-date" v-model="draft.date" type="date" class="automation-field" required />
                </div>
                <div v-if="frequency !== 'interval'" class="setting-row">
                  <label for="automation-time">Time</label>
                  <input id="automation-time" v-model="draft.time" type="time" class="automation-field" required />
                </div>
                <fieldset v-if="frequency === 'weekly'" class="setting-row weekdays">
                  <legend class="automation-days-label">Days</legend>
                  <div class="mode-switch automation-days">
                    <label v-for="(day, index) in weekdays" :key="day" :class="{ active: draft.days.includes(index) }"
                      ><input v-model="draft.days" type="checkbox" :value="index" />{{ day }}</label
                    >
                  </div>
                </fieldset>
              </div>
            </section>
            <section class="settings-group" aria-labelledby="automation-action-title">
              <h2 id="automation-action-title" class="settings-group-title">Action</h2>
              <div class="settings-card">
                <div class="setting-row">
                  <label for="automation-agent">Agent</label>
                  <div class="theme-select automation-agent-picker">
                    <img :src="agentIcon(draft.agent, appearance)" alt="" /><select
                      id="automation-agent"
                      v-model="draft.agent"
                      required
                    >
                      <option v-for="agent in agents" :key="agent.id" :value="agent.id">
                        {{ agent.name }}
                      </option></select
                    ><Icon name="chevron.up.chevron.down" :size="10" />
                  </div>
                </div>
                <div class="setting-row">
                  <label for="automation-workspace">Workspace</label>
                  <div class="theme-select general-select">
                    <select id="automation-workspace" v-model="draft.workspaceID" required @change="chooseRepository">
                      <option v-for="p in state.workspaces" :key="p.id" :value="p.id">
                        {{ workspaceTitle(p) }}
                      </option></select
                    ><Icon name="chevron.up.chevron.down" :size="10" />
                  </div>
                </div>
                <div class="setting-row">
                  <label for="automation-repository">Repository</label>
                  <div class="theme-select general-select">
                    <select id="automation-repository" v-model="draft.repositoryID" required>
                      <option v-for="repo in repositories(workspace)" :key="repo.id" :value="repo.id">
                        {{ repo.name || repo.directory }}
                      </option></select
                    ><Icon name="chevron.up.chevron.down" :size="10" />
                  </div>
                </div>
                <div class="setting-row automation-prompt">
                  <label for="automation-prompt">Prompt</label>
                  <textarea
                    id="automation-prompt"
                    v-model="draft.prompt"
                    required
                    rows="6"
                    placeholder="Describe the task your agent should complete…"
                    autocorrect="off"
                    autocapitalize="off"
                    spellcheck="false"
                  />
                </div>
              </div>
            </section>
          </fieldset>
        </form>
      </div>
    </template>
  </section>
</template>
<style scoped>
/* Hallmark · pre-emit critique: P4 H4 E4 S4 R5 V3 · existing Orchestra tokens. */
.automations-page {
  --page-inline: 24px;
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 14px;
  padding: 24px;
  min-height: 0;
  min-width: 0;
  color: var(--text);
  background: var(--canvas);
  overflow: hidden;
}
.automations-page > * {
  flex-shrink: 0;
}
.automations-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
  flex-wrap: wrap;
}
.automations-heading h1 {
  font-size: calc(16px * var(--ui-font-scale, 1));
  line-height: calc(22px * var(--ui-font-scale, 1));
  margin: 0;
  font-weight: 600;
}
.automations-heading .standard-button {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}
.automations-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.automation-search {
  display: flex;
  align-items: center;
  gap: 8px;
  border: 1px solid var(--rule);
  border-radius: 7px;
  padding: 0 10px;
  background: var(--surface);
  color: var(--muted);
  flex: 0 1 320px;
  min-width: 0;
}
.automation-search:focus-within {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.automation-search input {
  border: 0;
  outline: 0;
  box-shadow: none;
  background: transparent;
  padding: 8px 0;
  width: 100%;
  min-width: 0;
}
.automation-list {
  flex: 1;
  min-height: 0;
  overflow: auto;
  /* The rule spans the rows, not the padding that reaches the window's edge. */
  background: linear-gradient(var(--rule), var(--rule)) top / 100% 1px no-repeat content-box;
}
.automation-list.is-empty {
  background: none;
}
.automation-templates {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 280px), 1fr));
  gap: 12px;
  width: 100%;
  max-width: 1080px;
  margin: 0;
}
.automation-template-heading {
  width: 100%;
  max-width: 1080px;
  margin-top: 28px;
  text-align: left;
  color: var(--muted);
  font-size: calc(12px * var(--ui-font-scale, 1));
}
.automation-template {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 10px;
  padding: 18px;
  border: 1px solid var(--rule);
  border-radius: 10px;
  background: var(--surface);
  color: var(--text);
  text-align: left;
  overflow-wrap: anywhere;
}
.automation-template:not(:disabled):hover {
  border-color: var(--accent);
  background: var(--selection);
}
.automation-template:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.automation-template-name {
  font-size: calc(13px * var(--ui-font-scale, 1));
  font-weight: 600;
}
.automation-template-description,
.automation-template-schedule {
  color: var(--muted);
  font-size: calc(12px * var(--ui-font-scale, 1));
  line-height: 1.5;
}
.automation-template-schedule {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-top: auto;
  padding-top: 4px;
}
.automation-row {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(130px, 170px) minmax(130px, 160px) auto;
  align-items: center;
  gap: 20px;
  padding: 16px 0;
  border-bottom: 1px solid var(--rule);
}
.automation-identity {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  min-width: 0;
}
.automation-agent {
  width: 20px;
  height: 20px;
  flex-shrink: 0;
  margin-top: 2px;
}
.automation-details {
  flex: 1;
  min-width: 0;
}
.automation-title {
  display: flex;
  align-items: baseline;
  gap: 10px;
  flex-wrap: wrap;
}
.automation-title h2 {
  font-size: calc(13px * var(--ui-font-scale, 1));
  line-height: calc(19px * var(--ui-font-scale, 1));
  font-weight: 600;
  overflow-wrap: anywhere;
}
.automation-status,
.automation-context,
.automation-schedule,
.automation-next-run,
.automations-footnote,
.automation-notice {
  color: var(--muted);
  font-size: calc(12px * var(--ui-font-scale, 1));
}
.automation-context {
  margin-top: 3px;
  overflow-wrap: anywhere;
}
.automation-schedule {
  display: flex;
  align-items: center;
  gap: 5px;
  overflow-wrap: anywhere;
  line-height: 1.5;
}
.automation-schedule .symbol {
  flex-shrink: 0;
}
.automation-next-run {
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.automation-next-run time {
  color: var(--text);
  line-height: 1.5;
}
.automation-menu {
  min-width: 150px;
}
.automation-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.automation-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 56px 24px;
  text-align: center;
  min-height: min(340px, 100%);
}
.automation-empty > .symbol,
.automation-empty p {
  color: var(--muted);
}
.automation-empty h2 {
  font-size: calc(15px * var(--ui-font-scale, 1));
  font-weight: 600;
}
.automation-empty p {
  max-width: 360px;
  line-height: 1.5;
}
.automations-footnote {
  line-height: 1.5;
}
.automation-editor {
  width: 100%;
  min-width: 0;
  padding: 8px 0 24px;
}
.automation-heading-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
}
.automation-editor fieldset {
  border: 0;
  padding: 0;
  margin: 0;
  min-width: 0;
}
.automation-editor .setting-row > label {
  flex-shrink: 0;
}
.automation-field {
  width: 200px;
  max-width: 100%;
  height: 30px;
  padding: 0 10px;
  background: var(--canvas);
  border-radius: 8px;
  font-size: calc(12px * var(--ui-font-scale, 1));
}
.automation-name-field {
  width: 320px;
}
.automation-interval-controls {
  display: flex;
  gap: 8px;
  width: 200px;
  max-width: 100%;
}
.automation-interval-controls .automation-interval {
  width: 72px;
  flex-shrink: 0;
}
.automation-interval-controls .automation-interval-unit {
  flex: 1;
  width: auto;
}
.automation-agent-picker img {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
  pointer-events: none;
}
.automation-agent-picker select {
  padding-left: 32px;
}
.automation-days-label {
  float: left;
  padding: 0;
}
.automation-editor .weekdays {
  display: flex;
  flex-wrap: wrap;
}
.automation-days {
  width: auto;
  max-width: 100%;
  flex-wrap: wrap;
  margin-left: auto;
}
.automation-days label {
  position: relative;
  min-width: 40px;
  padding: 7px 6px;
  border-radius: 6px;
  color: var(--muted);
  font-size: calc(12px * var(--ui-font-scale, 1));
  line-height: calc(14px * var(--ui-font-scale, 1));
  font-weight: 500;
  text-align: center;
  cursor: pointer;
}
.automation-days label.active {
  color: var(--text);
  background: var(--selection);
}
.automation-days label:has(input:focus-visible) {
  outline: 2px solid var(--accent);
  outline-offset: 1px;
}
.automation-days input {
  position: absolute;
  inset: 0;
  opacity: 0;
  margin: 0;
  cursor: pointer;
}
.automation-prompt {
  flex-direction: column;
  align-items: stretch;
  gap: 10px;
}
.automation-prompt textarea {
  width: 100%;
  min-height: 120px;
  padding: 9px 10px;
  background: var(--canvas);
  border-radius: 8px;
  line-height: 1.5;
  resize: vertical;
}
@media (max-width: 850px) {
  .automation-editor .setting-row:has(input, .automation-days) {
    align-items: stretch;
    flex-direction: column;
    gap: 10px;
  }
  .automation-field,
  .automation-name-field,
  .automation-interval-controls,
  .automation-editor .theme-select {
    width: 100%;
  }
  .automation-days {
    margin-left: 0;
  }
}
.error {
  color: var(--status-deleted);
  overflow-wrap: anywhere;
}
@media (max-width: 1150px) {
  .automation-row {
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 10px 16px;
  }
  .automation-identity {
    grid-column: 1;
  }
  .automation-actions {
    grid-column: 2;
    grid-row: 1;
  }
  .automation-schedule {
    grid-column: 1;
    padding-left: 30px;
  }
  .automation-next-run {
    grid-column: 1 / -1;
    padding-left: 30px;
    flex-direction: row;
    flex-wrap: wrap;
    gap: 6px;
  }
}
@media (max-width: 760px) {
  .automations-page {
    padding: 22px 16px 12px;
    gap: 14px;
  }
  .automation-row {
    padding: 14px 0;
  }
}
</style>

<style scoped>
.automation-title-button {
  color: var(--text);
  font: inherit;
  text-align: left;
  background: none;
  border: 0;
  padding: 0;
  cursor: pointer;
  overflow-wrap: anywhere;
}
.automation-title-button:hover {
  text-decoration: underline;
}
.automation-title-button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
  border-radius: 3px;
}
.automation-history {
  width: 100%;
  min-width: 0;
}
.automation-history header,
.automation-run-heading,
.automation-history footer {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.automation-history header {
  justify-content: space-between;
}
.automation-history h2 {
  margin: 0;
  overflow-wrap: anywhere;
  min-width: 0;
  flex: 1;
}
.automation-history-help {
  color: var(--muted);
  font-size: calc(13px * var(--ui-font-scale, 1));
  overflow-wrap: anywhere;
}
.automation-runs {
  list-style: none;
  padding: 0;
  margin: 16px 0;
}
.automation-runs li {
  border-top: 1px solid var(--rule);
  padding: 16px 0;
  overflow-wrap: anywhere;
}
.automation-run-heading {
  justify-content: space-between;
  font-size: calc(13px * var(--ui-font-scale, 1));
}
.automation-runs details {
  margin: 12px 0;
}
.automation-runs summary {
  cursor: pointer;
}
.automation-runs pre {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  font: inherit;
  font-size: calc(13px * var(--ui-font-scale, 1));
  background: var(--surface);
  padding: 12px;
  border-radius: 6px;
}
</style>

<style scoped>
/* Hallmark · pre-emit critique: P4 H4 E4 S4 R5 V3 · existing Orchestra tokens. */
.automation-breadcrumb ol {
  display: flex;
  align-items: center;
  gap: 8px;
  list-style: none;
  margin: 0;
  padding: 0;
  min-width: 0;
  color: var(--muted);
  font-size: calc(12px * var(--ui-font-scale, 1));
}
.automation-breadcrumb li:last-child {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.automation-breadcrumb button {
  padding: 0;
  border: 0;
  background: none;
  color: var(--muted);
  font: inherit;
  cursor: pointer;
}
.automation-breadcrumb button:hover {
  color: var(--text);
}
.automation-breadcrumb button:focus-visible,
.automation-tabs button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
  border-radius: 3px;
}
.automation-detail-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}
.automation-detail-heading > div:first-child {
  min-width: 0;
  flex: 1;
}
.automation-heading-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}
.automation-detail-heading h1 {
  font-size: calc(16px * var(--ui-font-scale, 1));
  font-weight: 600;
  line-height: 1.4;
  margin: 2px 0 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.automation-detail-heading h1:focus {
  outline: none;
}
.automation-detail-heading .standard-button {
  white-space: nowrap;
  flex-shrink: 0;
}
.automation-tabs {
  display: flex;
  gap: 20px;
  border-bottom: 1px solid var(--rule);
}
.automation-tabs button {
  padding: 10px 0;
  border: 0;
  border-bottom: 2px solid transparent;
  background: none;
  color: var(--muted);
  font: inherit;
  font-size: calc(13px * var(--ui-font-scale, 1));
  cursor: pointer;
}
.automation-tabs button:hover {
  color: var(--text);
}
.automation-tabs button[aria-selected='true'] {
  color: var(--text);
  border-bottom-color: var(--accent);
}
.automation-tabs button:active,
.automation-breadcrumb button:active {
  color: var(--accent);
}
.automation-tabs button:disabled,
.automation-breadcrumb button:disabled {
  opacity: 0.5;
  cursor: default;
}
.automation-editor footer,
.automation-history footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>

<style scoped>
.automations-page > .automation-editor,
.automations-page > .automation-history {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  scrollbar-gutter: stable;
}
/* Lists scroll at the window's edge, where the scrollbar belongs, and keep the page's
   margins inside. */
.automations-page > :is(.automation-list, .automation-editor, .automation-history) {
  width: auto;
  margin-inline: calc(-1 * var(--page-inline));
  padding-inline: var(--page-inline);
}
.automation-editor form {
  max-width: var(--page-content-width);
}
.automation-history > * {
  max-width: 900px;
}
</style>
