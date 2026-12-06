<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { call, on, openURL } from '../shared/api'
import { renderMarkdown } from '../shared/markdown'
import {
  botColorStyle,
  botGroups,
  botMessageVisible,
  botStatus,
  computerLabel,
  journalDayLabel,
  routineProgress,
  routineSchedule,
  screenKey,
  screenPoint,
  stepStatus,
} from '../shared/bot'
import Icon from './Icon.vue'
import { Renderer } from '@openuidev/vue-lang'
import { actionMessage, botLibrary, setBotLinkOpener, splitReply } from '../shared/botUI'

const emit = defineEmits(['settings'])
setBotLinkOpener(openURL)
// Assistant replies may hold ```openui blocks that render as components; user text stays Markdown.
const replyParts = (m) => (m.role === 'assistant' ? splitReply(m.text) : [{ kind: 'markdown', text: m.text }])
const rich = (m) => m.role === 'assistant' && m.text.includes('```openui')

const bot = ref(null)
const draft = ref('')
const error = ref('')
const busy = ref(false)
const thread = ref(null)
const composer = ref(null)
let stick = true

const status = computed(() => botStatus(bot.value))
const groups = computed(() =>
  botGroups((bot.value?.messages || []).filter((m) => botMessageVisible(m, bot.value.replying))),
)
const modelName = computed(() => bot.value?.models.find((m) => m.id === bot.value.model)?.name || 'Claude')

function apply(state) {
  bot.value = { ...state, messages: state.messages || [], models: state.models || [] }
  follow()
}
async function run(fn) {
  error.value = ''
  busy.value = true
  try {
    const state = await fn()
    if (state) apply(state)
    return true
  } catch (e) {
    error.value = String(e?.message || e)
    return false
  } finally {
    busy.value = false
  }
}
// Keep the newest reply in view unless the user scrolled up to read.
function scrolled() {
  const el = thread.value
  if (el) stick = el.scrollHeight - el.scrollTop - el.clientHeight < 48
}
function follow(force = false) {
  if (!force && !stick) return
  nextTick(() => {
    if (thread.value) thread.value.scrollTop = thread.value.scrollHeight
  })
}
async function send() {
  const text = draft.value.trim()
  if (!text || bot.value?.replying || bot.value?.paused) return
  stick = true
  if (await run(() => call('SendBotMessage', text))) draft.value = ''
  composer.value?.focus()
}
// A button or form in a reply sends the user's next message, or opens a link.
function replyAction(event) {
  if (event?.type === 'open_url') return openURL(event.params?.url)
  const text = actionMessage(event)
  if (!text) return
  if (bot.value?.paused) return (error.value = 'The bot is paused. Resume it to send messages.')
  if (bot.value?.replying) return (error.value = 'Wait for the current reply or stop it.')
  stick = true
  run(() => call('SendBotMessage', text))
}
function composerKey(event) {
  if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault()
    send()
  }
}
// Erasing deletes everything the bot installed, so it takes a second click.
const confirmErase = ref(false)
async function erase() {
  if (!confirmErase.value) return (confirmErase.value = true)
  confirmErase.value = false
  await run(() => call('EraseBotComputer'))
}
function linkClick(event) {
  const link = event.target.closest('a')
  if (!link) return
  event.preventDefault()
  openURL(link.href)
}
function time(ms) {
  return new Date(ms).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })
}

// The screen view polls the desktop while it is visible; it shows nothing when it is off.
const screenOpen = ref(false)
const screen = ref('')
let screenTimer = 0
let screenBusy = false
async function refreshScreen() {
  if (screenBusy) return
  screenBusy = true
  try {
    screen.value = (await call('BotScreen')) || ''
  } catch {
    // Keep the last frame; the desktop state explains why it stopped.
  } finally {
    screenBusy = false
  }
}
watch(
  () => screenOpen.value && bot.value?.desktop?.status === 'running',
  (live) => {
    clearInterval(screenTimer)
    if (!live) return (screen.value = '')
    refreshScreen()
    screenTimer = setInterval(refreshScreen, 1000)
  },
)
// The screen starts in watching mode; the user's input reaches the desktop only after they
// take control, so a stray click cannot disturb what the bot is doing.
const control = ref(false)
watch(screen, (frame) => frame || (control.value = false))
function setControl(on) {
  control.value = on
  if (on) nextTick(() => document.querySelector('.bot-screen-view')?.focus())
}
// The user's clicks, scrolls and keys go to the desktop in order, and the view refreshes
// right after each so the result shows without waiting for the next poll.
let inputQueue = Promise.resolve()
function sendInput(name, input) {
  if (!control.value) return
  inputQueue = inputQueue
    .then(() => call('BotScreenInput', name, input))
    .then(() => setTimeout(refreshScreen, 150))
    .catch((e) => (error.value = String(e?.message || e)))
}
function screenClick(event, button = 'left') {
  sendInput('click', { ...screenPoint(event, event.currentTarget), button })
}
let wheel = 0
function screenWheel(event) {
  wheel += event.deltaY
  const steps = Math.trunc(wheel / 60)
  if (!steps) return
  wheel -= steps * 60
  sendInput('scroll', {
    ...screenPoint(event, event.currentTarget),
    direction: steps > 0 ? 'down' : 'up',
    amount: Math.min(Math.abs(steps), 10),
  })
}
function screenKeydown(event) {
  if (!control.value) return
  const input = screenKey(event)
  if (!input) return
  event.preventDefault()
  event.stopPropagation()
  sendInput(input.name, input.input)
}
function toggleScreen(open) {
  screenOpen.value = open
  control.value = false
  nextTick(() => document.querySelector(open ? '.bot-screen-bar button' : '.bot-show-screen')?.focus())
}

