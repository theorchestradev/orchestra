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
  screenKey,
  screenPoint,
  stepStatus,
} from '../shared/bot'
import Icon from './Icon.vue'
import { Renderer } from '@openuidev/vue-lang'
import { actionMessage, botLibrary, setBotLinkOpener, splitReply } from '../shared/botUI'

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
  nextTick(() => document.querySelector('.bot-page h1')?.focus())
})
onBeforeUnmount(() => {
  stops.forEach((stop) => stop())
  clearInterval(screenTimer)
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
      <h1 class="bot-title" tabindex="-1">{{ bot?.name || 'Bot' }}</h1>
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
            <span class="bot-avatar large"><Icon name="bot.message" :size="28" /></span>
            <h2>Ask {{ bot.name }} anything</h2>
            <p class="muted">Replies come from {{ modelName }} through Claude Code.</p>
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
              <p v-if="m.routine" class="bot-routine"><Icon name="clock" :size="12" />{{ m.routine }}</p>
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
    <aside v-else-if="bot" class="bot-panel" :aria-label="`${bot.name} details`">
      <header class="bot-identity">
        <span class="bot-avatar"><Icon name="bot.message" :size="22" /></span>
        <div>
          <strong class="truncate">{{ bot.name }}</strong>
          <span class="muted" role="status">{{ status }}</span>
        </div>
      </header>
      <section class="bot-computer" :aria-label="`${bot.name}'s computer`">
        <div class="bot-row">
          <Icon name="macwindow" :size="15" /><span class="truncate">{{ bot.name }}'s computer</span
          ><small class="muted" :class="{ error: bot.computer.status === 'error' }" role="status">{{
            computerLabel(bot.computer)
          }}</small>
        </div>
        <p v-if="bot.computer.message" class="caption" :class="bot.computer.status === 'error' ? 'error' : 'muted'">
          {{ bot.computer.message }}
        </p>
        <button class="standard-button bot-show-screen" @click="toggleScreen(true)">Show Screen</button>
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
          {{ confirmErase ? 'Confirm Erase' : 'Erase Computer…' }}
        </button>
      </section>
      <label class="bot-field">
        <span>Model</span>
        <div class="theme-select general-select">
          <select :value="bot.model" :disabled="busy" @change="run(() => call('SetBotModel', $event.target.value))">
            <option value="">Default</option>
            <option v-for="m in bot.models" :key="m.id" :value="m.id">{{ m.name }}</option></select
          ><Icon name="chevron.up.chevron.down" :size="10" />
        </div>
      </label>
      <div class="bot-actions">
        <button class="standard-button" :disabled="busy" @click="run(() => call('SetBotPaused', !bot.paused))">
          <Icon :name="bot.paused ? 'play.fill' : 'pause'" :size="12" />{{ bot.paused ? 'Resume' : 'Pause' }}
        </button>
        <button class="standard-button" :disabled="busy || !bot.messages.length" @click="run(() => call('ClearBot'))">
          Clear Conversation
        </button>
      </div>
    </aside>
  </section>
</template>

<style scoped>
.bot-page {
  display: flex;
  flex: 1;
  gap: 24px;
  min-width: 0;
  min-height: 0;
  padding: 24px;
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
.bot-title {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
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
  padding: 8px max(4px, calc((100% - 760px) / 2)) 16px;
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
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 4px;
  color: var(--muted);
  font-size: 0.85em;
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
  max-width: 420px;
  margin: auto;
  text-align: center;
}
.bot-empty h2 {
  margin: 0;
  font-size: 1.15em;
}
.bot-empty p {
  margin: 0;
}
.bot-avatar {
  display: grid;
  flex-shrink: 0;
  place-items: center;
  width: 40px;
  height: 40px;
  border-radius: 12px;
  color: var(--on-bot-color, var(--on-accent));
  background: var(--bot-color, var(--accent));
}
.bot-avatar.large {
  width: 56px;
  height: 56px;
  border-radius: 16px;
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
  gap: 16px;
  align-self: flex-start;
  width: 280px;
  flex-shrink: 0;
  padding: 20px;
  border: 1px solid var(--rule);
  border-radius: 16px;
  background: var(--surface);
}
.bot-identity {
  display: flex;
  align-items: center;
  gap: 12px;
}
.bot-identity div {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.bot-row {
  display: flex;
  align-items: center;
  gap: 10px;
}
.bot-row small {
  margin-left: auto;
}
.bot-computer {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.bot-computer p {
  margin: 0;
  overflow-wrap: anywhere;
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
.bot-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.bot-field > span {
  color: var(--muted);
  font-size: 0.9em;
}
.bot-actions {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.bot-computer .standard-button,
.bot-actions .standard-button {
  justify-content: flex-start;
}
/* Without the screen, the thread scrolls at the window's edge and the panel floats over its
   right side. The padding keeps the messages in line with the composer. */
@media (min-width: 901px) {
  .bot-page:not(.with-screen) {
    position: relative;
  }
  .bot-page:not(.with-screen) .bot-main {
    padding-right: 304px;
  }
  .bot-page:not(.with-screen) .bot-thread {
    align-self: stretch;
    width: auto;
    margin: -24px -328px 0 -24px;
    padding: 32px calc(328px + max(4px, (100% - 760px) / 2)) 16px calc(24px + max(4px, (100% - 760px) / 2));
  }
  .bot-page:not(.with-screen) .bot-panel {
    position: absolute;
    top: 24px;
    right: 24px;
    z-index: 1;
  }
}
@media (max-width: 900px) {
  .bot-page.with-screen {
    flex-direction: column;
  }
  .bot-page.with-screen .bot-main {
    flex: 1 1 0;
    min-height: 200px;
  }
  .bot-page {
    flex-direction: column-reverse;
    padding: 16px;
    gap: 12px;
  }
  .bot-panel {
    flex-direction: row;
    flex-wrap: wrap;
    align-items: center;
    align-self: stretch;
    width: auto;
    padding: 12px 16px;
  }
  .bot-actions,
  .bot-computer > :not(.bot-show-screen) {
    display: none;
  }
  .bot-panel .bot-field {
    flex: 1;
    min-width: 160px;
  }
}
</style>
