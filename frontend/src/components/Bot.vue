<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { call, on, onFileDrop, openURL } from '../shared/api'
import ChatMarkdown from './ChatMarkdown.vue'
import {
  botColorStyle,
  botGroups,
  botMascot,
  botMessageVisible,
  botStatus,
  computerLabel,
  repeatUnits,
  routineProgress,
  routineRepeat,
  routineSchedule,
  screenKey,
  screenPoint,
  stepStatus,
} from '../shared/bot'
import Icon from './Icon.vue'
import Attachments from './Attachments.vue'
import { base64, isImagePath, maxPastedImage, pastedImages } from '../shared/chat'
import Modal from './Modal.vue'
import { Renderer } from '@openuidev/vue-lang'
import { actionMessage, botLibrary, setBotLinkOpener, splitReply } from '../shared/botUI'

const emit = defineEmits(['settings'])
setBotLinkOpener(openURL)
// Assistant replies may hold ```openui blocks that render as components; user text stays Markdown.
const replyParts = (m) => (m.role === 'assistant' ? splitReply(m.text) : [{ kind: 'markdown', text: m.text }])
const rich = (m) => m.role === 'assistant' && m.text.includes('```openui')

const bot = ref(null)
const mascot = computed(() => botMascot(bot.value?.mascot))
const draft = ref('')
const error = ref('')
const busy = ref(false)
const thread = ref(null)
const loadingHistory = ref(false)
const composer = ref(null)
// The bot cannot read the user's files, so it takes images, which the model sees itself.
const images = ref([])
const form = ref(null)
const draggingFiles = ref(false)
const hasMessage = computed(() => Boolean(draft.value.trim() || images.value.length))
function dragFiles(event) {
  if (!Array.from(event.dataTransfer?.types || []).includes('Files')) return
  event.preventDefault()
  draggingFiles.value = true
}
function leaveFiles(event) {
  if (!form.value?.contains(event.relatedTarget)) draggingFiles.value = false
}
function attach(paths) {
  const accepted = paths.filter(isImagePath)
  if (accepted.length < paths.length) error.value = 'Your bot can see PNG, JPEG, GIF and WebP images only.'
  images.value = [...new Set([...images.value, ...accepted])]
  composer.value?.focus()
}
function detach(path) {
  images.value = images.value.filter((item) => item !== path)
  composer.value?.focus()
}
async function chooseImages() {
  try {
    const paths = await call('ChooseBotImages')
    if (paths?.length) attach(paths)
    else composer.value?.focus()
  } catch (e) {
    error.value = String(e?.message || e)
  }
}
async function pasteImages(event) {
  const pasted = pastedImages(event.clipboardData)
  if (!pasted.length) return
  event.preventDefault()
  if (pasted.some((image) => image.size > maxPastedImage))
    return (error.value = 'The clipboard image is larger than 20 MB.')
  // Images saved before a failure stay attached, so a partial paste is not lost.
  const paths = []
  try {
    for (const image of pasted) paths.push(await call('SaveBotImage', await base64(image)))
  } catch (e) {
    error.value = String(e?.message || e)
  }
  if (paths.length) attach(paths)
}
let stick = true
// The composer floats over the conversation, which keeps room for it below the last message.
const dock = ref(null)
const dockHeight = ref(0)
const dockObserver = new ResizeObserver(([entry]) => {
  dockHeight.value = entry.target.offsetHeight
  follow()
})
watch(dock, (element, previous) => {
  if (previous) dockObserver.unobserve(previous)
  if (element) dockObserver.observe(element)
})

const status = computed(() => botStatus(bot.value))
const timeline = computed(() =>
  botGroups(
    (bot.value?.messages || []).filter((m) => botMessageVisible(m, bot.value.replying, bot.value.debug)),
  ).flatMap((group) => group.messages.map((message, index) => ({ message, at: index === 0 ? group.at : null }))),
)
const hasOlder = computed(() => bot.value?.messages.length < bot.value?.messageCount)
const modelName = computed(
  () =>
    bot.value?.models.find((m) => m.id === bot.value.model)?.name ||
    bot.value?.model ||
    { codex: 'Codex', antigravity: 'Antigravity' }[bot.value?.agent] ||
    'Claude',
)