// The details panel stays open or hidden as the user left it.
const panelKey = 'orchestra.botPanel'
const panelOpen = ref(true)
try {
  panelOpen.value = localStorage.getItem(panelKey) !== 'hidden'
} catch {
  // Storage is optional.
}
function setPanel(open) {
  panelOpen.value = open
  try {
    localStorage.setItem(panelKey, open ? 'shown' : 'hidden')
  } catch {
    // Storage is optional.
  }
  nextTick(() => document.querySelector(open ? '.bot-panel-close' : '.bot-title')?.focus())
}

// Scheduled tasks count down to their next run.
const now = ref(Date.now())
const clock = setInterval(() => (now.value = Date.now()), 20_000)
const routines = computed(() => [...(bot.value?.routines || [])].sort((a, b) => a.next - b.next))
const toggleRoutine = (r) => run(() => call('SetBotRoutinePaused', r.id, !r.paused))
const cancelRoutine = (r) => run(() => call('CancelBotRoutine', r.id))
// What the bot remembers about the user. A memory edits in place; Enter or leaving the field
// saves it, Escape keeps it as it was.
const memory = computed(() => bot.value?.memory || [])
const editing = ref('')
const memoryDraft = ref('')
const newMemory = ref('')
function editMemory(m) {
  editing.value = m.id
  memoryDraft.value = m.text
  nextTick(() => document.querySelector('.bot-memory-input')?.focus())
}
async function saveMemory(m) {
  if (editing.value !== m.id) return
  editing.value = ''
  const text = memoryDraft.value.trim()
  if (text && text !== m.text) await run(() => call('SetBotMemory', m.id, text))
}
async function addMemory() {
  const text = newMemory.value.trim()
  if (!text) return
  await run(() => call('SetBotMemory', '', text))
  if (!error.value) newMemory.value = ''
}
const forgetMemory = (m) => run(() => call('ForgetBotMemory', m.id))
const memoryTitle = (m) =>
  `${m.source === 'bot' ? `Remembered by ${bot.value.name}` : 'Added by you'}, ${time(m.updatedAt)}`
// The journal loads a page of days at a time, and again after each reply, which may have
// added to it.
const journal = ref([])
const journalMore = ref(false)
async function loadJournal(more = false) {
  try {
    const days = (await call('BotJournal', more ? journal.value.at(-1)?.day || '' : '')) || []
    journal.value = more ? [...journal.value, ...days] : days
    journalMore.value = days.length === journalPage
  } catch {
    // The journal is optional.
  }
}
const journalPage = 7
const forgetEntry = (day, e) =>
  run(async () => {
    await call('ForgetBotJournalEntry', day, e.index, e.text)
    await loadJournal()
  })
watch(
  () => bot.value?.replying,
  (replying, before) => before && !replying && loadJournal(),
)
const connectors = computed(() => (bot.value?.connectors || []).map((name) => name.replace(/^claude\.ai /, '')))

// The panel shows a small, slow-refreshing view of the desktop while it runs.
const thumb = ref('')
let thumbTimer = 0
async function refreshThumb() {
  try {
    thumb.value = (await call('BotScreen')) || ''
  } catch {
    // Keep the last frame.
  }
}
watch(
  () => panelOpen.value && !screenOpen.value && bot.value?.desktop?.status === 'running',
  (live) => {
    clearInterval(thumbTimer)
    if (!live) return (thumb.value = '')
    refreshThumb()
    thumbTimer = setInterval(refreshThumb, 5000)
  },
)

// Ideas for a first message; each fills the composer so the user can adjust it.
const suggestions = [
  { icon: 'clock', text: 'Every weekday at 9:00, tell me what needs my attention today' },
  { icon: 'arrow.clockwise', text: 'Every 30 minutes, let me know if an important email arrives' },
  { icon: 'terminal', text: 'Set up a Python environment on your computer' },
]
function suggest(text) {
  draft.value = text
  nextTick(() => composer.value?.focus())
}

const stops = []
onMounted(async () => {
  stops.push(
    on('bot', apply),
    on('bot-delta', ({ id, delta }) => {
      const message = bot.value?.messages.find((m) => m.id === id)
      if (!message) return
      message.text += delta
      follow()
    }),
  )
  await run(() => call('BotState'))
  follow(true)
  loadJournal()
  nextTick(() => document.querySelector('.bot-page h1')?.focus())
})
onBeforeUnmount(() => {
  stops.forEach((stop) => stop())
  clearInterval(screenTimer)
  clearInterval(thumbTimer)
  clearInterval(clock)
})
</script>

<template>
  <section
    class="bot-page"
    :class="{ 'with-screen': screenOpen }"
    :style="botColorStyle(bot?.color)"
    :aria-label="bot?.name || 'Bot'"
  >
    <div class="bot-main">
      <h1 class="bot-header" tabindex="-1">
        <button
          class="bot-title"
          :aria-expanded="bot && !screenOpen ? panelOpen : undefined"
          :title="panelOpen ? 'Hide Details' : 'Show Details'"
          :disabled="!bot || screenOpen"
          @click="setPanel(!panelOpen)"
        >
          <span class="bot-avatar tiny" :class="{ busy: bot?.replying }"><Icon name="bot.message" :size="12" /></span
          >{{ bot?.name || 'Bot' }}
        </button>
      </h1>
      <div v-if="!bot" class="bot-empty">
        <p v-if="error" class="error" role="alert">{{ error }}</p>
        <span v-else class="spinner" />
      </div>
      <template v-else>
        <div
          ref="thread"
          class="bot-thread"
          role="log"
          aria-live="polite"
          aria-label="Conversation"
          @scroll="scrolled"
          @click="linkClick"
        >
          <div v-if="!bot.messages.length" class="bot-empty">
            <span class="bot-orb"><Icon name="bot.message" :size="30" /></span>
            <h2>Hi, I'm {{ bot.name }}</h2>
            <p class="muted">
              I work on my own computer and can check things for you later. Replies come from {{ modelName }}.
            </p>
            <div class="bot-suggestions">
              <button v-for="item in suggestions" :key="item.text" class="bot-suggestion" @click="suggest(item.text)">
                <Icon :name="item.icon" :size="14" /><span>{{ item.text }}</span>
              </button>
            </div>
          </div>
          <template v-for="group in groups" :key="group.id">
            <p class="bot-time">{{ time(group.at) }}</p>
            <article
              v-for="m in group.messages"
              :key="m.id"
              class="bot-message"
              :class="[m.role, { failed: m.error, rich: rich(m) }]"
              :aria-label="m.role === 'user' ? 'You' : bot.name"
            >
              <p v-if="m.routine" class="bot-routine"><Icon name="clock" :size="11" />{{ m.routine }}</p>
              <div v-if="m.steps?.length" class="bot-steps">
                <details v-for="(step, i) in m.steps" :key="i" class="bot-step">
                  <summary>
                    <Icon name="terminal" :size="12" /><code>{{ step.command }}</code
                    ><span class="bot-step-status" :class="{ failed: step.error || step.exit }">{{
                      stepStatus(step)
                    }}</span>
                  </summary>
                  <pre v-if="step.error || step.output">{{ [step.error, step.output].filter(Boolean).join('\n') }}</pre>
                </details>
              </div>
              <template v-if="m.text">
                <template v-for="(part, i) in replyParts(m)" :key="i">
                  <div v-if="part.kind === 'markdown'" class="markdown" v-html="renderMarkdown(part.text)" />
                  <div v-else class="bot-ui">
                    <Renderer
                      :response="part.text"
                      :library="botLibrary"
                      :is-streaming="m.id === bot.replying && part.open"
                      :on-action="replyAction"
                    />
                  </div>
                </template>
              </template>
              <p v-else-if="m.id === bot.replying" class="bot-typing" :aria-label="`${bot.name} is replying`">
                <span /><span /><span />
              </p>
              <p v-if="m.error" class="bot-error">{{ m.error }}</p>
            </article>
          </template>
        </div>
        <p v-if="error" class="error bot-alert" role="alert">{{ error }}</p>
        <div v-if="bot.paused" class="bot-paused">
          <button class="standard-button" :disabled="busy" @click="run(() => call('SetBotPaused', false))">
            <Icon name="play.fill" :size="12" />Resume
          </button>
        </div>
        <form v-else class="bot-composer" @submit.prevent="send">
          <textarea
            ref="composer"
            v-model="draft"
            rows="1"
            aria-label="Message the bot"
            :placeholder="`Message ${bot.name}…`"
            @keydown="composerKey"
          />
          <button
            v-if="bot.replying"
            type="button"
            class="bot-send"
            aria-label="Stop Reply"
            title="Stop Reply"
            @click="run(() => call('StopBotReply'))"
          >
            <Icon name="stop" :size="14" />
          </button>
          <button
            v-else
            type="submit"
            class="bot-send"
            aria-label="Send"
            title="Send"
            :disabled="!draft.trim() || busy"
          >
            <Icon name="arrow.up" :size="15" />
          </button>
        </form>
      </template>
    </div>
    <section v-if="bot && screenOpen" class="bot-screen" :aria-label="`${bot.name}'s computer`">
      <header class="bot-screen-bar">
        <Icon name="macwindow" :size="15" /><strong>{{ bot.name }}'s computer</strong
        ><span class="muted" role="status">{{
          bot.desktop.status === 'running' ? 'Desktop' : computerLabel(bot.computer)
        }}</span>
        <button
          v-if="bot.computer.status === 'running'"
          class="standard-button"
          :disabled="busy"
          @click="run(() => call('StopBotComputer'))"
        >
          Turn Off
        </button>
        <button class="icon-button" aria-label="Hide Screen" title="Hide Screen" @click="toggleScreen(false)">
          <Icon name="xmark" :size="14" />
        </button>
      </header>
      <div
        class="bot-screen-view"
        :class="{ controlled: control }"
        :tabindex="control ? 0 : undefined"
        :role="control ? 'application' : undefined"
        :aria-label="control ? `${bot.name}'s desktop. Clicks, scrolling and typing go to it.` : undefined"
        @keydown="screenKeydown"
      >
        <img
          v-if="screen"
          :src="screen"
          alt=""
          draggable="false"
          @click="screenClick($event)"
          @contextmenu.prevent="screenClick($event, 'right')"
          @auxclick.prevent="$event.button === 1 && screenClick($event, 'middle')"
          @wheel.prevent="screenWheel"
        />
        <div v-else class="bot-screen-empty">
          <template v-if="['preparing', 'starting'].includes(bot.computer.status) || bot.desktop.status === 'starting'">
            <span class="spinner" />
            <p>{{ bot.desktop.message || bot.computer.message || 'Starting…' }}</p>
          </template>
          <template v-else>
            <p :class="{ error: bot.desktop.status === 'error' || bot.computer.status === 'error' }">
              {{
                bot.desktop.status === 'error'
                  ? bot.desktop.message
                  : bot.computer.status === 'error'
                    ? bot.computer.message
                    : bot.desktop.status === 'running'
                      ? 'Loading the screen…'
                      : 'The desktop is off. Your bot starts it when it needs to see the screen.'
              }}
            </p>
            <button
              v-if="bot.desktop.status !== 'running'"
              class="standard-button"
              :disabled="busy"
              @click="run(() => call('StartBotDesktop'))"
            >
              Start Desktop
            </button>
          </template>
        </div>
      </div>
      <div v-if="screen" class="bot-screen-mode" role="group" aria-label="Screen Mode">
        <button :aria-pressed="!control" :class="{ selected: !control }" @click="setControl(false)">
          <Icon name="eye" :size="13" />Watching
        </button>
        <button :aria-pressed="control" :class="{ selected: control }" @click="setControl(true)">
          <Icon name="cursor.click" :size="13" />Take Control
        </button>
      </div>
    </section>
    <aside v-else-if="bot && panelOpen" class="bot-panel" :aria-label="`${bot.name} details`">
      <div class="bot-panel-bar">
        <button class="icon-button" aria-label="Bot Settings" title="Bot Settings" @click="emit('settings')">
          <Icon name="gearshape" :size="15" />
        </button>
        <button
          class="icon-button bot-panel-close"
          aria-label="Hide Details"
          title="Hide Details"
          @click="setPanel(false)"
        >
          <Icon name="xmark" :size="14" />
        </button>
      </div>
      <header class="bot-identity">
        <span class="bot-orb" :class="{ busy: bot.replying, paused: bot.paused }"
          ><Icon name="bot.message" :size="30"
        /></span>
        <strong class="truncate">{{ bot.name }}</strong>
        <span class="bot-status" :class="{ busy: bot.replying, paused: bot.paused }" role="status">{{ status }}</span>
      </header>

      <section class="bot-section" aria-labelledby="bot-routines-title">
        <h2 id="bot-routines-title">
          Routines<span v-if="routines.length" class="bot-count">{{ routines.length }}</span>
        </h2>
        <ul v-if="routines.length" class="bot-cards">
          <li
            v-for="r in routines"
            :key="r.id"
            class="bot-card bot-routine-card"
            :class="{ off: r.paused }"
            :style="{ '--progress': routineProgress(r, now) }"
          >
            <Icon name="clock" :size="15" />
            <div class="bot-card-text">
              <span class="truncate" :title="r.prompt">{{ r.title }}</span>
              <small class="truncate muted">{{ routineSchedule(r, now) }}</small>
            </div>
            <button
              class="icon-button bot-routine-cancel"
              :aria-label="`Cancel ${r.title}`"
              :title="`Cancel ${r.title}`"
              :disabled="busy"
              @click="cancelRoutine(r)"
            >
              <Icon name="xmark" :size="12" />
            </button>
            <button
              class="switch"
              :class="{ on: !r.paused }"
              role="switch"
              :aria-checked="!r.paused"
              :aria-label="`Run ${r.title}`"
              :disabled="busy"
              @click="toggleRoutine(r)"
            >
              <span />
            </button>
          </li>
        </ul>
        <button
          v-else
          class="bot-card bot-card-empty"
          @click="suggest('Every weekday at 9:00, tell me what needs my attention today')"
        >
          <Icon name="plus" :size="14" />
          <span>Ask {{ bot.name }} to check something for you on a schedule.</span>
        </button>
      </section>

      <section class="bot-section" aria-labelledby="bot-memory-title">
        <h2 id="bot-memory-title">
          Memory<span v-if="memory.length" class="bot-count">{{ memory.length }}</span>
        </h2>
        <div class="bot-card bot-memory">
          <ul v-if="memory.length" class="bot-memory-list">
            <li v-for="m in memory" :key="m.id" :class="{ mine: m.source === 'user' }">
              <textarea
                v-if="editing === m.id"
                v-model="memoryDraft"
                class="bot-memory-input"
                :rows="Math.max(1, Math.ceil(memoryDraft.length / 36))"
                aria-label="Edit Memory"
                maxlength="300"
                @keydown.enter.prevent="saveMemory(m)"
                @keydown.esc.prevent="editing = ''"
                @blur="saveMemory(m)"
              ></textarea>
              <button v-else class="bot-memory-text" :title="memoryTitle(m)" :disabled="busy" @click="editMemory(m)">
                {{ m.text }}
              </button>
              <button
                class="icon-button bot-memory-forget"
                :aria-label="`Forget “${m.text}”`"
                title="Forget"
                :disabled="busy"
                @click="forgetMemory(m)"
              >
                <Icon name="xmark" :size="11" />
              </button>
            </li>
          </ul>
          <p v-else class="caption muted">
            {{ bot.name }} keeps what it learns about you here, in every conversation and with any model.
          </p>
          <form class="bot-memory-add" @submit.prevent="addMemory">
            <Icon name="plus" :size="12" />
            <input v-model="newMemory" placeholder="Add a memory" aria-label="Add a Memory" maxlength="300" />
          </form>
        </div>
      </section>

      <section class="bot-section" aria-labelledby="bot-journal-title">
        <h2 id="bot-journal-title">Journal</h2>
        <div class="bot-card bot-journal">
          <div v-if="journal.length" class="bot-journal-list">
            <section v-for="d in journal" :key="d.day" :aria-label="journalDayLabel(d.day)">
              <h3>{{ journalDayLabel(d.day) }}</h3>
              <ul>
                <li v-for="e in [...d.entries].reverse()" :key="e.index">
                  <time class="muted">{{ e.time }}</time>
                  <div class="bot-journal-entry">
                    <span v-if="e.title !== 'Note'" class="bot-journal-title truncate">{{ e.title }}</span>
                    <p :title="e.text">{{ e.text }}</p>
                  </div>
                  <button
                    class="icon-button bot-memory-forget"
                    :aria-label="`Delete the entry at ${e.time}`"
                    title="Delete"
                    :disabled="busy"
                    @click="forgetEntry(d.day, e)"
                  >
                    <Icon name="xmark" :size="11" />
                  </button>
                </li>
              </ul>
            </section>
            <button v-if="journalMore" class="bot-journal-more" @click="loadJournal(true)">Show Earlier</button>
          </div>
          <p v-else class="caption muted">
            {{ bot.name }} notes here what it does for you, and every scheduled task it runs.
          </p>
        </div>
      </section>

      <section class="bot-section" aria-labelledby="bot-computer-title">
        <h2 id="bot-computer-title">Computer</h2>
        <div class="bot-card bot-computer-card">
          <button class="bot-computer-open" :aria-label="`Show ${bot.name}'s screen`" @click="toggleScreen(true)">
            <div class="bot-card-text">
              <span class="truncate">{{ bot.name }}'s computer</span>
              <small class="bot-computer-state" :class="[bot.computer.status]" role="status">{{
                bot.desktop.status === 'running' ? 'Desktop on' : computerLabel(bot.computer)
              }}</small>
            </div>
            <span class="bot-thumb" :class="{ live: thumb }">
              <img v-if="thumb" :src="thumb" alt="" draggable="false" />
              <Icon v-else name="macwindow" :size="18" />
            </span>
          </button>
          <p v-if="bot.computer.message" class="caption" :class="bot.computer.status === 'error' ? 'error' : 'muted'">
            {{ bot.computer.message }}
          </p>
          <div class="bot-card-actions">
            <button
              class="standard-button"
              :disabled="busy || ['preparing', 'starting'].includes(bot.computer.status)"
              @click="run(() => call(bot.computer.status === 'running' ? 'StopBotComputer' : 'StartBotComputer'))"
            >
              {{ bot.computer.status === 'running' ? 'Turn Off' : 'Turn On' }}
            </button>
            <button
              class="standard-button destructive"
              :disabled="busy || ['preparing', 'starting'].includes(bot.computer.status)"
              @click="erase"
              @blur="confirmErase = false"
            >
              {{ confirmErase ? 'Confirm Erase' : 'Erase…' }}
            </button>
          </div>
        </div>
      </section>

      <section class="bot-section" aria-labelledby="bot-access-title">
        <h2 id="bot-access-title">Access</h2>
        <div class="bot-card bot-access">
          <div v-if="connectors.length" class="bot-chips">
            <span v-for="name in connectors" :key="name" class="bot-chip">{{ name }}</span>
          </div>
          <p class="caption muted">
            {{ connectors.length ? 'Read only.' : 'No connectors yet.' }}
            <button class="link-button" @click="emit('settings')">
              {{ connectors.length ? 'Change' : 'Add Gmail, Calendar and more' }}
            </button>
          </p>
          <label class="bot-model">
            <span>Model</span>
            <div class="theme-select general-select">
              <select :value="bot.model" :disabled="busy" @change="run(() => call('SetBotModel', $event.target.value))">
                <option value="">Default</option>
                <option v-for="m in bot.models" :key="m.id" :value="m.id">{{ m.name }}</option></select
              ><Icon name="chevron.up.chevron.down" :size="10" />
            </div>
          </label>
        </div>
      </section>

      <footer class="bot-panel-footer">
        <button class="standard-button" :disabled="busy" @click="run(() => call('SetBotPaused', !bot.paused))">
          <Icon :name="bot.paused ? 'play.fill' : 'pause'" :size="12" />{{ bot.paused ? 'Resume' : 'Pause' }}
        </button>
        <button class="standard-button" :disabled="busy || !bot.messages.length" @click="run(() => call('ClearBot'))">
          Clear Conversation
        </button>
      </footer>
    </aside>
  </section>