function apply(state) {
  const recent = state.messages || []
  const previous = bot.value?.messages || []
  const overlap = previous.findIndex((m) => m.id === recent[0]?.id)
  const messageCount = state.messageCount ?? recent.length
  const messages = overlap > 0 ? [...previous.slice(0, overlap), ...recent].slice(-messageCount) : recent
  bot.value = { ...state, messages, messageCount, models: state.models || [] }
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
  if (!el) return
  stick = el.scrollHeight - el.scrollTop - el.clientHeight < 48
  if (!stick && el.scrollTop < 48) loadOlder()
}
function scrollUp(event) {
  const el = thread.value
  // A short page has no scrollbar, so an upward gesture may not emit a scroll event.
  if (event.deltaY < 0 && el.scrollTop <= 0) loadOlder()
}
async function loadOlder() {
  if (!hasOlder.value || loadingHistory.value) return
  const before = bot.value.messages[0].id
  loadingHistory.value = true
  error.value = ''
  try {
    const older = await call('BotMessagesBefore', before)
    const el = thread.value
    if (!older?.length || !el || bot.value.messages[0]?.id !== before) return

    const anchor = el.querySelector('.bot-message')
    const top = anchor?.getBoundingClientRect().top
    stick = false
    bot.value.messages = [...older, ...bot.value.messages].slice(-bot.value.messageCount)
    await nextTick()
    if (anchor?.isConnected) el.scrollTop += anchor.getBoundingClientRect().top - top
  } catch (e) {
    error.value = String(e?.message || e)
  } finally {
    loadingHistory.value = false
  }
}
function follow(force = false) {
  if (!force && !stick) return
  nextTick(() => {
    if (thread.value) thread.value.scrollTop = thread.value.scrollHeight
  })
}
// While the bot replies, a message waits in its queue and goes out after the reply.
const queue = computed(() => bot.value?.queue || [])
const editing = ref(null) // The id of the queued message being edited in the composer.
watch(queue, (items) => {
  if (editing.value && !items.some((q) => q.id === editing.value)) editing.value = null
})
const sendLabel = computed(() =>
  editing.value ? 'Update Queued Message' : bot.value?.replying ? 'Queue Message' : 'Send',
)
async function send() {
  const text = draft.value.trim(),
    files = images.value
  if (bot.value?.paused) return
  const id = editing.value
  const queued = queue.value.find((q) => q.id === id)
  if (id ? !text && !queued?.images?.length : !hasMessage.value) return
  stick = true
  if (await run(() => (id ? call('UpdateBotQueued', id, text) : call('SendBotMessage', text, files)))) {
    draft.value = ''
    if (editing.value === id) editing.value = null
    if (!id && images.value === files) images.value = []
  }
  composer.value?.focus()
}
// Send Now stops the reply and sends the draft or one queued message right away.
async function sendNow(id) {
  const text = id ? '' : draft.value.trim(),
    files = id ? [] : images.value
  if (!id && !text && !files.length) return
  stick = true
  if (await run(() => call('SendBotMessageNow', id || '', text, files))) {
    if (!id || editing.value === id) ((draft.value = ''), (editing.value = null))
    if (!id && images.value === files) images.value = []
  }
  composer.value?.focus()
}
const queuedLabel = (item) => {
  const count = item.images?.length || 0
  const note = count ? (count === 1 ? '1 image' : `${count} images`) : ''
  return [item.text, note].filter(Boolean).join(' · ')
}
function editQueued(item) {
  editing.value = item.id
  draft.value = item.text
  nextTick(() => composer.value?.focus())
}
function cancelEdit() {
  editing.value = null
  draft.value = ''
}
async function removeQueued(id) {
  if (await run(() => call('RemoveBotQueued', id))) {
    if (!id || editing.value === id) cancelEdit()
  }
}
// A button or form in a reply sends the user's next message, or opens a link.
function replyAction(event) {
  if (event?.type === 'open_url') return openURL(event.params?.url)
  const text = actionMessage(event)
  if (!text) return
  if (bot.value?.paused) return (error.value = 'The bot is paused. Resume it to send messages.')
  stick = true
  run(() => call('SendBotMessage', text, []))
}
function composerKey(event) {
  if (event.isComposing) return
  if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && bot.value?.replying && !editing.value) {
    event.preventDefault()
    sendNow()
  } else if (event.key === 'Enter' && !event.shiftKey) {
    event.preventDefault()
    send()
  } else if (event.key === 'ArrowUp' && !draft.value && !editing.value && queue.value.length) {
    event.preventDefault()
    editQueued(queue.value.at(-1))
  } else if (event.key === 'Escape' && editing.value) {
    event.preventDefault()
    cancelEdit()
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
let panelTransition
function setPanel(open) {
  panelTransition?.skipTransition()
  const update = async () => {
    panelOpen.value = open
    await nextTick()
    document.querySelector(open ? '.bot-panel-close' : '.bot-title')?.focus()
  }
  if (document.startViewTransition && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    panelTransition = document.startViewTransition(update)
    panelTransition.finished.catch(() => {})
  } else update()
  try {
    localStorage.setItem(panelKey, open ? 'shown' : 'hidden')
  } catch {
    // Storage is optional.
  }
}

defineExpose({
  togglePanel: () => {
    if (!bot.value) return
    if (screenOpen.value) toggleScreen(false)
    setPanel(!panelOpen.value)
  },
})

// Scheduled tasks count down to their next run.
const now = ref(Date.now())
const clock = setInterval(() => (now.value = Date.now()), 20_000)
const routines = computed(() => [...(bot.value?.routines || [])].sort((a, b) => a.next - b.next))
const toggleRoutine = (r) => run(() => call('SetBotRoutinePaused', r.id, !r.paused))
const cancelRoutine = (r) => run(() => call('CancelBotRoutine', r.id))
// A connector call that changes something waits in the reply until the user answers it.
const answering = ref(false)
async function answerApproval(step, allow) {
  answering.value = true
  try {
    await run(() => call('AnswerBotApproval', step.approval, allow))
  } finally {
    answering.value = false
  }
}
// Clicking a routine opens it in a dialog to read and change its title, prompt and repeat.
const editingRoutine = ref(null),
  routineForm = ref(null)
function editRoutine(r) {
  editingRoutine.value = r
  routineForm.value = { title: r.title, prompt: r.prompt, ...routineRepeat(r.every) }
}
const routineEvery = computed(() => {
  const f = routineForm.value
  return f.once ? 0 : Math.round(Number(f.count)) * f.unit
})
const routineValid = computed(
  () =>
    routineForm.value?.prompt.trim() &&
    (routineForm.value.once || (Number(routineForm.value.count) >= 1 && routineEvery.value <= 7 * 24 * 60)),
)
async function saveRoutine() {
  const r = editingRoutine.value,
    f = routineForm.value
  if (!routineValid.value || busy.value) return
  if (await run(() => call('UpdateBotRoutine', r.id, f.title, f.prompt, routineEvery.value)))
    editingRoutine.value = null
}
// A routine the bot cancels or runs for the last time closes its dialog.
watch(routines, (list) => {
  if (editingRoutine.value && !list.some((r) => r.id === editingRoutine.value.id)) editingRoutine.value = null
})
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
  stops.push(
    onFileDrop((x, y, paths) => {
      draggingFiles.value = false
      if (form.value?.contains(document.elementFromPoint(x, y))) attach(paths)
    }),
  )
  await run(() => call('BotState'))
  follow(true)
  nextTick(() => document.querySelector('.bot-page h1')?.focus())
})
onBeforeUnmount(() => {
  panelTransition?.skipTransition()
  stops.forEach((stop) => stop())
  clearInterval(screenTimer)
  clearInterval(thumbTimer)
  clearInterval(clock)
  dockObserver.disconnect()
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
      <h1 v-show="!bot || !panelOpen || screenOpen" class="bot-header" tabindex="-1">
        <button
          class="bot-title"
          :aria-expanded="bot && !screenOpen ? panelOpen : undefined"
          :title="panelOpen ? 'Hide Details' : 'Show Details'"
          :disabled="!bot || screenOpen"
          @click="setPanel(!panelOpen)"
        >
          <span class="bot-avatar" :class="{ busy: bot?.replying }">
            <img v-if="mascot.image" :src="mascot.image" alt="" draggable="false" />
            <Icon v-else name="bot.message" :size="23" />
          </span>
          <span class="bot-identity-name truncate">{{ bot?.name || 'Bot' }}</span>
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
          :class="{ 'with-identity': !panelOpen || screenOpen }"
          :style="{ '--dock-height': dockHeight + 'px' }"
          role="log"
          aria-live="polite"
          aria-label="Conversation"
          tabindex="0"
          @scroll="scrolled"
          @wheel.passive="scrollUp"
          @click="linkClick"
        >
          <div v-if="!bot.messages.length" class="bot-empty">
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
          <template v-for="{ message: m, at } in timeline" :key="m.id">
            <p v-if="at != null" class="bot-time">{{ time(at) }}</p>
            <article
              class="bot-message"
              :class="[m.role, { failed: m.error, rich: rich(m) }]"
              :aria-label="m.role === 'user' ? 'You' : bot.name"
            >
              <p v-if="m.routine" class="bot-routine"><Icon name="clock" :size="11" />{{ m.routine }}</p>
              <Attachments :paths="m.images" label="Attached images" @error="error = $event" />
              <div v-if="m.steps?.some((step) => bot.debug || step.approval)" class="bot-steps">
                <template v-for="(step, i) in m.steps" :key="i">
                  <div
                    v-if="step.approval"
                    class="bot-approval"
                    role="group"
                    :aria-label="`${bot.name} asks to use ${step.command}`"
                  >
                    <p class="bot-approval-title">
                      <Icon name="exclamationmark.triangle" :size="13" /><span
                        >{{ bot.name }} wants to use <code>{{ step.command }}</code></span
                      >
                    </p>
                    <p class="muted caption">It changes something in your account. Check the details first.</p>
                    <pre v-if="step.input">{{ step.input }}</pre>
                    <div class="bot-approval-actions">
                      <button class="standard-button" :disabled="answering" @click="answerApproval(step, false)">
                        Deny
                      </button>
                      <button class="standard-button primary" :disabled="answering" @click="answerApproval(step, true)">
                        Allow
                      </button>
                    </div>
                  </div>
                  <details v-else-if="bot.debug" class="bot-step">
                    <summary>
                      <Icon name="terminal" :size="12" /><code>{{ step.command }}</code
                      ><span class="bot-step-status" :class="{ failed: step.error || step.exit }">{{
                        stepStatus(step)
                      }}</span>
                    </summary>
                    <pre v-if="step.error || step.output || step.input">{{
                      [step.error, step.output, step.input].filter(Boolean).join('\n')
                    }}</pre>
                  </details>
                </template>
              </div>
              <template v-if="m.text">
                <template v-for="(part, i) in replyParts(m)" :key="i">
                  <ChatMarkdown v-if="part.kind === 'markdown'" :text="part.text" />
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
        <div ref="dock" class="bot-dock">
          <p v-if="error" class="error bot-alert" role="alert">{{ error }}</p>
          <div v-if="bot.paused" class="bot-paused">
            <button class="standard-button" :disabled="busy" @click="run(() => call('SetBotPaused', false))">
              <Icon name="play.fill" :size="12" />Resume
            </button>
          </div>
          <div
            v-else
            ref="form"
            class="bot-composer"
            :class="{ 'bot-drop-active': draggingFiles }"
            @dragenter="dragFiles"
            @dragover="dragFiles"
            @dragleave="leaveFiles"
            @drop="draggingFiles = false"
          >
            <div v-if="draggingFiles" class="chat-drop-hint" role="status">
              <Icon name="plus" :size="20" />
              <span>Drop images to attach</span>
            </div>
            <section v-if="queue.length" class="bot-queue" aria-label="Queued messages">
              <p class="bot-queue-head">
                <Icon name="clock" :size="11" /><span class="truncate">{{
                  bot.replying ? `${queue.length} queued · sends after ${bot.name} replies` : `${queue.length} queued`
                }}</span>
                <button type="button" class="bot-queue-clear" :disabled="busy" @click="removeQueued('')">Clear</button>
              </p>
              <ol>
                <li v-for="(item, i) in queue" :key="item.id" :class="{ editing: editing === item.id }">
                  <span class="bot-queue-number" aria-hidden="true">{{ i + 1 }}</span>
                  <span class="bot-queue-text truncate" :title="item.text">{{
                    editing === item.id ? 'Editing below…' : queuedLabel(item)
                  }}</span>
                  <span class="bot-queue-actions">
                    <button
                      type="button"
                      class="icon-button"
                      aria-label="Edit Queued Message"
                      title="Edit"
                      @click="editQueued(item)"
                    >
                      <Icon name="square.and.pencil" :size="13" />
                    </button>
                    <button
                      type="button"
                      class="icon-button send-now"
                      aria-label="Send Now"
                      :title="bot.replying ? 'Send Now (stops the current reply)' : 'Send Now'"
                      :disabled="busy"
                      @click="sendNow(item.id)"
                    >
                      <Icon name="arrow.up" :size="13" />
                    </button>
                    <button
                      type="button"
                      class="icon-button"
                      aria-label="Remove from Queue"
                      title="Remove"
                      :disabled="busy"
                      @click="removeQueued(item.id)"
                    >
                      <Icon name="xmark" :size="12" />
                    </button>
                  </span>
                </li>
              </ol>
            </section>
            <Attachments :paths="images" label="Attached images" removable @remove="detach" @error="error = $event" />
            <form class="bot-composer-row" @submit.prevent="send">
              <button
                type="button"
                class="bot-attach"
                aria-label="Attach Images"
                title="Attach images. You can also drop or paste them here."
                @click="chooseImages"
              >
                <Icon name="plus" :size="14" />
              </button>
              <textarea
                ref="composer"
                v-model="draft"
                rows="1"
                aria-label="Message the bot"
                :placeholder="
                  editing
                    ? 'Edit queued message…'
                    : bot.replying
                      ? `Queue a message for ${bot.name}…`
                      : `Message ${bot.name}…`
                "
                @keydown="composerKey"
                @paste="pasteImages"
              />
              <button
                v-if="bot.replying"
                type="button"
                class="bot-send bot-stop"
                aria-label="Stop Reply"
                title="Stop Reply"
                @click="run(() => call('StopBotReply'))"
              >
                <Icon name="stop" :size="14" />
              </button>
              <button
                v-if="!bot.replying || hasMessage"
                type="submit"
                class="bot-send"
                :aria-label="sendLabel"
                :title="sendLabel"
                :disabled="!(hasMessage || (editing && draft.trim())) || busy"
              >
                <Icon name="arrow.up" :size="15" />
              </button>
            </form>
          </div>
          <p v-if="!bot.paused && (editing || (bot.replying && hasMessage))" class="bot-composer-hint muted">
            <template v-if="editing">Enter to update · Esc to cancel</template>
            <template v-else>Enter to queue · ⌘Enter to stop and send now</template>
          </p>
        </div>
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
        <span class="bot-orb" :class="{ busy: bot.replying, paused: bot.paused }">
          <img v-if="mascot.image" :src="mascot.image" alt="" draggable="false" />
          <Icon v-else name="bot.message" :size="30" />
        </span>
        <strong class="truncate bot-identity-name">{{ bot.name }}</strong>
        <span class="bot-status" :class="{ busy: bot.replying, paused: bot.paused }" role="status">{{ status }}</span>
      </header>

      <div class="bot-panel-content">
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
          </div>
        </section>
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
              <button class="bot-routine-open" :aria-label="`Edit ${r.title}`" @click="editRoutine(r)">
                <Icon name="clock" :size="15" />
                <span class="bot-card-text">
                  <span class="truncate" :title="r.prompt">{{ r.title }}</span>
                  <small class="truncate muted">{{ routineSchedule(r, now) }}</small>
                </span>
              </button>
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
      </div>
      <div class="bot-panel-bottom">
        <details class="bot-controls">
          <summary>Controls</summary>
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

          <footer class="bot-panel-footer">
            <button class="standard-button" :disabled="busy" @click="run(() => call('SetBotPaused', !bot.paused))">
              <Icon :name="bot.paused ? 'play.fill' : 'pause'" :size="12" />{{ bot.paused ? 'Resume' : 'Pause' }}
            </button>
            <button
              class="standard-button"
              :disabled="busy || !bot.messages.length"
              @click="run(() => call('ClearBot'))"
            >
              Clear Conversation
            </button>
          </footer>
        </details>
      </div>
    </aside>
    <Teleport to=".app-shell">
      <Modal v-if="editingRoutine" label="Edit Routine" @close="!busy && (editingRoutine = null)"
        ><form class="rename-dialog bot-routine-dialog" @submit.prevent="saveRoutine">
          <h2>Edit Routine</h2>
          <label
            >Title<input v-model="routineForm.title" maxlength="200" :placeholder="routineForm.prompt.slice(0, 60)"
          /></label>
          <label
            >Prompt<textarea
              v-model="routineForm.prompt"
              rows="7"
              placeholder="What should the bot do when it runs?"
              autofocus
            />
          </label>
          <fieldset class="bot-routine-repeat">
            <legend>Repeat</legend>
            <span class="theme-select"
              ><select
                :value="routineForm.once ? 'once' : 'every'"
                aria-label="Repeat"
                @change="routineForm.once = $event.target.value === 'once'"
              >
                <option value="once">Once</option>
                <option value="every">Every</option></select
              ><Icon name="chevron.up.chevron.down" :size="10"
            /></span>
            <template v-if="!routineForm.once"
              ><input v-model="routineForm.count" type="number" min="1" aria-label="Interval" /><span
                class="theme-select"
                ><select v-model.number="routineForm.unit" aria-label="Interval unit">
                  <option v-for="[minutes, label] in repeatUnits" :key="minutes" :value="minutes">
                    {{ label }}
                  </option></select
                ><Icon name="chevron.up.chevron.down" :size="10" /></span
            ></template>
          </fieldset>
          <p class="muted caption">
            {{ routineSchedule(editingRoutine, now) }}. Changing the interval can bring the next run closer.
          </p>
          <p v-if="error" class="error" role="alert">{{ error }}</p>
          <footer>
            <button type="button" class="standard-button" :disabled="busy" @click="editingRoutine = null">Cancel</button
            ><button type="submit" class="standard-button primary" :disabled="busy || !routineValid">Save</button>
          </footer>
        </form></Modal
      >
    </Teleport>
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
  flex-direction: column;
  align-items: center;
  max-width: min(280px, calc(100% - 24px));
  padding: 0;
  border: 0;
  border-radius: 24px;
  color: var(--text);
  background: transparent;
  font: inherit;
}
.bot-title .bot-identity-name {
  box-sizing: border-box;
  max-width: 100%;
  padding: 3px 12px;
  border: 1px solid var(--rule);
  border-radius: 999px;
  background: var(--surface);
}
.bot-avatar.busy:has(img) + .bot-identity-name::before {
  content: '';
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-inline-end: 6px;
  border-radius: 50%;
  background: var(--accent);
  vertical-align: middle;
}
.bot-title:not(:disabled):hover .bot-identity-name {
  background: var(--selection);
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
  padding: 20px max(4px, calc((100% - 760px) / 2)) calc(var(--dock-height, 80px) + 16px);
  overflow-y: auto;
  overflow-anchor: none;
}
.bot-thread.with-identity {
  padding-top: 100px;
}
.bot-header:has(.bot-avatar img) ~ .bot-thread.with-identity {
  padding-top: 125px;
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
  position: relative;
  box-sizing: border-box;
  width: 100%;
  max-width: 760px;
  overflow: hidden;
  border: 1px solid var(--rule);
  border-radius: 20px;
  background: color-mix(in srgb, var(--surface) 70%, transparent);
  -webkit-backdrop-filter: blur(18px);
  backdrop-filter: blur(18px);
}
.bot-composer .attachments {
  padding: 8px 8px 0;
}
.bot-composer.bot-drop-active {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 20%, transparent);
}
.bot-attach {
  display: grid;
  flex-shrink: 0;
  place-items: center;
  width: 30px;
  height: 30px;
  border-radius: 50%;
  color: var(--muted);
  background: var(--selection);
}
.bot-attach:hover {
  color: var(--text);
}
.bot-composer:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 1px var(--accent);
}
.bot-composer-row {
  display: flex;
  align-items: flex-end;
  gap: 8px;
  padding: 8px;
}
.bot-queue {
  padding: 6px 6px 4px;
  border-bottom: 1px solid var(--rule);
}
.bot-queue-head {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  padding: 2px 10px 4px;
  color: var(--muted);
  font-size: 0.85em;
  font-weight: 600;
}
.bot-queue-head .truncate {
  flex: 1;
}
.bot-queue-clear {
  padding: 0;
  border: 0;
  color: var(--muted);
  background: none;
  font: inherit;
  font-weight: 500;
}
.bot-queue-clear:hover:not(:disabled) {
  color: var(--text);
}
.bot-queue ol {
  max-height: 168px;
  margin: 0;
  padding: 0;
  overflow-y: auto;
  list-style: none;
}
.bot-queue li {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 3px 6px 3px 10px;
  border-radius: 12px;
}
.bot-queue li:hover,
.bot-queue li:focus-within,
.bot-queue li.editing {
  background: var(--selection);
}
.bot-queue-number {
  display: grid;
  flex-shrink: 0;
  place-items: center;
  width: 16px;
  height: 16px;
  border: 1px solid var(--rule);
  border-radius: 50%;
  color: var(--muted);
  font-size: 10px;
  font-weight: 600;
}
.bot-queue-text {
  flex: 1;
  min-width: 0;
}
.bot-queue li.editing .bot-queue-text {
  color: var(--muted);
  font-style: italic;
}
.bot-queue-actions {
  display: flex;
  gap: 2px;
  opacity: 0;
}
.bot-queue li:hover .bot-queue-actions,
.bot-queue li:focus-within .bot-queue-actions {
  opacity: 1;
}
.bot-queue .icon-button:hover {
  background: color-mix(in srgb, var(--text) 10%, transparent);
}
.bot-queue .send-now {
  color: var(--accent);
}
/* Stop sits beside Send while a message is being queued, so it takes the quieter color. */
.bot-send.bot-stop {
  color: var(--text);
  background: var(--selection);
}
.bot-composer-hint {
  margin: 6px 0 0;
  font-size: 0.85em;
}
.bot-composer textarea {
  flex: 1;
  box-sizing: border-box;
  /* One line is as tall as the send button, so the text sits centered beside it. */
  min-height: 30px;
  max-height: 200px;
  padding: 4px 0;
  line-height: 22px;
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
/* Like the session Chat composer, the dock floats over the conversation, which scrolls
   behind its translucent field instead of ending at a hard edge. */
.bot-dock {
  position: absolute;
  inset: auto 0 0;
  z-index: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 0 max(4px, calc((100% - 760px) / 2)) 20px;
  pointer-events: none;
}
.bot-dock > * {
  pointer-events: auto;
}
.bot-paused {
  padding: 8px;
}
.bot-alert {
  box-sizing: border-box;
  width: 100%;
  max-width: 760px;
  margin: 0 0 8px;
  padding: 6px 12px;
  border-radius: 12px;
  background: color-mix(in srgb, var(--surface) 70%, transparent);
  -webkit-backdrop-filter: blur(18px);
  backdrop-filter: blur(18px);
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
  width: 50px;
  height: 50px;
  border-radius: 50%;
}
.bot-avatar:has(img),
.bot-orb:has(img) {
  background: transparent;
  box-shadow: none;
}
.bot-avatar:has(img) {
  width: 75px;
  height: 75px;
}
.bot-orb:has(img) {
  width: 108px;
  height: 108px;
}
.bot-avatar img,
.bot-orb img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}
.bot-avatar.busy:not(:has(img)) {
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
.bot-orb:not(:has(img))::after {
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
  .bot-avatar.busy:not(:has(img)) {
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
  gap: 12px;
  min-height: 0;
  width: 320px;
  flex-shrink: 0;
  padding: 12px 16px 16px;
  overflow: hidden;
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
.bot-routine-card.off .bot-routine-open > .symbol,
.bot-routine-card.off .bot-card-text span {
  color: var(--muted);
}
.bot-routine-cancel {
  opacity: 0;
}
.bot-routine-open {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 10px;
  min-width: 0;
  padding: 0;
  border: 0;
  border-radius: 8px;
  color: inherit;
  background: none;
  font: inherit;
  text-align: left;
}
.bot-routine-open > .symbol {
  flex-shrink: 0;
  color: var(--bot-color, var(--accent));
}
.bot-routine-open:hover .bot-card-text > span {
  text-decoration: underline;
  text-underline-offset: 2px;
}
.bot-routine-open:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-routine-dialog {
  width: min(560px, calc(100vw - 48px));
}
.bot-routine-dialog textarea {
  width: 100%;
  min-height: 140px;
  padding: 10px 12px;
  resize: vertical;
  font: inherit;
  font-weight: 400;
  line-height: 1.5;
}
.bot-routine-repeat {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  padding: 0;
  border: 0;
}
.bot-routine-repeat legend {
  float: left;
  margin-right: auto;
  padding: 0;
  font-weight: 600;
}
.bot-routine-repeat .theme-select {
  width: 116px;
}
.bot-routine-repeat .theme-select select {
  padding: 0 28px 0 10px;
  font-weight: 400;
}
.bot-routine-repeat input {
  width: 72px;
  height: 30px;
  padding: 0 8px;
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
.bot-panel-footer {
  display: flex;
  gap: 6px;
  margin-top: auto;
}
.bot-panel-footer .standard-button {
  flex: 1;
  justify-content: center;
}
.bot-approval {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  border: 1px solid var(--bot-color, var(--accent));
  border-radius: 12px;
  background: color-mix(in srgb, var(--bot-color, var(--accent)) 8%, var(--surface));
}
.bot-approval p {
  margin: 0;
}
.bot-approval-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-weight: 600;
}
.bot-approval-title > .symbol {
  flex-shrink: 0;
  color: var(--bot-color, var(--accent));
}
.bot-approval pre {
  max-height: 220px;
  margin: 0;
  padding: 8px 10px;
  overflow: auto;
  border-radius: 8px;
  background: var(--canvas);
  font-size: 0.85em;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.bot-approval-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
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
  .bot-dock {
    padding-bottom: 16px;
  }
  .bot-panel {
    order: -1;
    width: auto;
    height: 45%;
    flex-shrink: 0;
  }
}
/* The pill and expanded identity share snapshots so the avatar and name travel together. */
.bot-title .bot-avatar,
.bot-identity .bot-orb {
  view-transition-name: bot-avatar;
}
.bot-identity-name {
  view-transition-name: bot-name;
}
:global(::view-transition-group(bot-avatar)),
:global(::view-transition-group(bot-name)) {
  animation-duration: 320ms;
  animation-timing-function: cubic-bezier(0.22, 1, 0.36, 1);
}
@media (prefers-reduced-motion: reduce) {
  .bot-title .bot-avatar,
  .bot-identity .bot-orb,
  .bot-identity-name {
    view-transition-name: none;
  }
}
.bot-panel-content {
  display: flex;
  flex-direction: column;
  gap: 20px;
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
.bot-panel-bottom {
  flex-shrink: 0;
  max-height: 45%;
  overflow-y: auto;
  border-top: 1px solid var(--rule);
  padding-top: 10px;
}
.bot-computer-card .bot-thumb {
  width: 56px;
  height: 36px;
}
.bot-controls {
  margin-top: 8px;
}
.bot-controls summary {
  color: var(--muted);
  cursor: pointer;
  font-size: 0.85em;
}
.bot-controls .bot-section,
.bot-controls .bot-card-actions,
.bot-controls .bot-panel-footer {
  margin-top: 10px;
}
</style>