</template>

<style scoped>
.bot-page {
  display: flex;
  flex: 1;
  min-width: 0;
  min-height: 0;
  color: var(--text);
  background: var(--canvas);
  overflow: hidden;
}
.bot-main {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  min-width: 0;
  min-height: 0;
  padding: 0 24px 20px;
}
/* The bot's name floats over the conversation and toggles the details panel. */
.bot-main {
  position: relative;
}
.bot-header {
  position: absolute;
  top: 0;
  right: 12px;
  left: 0;
  z-index: 2;
  display: flex;
  justify-content: center;
  margin: 0;
  padding-top: 12px;
  font-size: 13px;
  font-weight: 600;
  outline: none;
  pointer-events: none;
}
/* What scrolls behind the pill blurs, fading out toward the conversation. */
.bot-header::before {
  content: '';
  position: absolute;
  inset: 0 0 -20px;
  z-index: -1;
  background: linear-gradient(
    to bottom,
    color-mix(in srgb, var(--canvas) 55%, transparent),
    color-mix(in srgb, var(--canvas) 10%, transparent)
  );
  backdrop-filter: blur(8px);
  mask-image: linear-gradient(to bottom, black 55%, transparent);
}
.bot-header .bot-title {
  pointer-events: auto;
}
.bot-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  max-width: 280px;
  padding: 5px 14px 5px 6px;
  border: 1px solid var(--rule);
  border-radius: 999px;
  color: var(--text);
  background: color-mix(in srgb, var(--surface) 80%, transparent);
  backdrop-filter: blur(14px);
  box-shadow: 0 4px 16px rgb(0 0 0 / 12%);
  font: inherit;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.bot-title:not(:disabled):hover {
  border-color: var(--bot-color, var(--accent));
}
.bot-title:disabled {
  opacity: 1;
}
.bot-title:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-thread {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 8px;
  width: 100%;
  min-height: 0;
  /* The thread spans the column so its scrollbar sits at the edge, and the padding keeps
     the messages in a centered 760px column. */
  padding: 60px max(4px, calc((100% - 760px) / 2)) 16px;
  overflow-y: auto;
}
.bot-time {
  margin: 16px 0 4px;
  color: var(--muted);
  font-size: 0.85em;
  text-align: center;
}
.bot-message {
  max-width: 88%;
  padding: 10px 16px;
  border-radius: 18px;
  overflow-wrap: anywhere;
  line-height: 1.5;
}
.bot-message .markdown {
  padding: 0;
}
.bot-message.assistant {
  align-self: flex-start;
  background: var(--surface);
  border: 1px solid var(--rule);
}
.bot-message.rich {
  width: 100%;
  max-width: 100%;
}
.bot-message.user {
  align-self: flex-end;
  background: var(--selection);
}
.bot-routine {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin: 0 0 6px;
  padding: 2px 8px;
  border-radius: 999px;
  color: var(--bot-color, var(--accent));
  background: color-mix(in srgb, var(--bot-color, var(--accent)) 12%, transparent);
  font-size: 0.8em;
  font-weight: 600;
}
.bot-error {
  margin: 4px 0 0;
  color: #e45656;
  font-size: 0.9em;
}
.bot-message.failed:not(:has(.markdown)) .bot-error {
  margin: 0;
}
.bot-typing {
  display: flex;
  gap: 4px;
  margin: 6px 0;
}
.bot-typing span {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--muted);
  animation: bot-pulse 1.2s ease-in-out infinite;
}
.bot-typing span:nth-child(2) {
  animation-delay: 0.15s;
}
.bot-typing span:nth-child(3) {
  animation-delay: 0.3s;
}
@keyframes bot-pulse {
  0%,
  80%,
  100% {
    opacity: 0.3;
  }
  40% {
    opacity: 1;
  }
}
@media (prefers-reduced-motion: reduce) {
  .bot-typing span {
    animation: none;
    opacity: 0.6;
  }
}
.bot-composer {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  width: 100%;
  max-width: 760px;
  padding: 8px 8px 8px 16px;
  border: 1px solid var(--rule);
  border-radius: 20px;
  background: var(--surface);
}
.bot-composer:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 1px var(--accent);
}
.bot-composer textarea {
  flex: 1;
  min-height: 24px;
  max-height: 200px;
  padding: 4px 0;
  border: 0;
  outline: none;
  resize: none;
  field-sizing: content;
  box-shadow: none;
  color: var(--text);
  background: transparent;
  font: inherit;
}
.bot-send {
  display: grid;
  flex-shrink: 0;
  place-items: center;
  width: 30px;
  height: 30px;
  border: 0;
  border-radius: 50%;
  color: var(--on-accent);
  background: var(--accent);
}
.bot-send:disabled {
  opacity: 0.4;
}
.bot-send:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-paused {
  padding: 8px;
}
.bot-alert {
  width: 100%;
  max-width: 760px;
  margin: 0 0 8px;
}
.bot-empty {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  max-width: 460px;
  margin: auto;
  text-align: center;
}
.bot-empty h2 {
  margin: 8px 0 0;
  font-size: 1.4em;
  font-weight: 600;
}
.bot-empty p {
  margin: 0;
  line-height: 1.5;
}
.bot-suggestions {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
  margin-top: 12px;
}
.bot-suggestion {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 14px;
  border: 1px solid var(--rule);
  border-radius: 14px;
  color: var(--text);
  background: var(--surface);
  font: inherit;
  text-align: left;
  transition:
    border-color 0.15s,
    transform 0.15s;
}
.bot-suggestion .symbol {
  flex-shrink: 0;
  color: var(--bot-color, var(--accent));
}
.bot-suggestion:hover {
  border-color: color-mix(in srgb, var(--bot-color, var(--accent)) 60%, var(--rule));
  transform: translateY(-1px);
}
.bot-suggestion:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-avatar {
  display: grid;
  flex-shrink: 0;
  place-items: center;
  color: var(--on-bot-color, var(--on-accent));
  background: var(--bot-color, var(--accent));
}
.bot-avatar.tiny {
  width: 22px;
  height: 22px;
  border-radius: 50%;
}
.bot-avatar.tiny.busy {
  animation: bot-breathe 1.6s ease-in-out infinite;
}
/* The bot's orb glows in its color and breathes while it works. */
.bot-orb {
  position: relative;
  display: grid;
  place-items: center;
  width: 72px;
  height: 72px;
  border-radius: 50%;
  color: var(--on-bot-color, var(--on-accent));
  background: radial-gradient(
    circle at 30% 25%,
    color-mix(in srgb, var(--bot-color, var(--accent)) 70%, white),
    var(--bot-color, var(--accent)) 70%
  );
  box-shadow: 0 8px 28px color-mix(in srgb, var(--bot-color, var(--accent)) 35%, transparent);
}
.bot-orb::after {
  content: '';
  position: absolute;
  inset: -6px;
  border: 2px solid color-mix(in srgb, var(--bot-color, var(--accent)) 45%, transparent);
  border-radius: 50%;
  opacity: 0;
}
.bot-orb.busy::after {
  animation: bot-ring 1.8s ease-out infinite;
}
.bot-orb.paused {
  filter: grayscale(1);
  opacity: 0.6;
}
@keyframes bot-ring {
  0% {
    opacity: 0.9;
    transform: scale(0.92);
  }
  100% {
    opacity: 0;
    transform: scale(1.25);
  }
}
@keyframes bot-breathe {
  50% {
    box-shadow: 0 0 0 4px color-mix(in srgb, var(--bot-color, var(--accent)) 30%, transparent);
  }
}
@media (prefers-reduced-motion: reduce) {
  .bot-orb.busy::after {
    animation: none;
    opacity: 0.7;
  }
  .bot-avatar.tiny.busy {
    animation: none;
  }
  .bot-suggestion {
    transition: none;
  }
}
.bot-page.with-screen .bot-main {
  flex: 0 1 440px;
}
.bot-screen {
  display: flex;
  flex: 1 1 0;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  min-height: 0;
  padding: 20px 24px 20px 0;
}
.bot-screen-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.bot-screen-bar strong {
  white-space: nowrap;
}
.bot-screen-bar .muted {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.bot-screen-view {
  display: grid;
  flex: 1;
  place-items: center;
  min-height: 0;
  overflow: hidden;
  border: 1px solid var(--rule);
  border-radius: 16px;
  background: var(--surface);
}
.bot-screen-view.controlled {
  border-color: var(--accent);
}
.bot-screen-view.controlled:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -1px;
}
.bot-screen-view.controlled img {
  cursor: crosshair;
}
.bot-screen-mode {
  display: flex;
  align-self: center;
  gap: 2px;
  padding: 3px;
  border: 1px solid var(--rule);
  border-radius: 999px;
  background: var(--surface);
}
.bot-screen-mode button {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 12px;
  border: 0;
  border-radius: 999px;
  color: var(--muted);
  background: transparent;
  font: inherit;
  font-size: 12px;
  white-space: nowrap;
}
.bot-screen-mode button:hover {
  color: var(--text);
}
.bot-screen-mode button.selected {
  color: var(--text);
  background: var(--selection);
}
.bot-screen-mode button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 1px;
}
.bot-screen-view img {
  cursor: default;
  user-select: none;
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
}
.bot-screen-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  max-width: 360px;
  padding: 24px;
  text-align: center;
}
.bot-screen-empty p {
  margin: 0;
  overflow-wrap: anywhere;
}
.bot-panel {
  display: flex;
  flex-direction: column;
  gap: 22px;
  width: 320px;
  flex-shrink: 0;
  padding: 12px 16px 16px;
  overflow-y: auto;
  border-left: 1px solid var(--rule);
  background: var(--sidebar);
}
.bot-panel-bar {
  display: flex;
  justify-content: space-between;
}
.bot-identity {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  margin-top: -8px;
  text-align: center;
}
.bot-identity strong {
  max-width: 100%;
  margin-top: 8px;
  font-size: 1.15em;
}
.bot-status {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--muted);
  font-size: 0.85em;
}
.bot-status::before {
  content: '';
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #34c759;
}
.bot-status.busy::before {
  background: var(--bot-color, var(--accent));
}
.bot-status.paused::before {
  background: var(--muted);
}
.bot-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.bot-section h2 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 4px;
  color: var(--muted);
  font-size: 0.85em;
  font-weight: 600;
}
.bot-count {
  padding: 0 6px;
  border-radius: 999px;
  background: var(--rule);
  font-size: 0.9em;
}
.bot-cards {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.bot-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border: 1px solid var(--rule);
  border-radius: 14px;
  background: var(--surface);
}
.bot-card-text {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  text-align: left;
}
.bot-card-text small {
  font-size: 0.82em;
}
/* A routine's card fills toward its next run along the bottom edge. */
.bot-routine-card {
  position: relative;
  flex-direction: row;
  align-items: center;
  overflow: hidden;
}
.bot-routine-card > .symbol {
  flex-shrink: 0;
  color: var(--bot-color, var(--accent));
}
.bot-routine-card::after {
  content: '';
  position: absolute;
  left: 0;
  bottom: 0;
  width: calc(var(--progress) * 100%);
  height: 2px;
  background: var(--bot-color, var(--accent));
  opacity: 0.6;
  transition: width 1s linear;
}
.bot-routine-card.off > .symbol,
.bot-routine-card.off .bot-card-text span {
  color: var(--muted);
}
.bot-routine-cancel {
  opacity: 0;
}
.bot-routine-card:hover .bot-routine-cancel,
.bot-routine-cancel:focus-visible {
  opacity: 1;
}
.bot-card-empty {
  flex-direction: row;
  align-items: center;
  border-style: dashed;
  color: var(--muted);
  background: transparent;
  font: inherit;
  font-size: 0.9em;
  text-align: left;
}
/* Memories read as a short list of notes; each edits in place. */
.bot-memory {
  gap: 6px;
  padding: 6px;
}
.bot-memory > .caption {
  margin: 4px 6px;
}
.bot-memory-list {
  display: flex;
  flex-direction: column;
  max-height: 280px;
  margin: 0;
  padding: 0;
  overflow-y: auto;
  list-style: none;
}
.bot-memory-list li {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 2px;
  border-radius: 8px;
}
.bot-memory-list li:hover {
  background: var(--selection);
}
.bot-memory-text {
  flex: 1;
  min-width: 0;
  padding: 5px 6px 5px 16px;
  border: 0;
  border-radius: 8px;
  color: var(--text);
  background: none;
  font: inherit;
  font-size: 0.9em;
  line-height: 1.35;
  text-align: left;
  overflow-wrap: anywhere;
  cursor: text;
}
/* A dot marks each memory; the user's own are hollow. */
.bot-memory-text::before {
  content: '';
  position: absolute;
  top: 11px;
  left: 6px;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--bot-color, var(--accent));
}
.mine .bot-memory-text::before {
  border: 1px solid var(--bot-color, var(--accent));
  background: transparent;
}
.bot-memory-text:focus-visible,
.bot-memory-input:focus-visible,
.bot-memory-add input:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
.bot-memory-input {
  flex: 1;
  min-width: 0;
  margin: 1px 0;
  padding: 4px 6px 4px 16px;
  border: 1px solid var(--rule);
  border-radius: 8px;
  color: var(--text);
  background: var(--canvas);
  font: inherit;
  font-size: 0.9em;
  line-height: 1.35;
  resize: none;
}
.bot-memory-forget {
  flex-shrink: 0;
  margin-top: 2px;
  opacity: 0;
}
.bot-memory-list li:hover .bot-memory-forget,
.bot-memory-forget:focus-visible {
  opacity: 1;
}
/* The journal reads as a timeline: each day, then its entries newest first. */
.bot-journal {
  padding: 6px;
}
.bot-journal > .caption {
  margin: 4px 6px;
}
.bot-journal-list {
  max-height: 320px;
  overflow-y: auto;
}
.bot-journal-list h3 {
  margin: 6px 6px 2px;
  color: var(--muted);
  font-size: 0.8em;
  font-weight: 600;
}
.bot-journal-list ul {
  margin: 0;
  padding: 0;
  list-style: none;
}
.bot-journal-list li {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 4px 2px 4px 6px;
  border-radius: 8px;
}
.bot-journal-list li:hover {
  background: var(--selection);
}
.bot-journal-list li:hover .bot-memory-forget {
  opacity: 1;
}
.bot-journal-list time {
  flex-shrink: 0;
  padding-top: 1px;
  font-size: 0.8em;
  font-variant-numeric: tabular-nums;
}
.bot-journal-entry {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  font-size: 0.9em;
  line-height: 1.35;
}
.bot-journal-title {
  color: var(--muted);
  font-size: 0.9em;
}
.bot-journal-entry p {
  display: -webkit-box;
  margin: 0;
  overflow: hidden;
  overflow-wrap: anywhere;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 4;
}
.bot-journal-more {
  width: 100%;
  margin-top: 4px;
  padding: 5px;
  border: 0;
  border-radius: 8px;
  color: var(--muted);
  background: none;
  font: inherit;
  font-size: 0.85em;
}
.bot-journal-more:hover {
  color: var(--text);
  background: var(--selection);
}
.bot-journal-more:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
.bot-memory-add {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 2px 6px;
  border-top: 1px solid var(--rule);
  color: var(--muted);
}
.bot-memory > .caption + .bot-memory-add {
  border-top: 0;
}
.bot-memory-add input {
  flex: 1;
  min-width: 0;
  padding: 5px 0;
  border: 0;
  border-radius: 6px;
  color: var(--text);
  background: none;
  font: inherit;
  font-size: 0.9em;
}
.bot-memory-add input::placeholder {
  color: var(--muted);
}
.bot-card-empty:hover {
  color: var(--text);
  border-color: var(--bot-color, var(--accent));
}
.bot-card-empty:focus-visible,
.bot-computer-open:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-computer-open {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0;
  border: 0;
  border-radius: 8px;
  color: inherit;
  background: none;
  font: inherit;
}
.bot-computer-state {
  color: var(--muted);
}
.bot-computer-state.running {
  color: #34c759;
}
.bot-computer-state.error {
  color: #e45656;
}
.bot-thumb {
  display: grid;
  flex-shrink: 0;
  place-items: center;
  width: 96px;
  height: 60px;
  overflow: hidden;
  border: 1px solid var(--rule);
  border-radius: 8px;
  color: var(--muted);
  background: linear-gradient(
    135deg,
    color-mix(in srgb, var(--bot-color, var(--accent)) 18%, var(--canvas)),
    var(--canvas)
  );
}
.bot-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.bot-computer-open:hover .bot-thumb {
  border-color: var(--bot-color, var(--accent));
}
.bot-card p {
  margin: 0;
  overflow-wrap: anywhere;
}
.bot-card-actions {
  display: flex;
  gap: 6px;
}
.bot-card-actions .standard-button {
  flex: 1;
  justify-content: center;
}
.bot-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.bot-chip {
  padding: 3px 10px;
  border-radius: 999px;
  background: var(--selection);
  font-size: 0.85em;
}
.link-button {
  padding: 0;
  border: 0;
  color: var(--accent);
  background: none;
  font: inherit;
  cursor: pointer;
}
.link-button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-model {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.bot-model > span {
  font-size: 0.9em;
}
.bot-panel-footer {
  display: flex;
  gap: 6px;
  margin-top: auto;
}
.bot-panel-footer .standard-button {
  flex: 1;
  justify-content: center;
}
.bot-steps {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-bottom: 8px;
}
.bot-step summary {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  color: var(--muted);
  font-size: 0.9em;
  cursor: pointer;
}
.bot-step summary code {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text);
}
.bot-step-status {
  flex-shrink: 0;
  margin-left: auto;
}
.bot-step-status.failed {
  color: #e45656;
}
.bot-step pre {
  max-height: 240px;
  margin: 6px 0 0;
  padding: 8px 10px;
  overflow: auto;
  border: 1px solid var(--rule);
  border-radius: 8px;
  background: var(--canvas);
  font-size: 0.85em;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
@media (max-width: 900px) {
  .bot-page,
  .bot-page.with-screen {
    flex-direction: column;
  }
  .bot-page.with-screen .bot-main {
    flex: 1 1 0;
    min-height: 200px;
  }
  .bot-screen {
    padding: 0 16px 16px;
  }
  .bot-main {
    padding: 0 16px 16px;
  }
  .bot-panel {
    order: -1;
    flex-direction: row;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
    width: auto;
    max-height: 40%;
    border-left: 0;
    border-bottom: 1px solid var(--rule);
  }
  .bot-panel-bar,
  .bot-identity,
  .bot-panel-footer {
    display: none;
  }
  .bot-section {
    flex: 1 1 240px;
  }
}
</style>
