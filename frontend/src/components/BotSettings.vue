<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Icon from './Icon.vue'
import { call, on } from '../shared/api'
import { botColors, botColorStyle, botMascot, botMascots, routineSchedule, journalDayLabel } from '../shared/bot'

// The bot's name, color and system prompt. Each change is saved as soon as it is made, and
// the next reply uses it.
const bot = ref(null)
const name = ref('')
const prompt = ref('')
const error = ref('')
const saved = ref('')
let stop

function load(state) {
  if (!state) return
  const first = !bot.value
  bot.value = state
  if (first) {
    name.value = state.name
    prompt.value = state.prompt || state.defaultPrompt
  }
}
const savingMascot = ref(false)
async function saveMascot(id) {
  if (savingMascot.value || botMascot(bot.value.mascot).id === id) return
  savingMascot.value = true
  error.value = saved.value = ''
  try {
    load(await call('SetBotMascot', id))
    saved.value = 'Mascot saved.'
  } catch (e) {
    error.value = String(e?.message || e)
  } finally {
    savingMascot.value = false
  }
}
const customColor = computed(() => !!bot.value?.color && !botColors.includes(bot.value.color))
const promptChanged = computed(
  () => !!bot.value && prompt.value.trim() !== (bot.value.prompt || bot.value.defaultPrompt),
)
const promptIsDefault = computed(() => !!bot.value && prompt.value.trim() === bot.value.defaultPrompt)

async function save(changes, message) {
  error.value = saved.value = ''
  try {
    const state = await call('SetBotProfile', {
      name: bot.value.name,
      color: bot.value.color || '',
      prompt: bot.value.prompt || '',
      ...changes,
    })
    bot.value = state
    name.value = state.name
    saved.value = message
  } catch (e) {
    error.value = String(e?.message || e)
  }
}
function saveName() {
  if (name.value.trim() === bot.value.name) return (name.value = bot.value.name)
  save({ name: name.value.trim() || 'Bot' }, 'Name saved.')
}
async function savePrompt() {
  await save({ prompt: prompt.value }, 'System prompt saved. The next reply uses it.')
  if (!error.value) prompt.value = bot.value.prompt || bot.value.defaultPrompt
}
// Ignore connector responses from a previous refresh or agent.
const connectors = ref(null)
const connectorError = ref('')
let connectorRequest = 0
async function loadConnectors() {
  const request = ++connectorRequest
  connectors.value = null
  connectorError.value = ''
  try {
    const result = await call('BotConnectors')
    if (request === connectorRequest) connectors.value = result
  } catch (e) {
    if (request === connectorRequest) connectorError.value = String(e?.message || e)
  }
}
// Codex and Antigravity list the models of the user's plan; Claude's come with the bot.
const agentModels = ref([])
const models = computed(() => (bot.value?.agent === 'claude' ? bot.value?.models || [] : agentModels.value))
watch(
  () => bot.value?.agent || '',
  async (agent) => {
    if (agent && agent !== 'antigravity') loadConnectors()
    agentModels.value = []
    if (agent && agent !== 'claude') {
      try {
        const result = (await call('AgentModels', agent)) || []
        if (bot.value?.agent === agent) agentModels.value = result
      } catch (e) {
        error.value = String(e?.message || e)
      }
    }
  },
)
const connectorLabel = (name) => (bot.value?.agent === 'codex' ? name : name.replace(/^claude\.ai /, ''))
const connectorStatus = computed(() => ({
  'needs-auth': bot.value?.agent === 'codex' ? 'Needs sign-in in Codex' : 'Needs sign-in on claude.ai',
  failed: 'Not responding',
}))
async function toggleConnector(name) {
  const enabled = bot.value.connectors || []
  const next = enabled.includes(name) ? enabled.filter((n) => n !== name) : [...enabled, name]
  await run(async () => {
    const state = await call('SetBotConnectors', next)
    saved.value = 'Connectors saved. The next reply uses them.'
    return state
  })
}
async function cancelRoutine(r) {
  error.value = saved.value = ''
  try {
    bot.value = await call('CancelBotRoutine', r.id)
    saved.value = `Canceled ${r.title}.`
  } catch (e) {
    error.value = String(e?.message || e)
  }
}
async function restorePrompt() {
  prompt.value = bot.value.defaultPrompt
  await savePrompt()
}

const busy = ref(false)
async function run(fn) {
  error.value = saved.value = ''
  busy.value = true
  try {
    const state = await fn()
    if (state) load(state)
  } catch (e) {
    error.value = String(e?.message || e)
  } finally {
    busy.value = false
  }
}
function time(ms) {
  return new Date(ms).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })
}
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
// Show only the newest entries, even when one day has many.
const journal = ref([])
async function loadJournal() {
  try {
    const days = (await call('BotJournal', '')) || []
    const recent = []
    let remaining = 5
    for (const day of days) {
      if (!remaining) break
      const entries = day.entries.slice(-remaining).reverse()
      recent.push({ ...day, entries })
      remaining -= entries.length
    }
    journal.value = recent
  } catch {
    // The journal is optional.
  }
}
const forgetEntry = (day, e) =>
  run(async () => {
    await call('ForgetBotJournalEntry', day, e.index, e.text)
    await loadJournal()
  })

watch(
  () => bot.value?.replying,
  (replying, before) => before && !replying && loadJournal(),
)

onMounted(async () => {
  stop = on('bot', load)
  try {
    load(await call('BotState'))
  } catch (e) {
    error.value = String(e?.message || e)
  }
  loadJournal()
})
onBeforeUnmount(() => stop?.())
</script>

<template>
  <div class="settings-groups general-settings bot-settings" :style="botColorStyle(bot?.color)">
    <p v-if="!bot && !error" class="muted caption">Loading…</p>
    <template v-if="bot">
      <section class="settings-group" aria-label="Identity">
        <h3 class="settings-group-title">Identity</h3>
        <div class="settings-card">
          <div class="setting-row">
            <div>
              <label for="bot-name">Name</label>
              <p class="muted caption">Shown in the sidebar and the conversation. The bot knows its name.</p>
            </div>
            <input
              id="bot-name"
              v-model="name"
              class="bot-name-input"
              maxlength="40"
              placeholder="Bot"
              autocorrect="off"
              autocapitalize="off"
              spellcheck="false"
              @change="saveName"
              @keydown.enter="$event.target.blur()"
            />
          </div>
          <div class="setting-row bot-mascot-setting">
            <span id="bot-mascot" tabindex="-1">Mascot</span>
            <div class="bot-mascot-options" role="group" aria-labelledby="bot-mascot">
              <button
                v-for="mascot in botMascots"
                :key="mascot.id"
                class="bot-mascot-option"
                :aria-pressed="botMascot(bot.mascot).id === mascot.id"
                :aria-disabled="savingMascot"
                @click="saveMascot(mascot.id)"
              >
                <span class="bot-mascot-sample">
                  <img v-if="mascot.image" :src="mascot.image" alt="" draggable="false" />
                  <Icon v-else name="bot.message" :size="21" />
                </span>
                <span>{{ mascot.name }}</span>
              </button>
            </div>
          </div>
          <div class="setting-row">
            <div>
              <span id="bot-color-label">Color</span>
              <p class="muted caption">Used for the bot's accents and icon.</p>
            </div>
            <div class="bot-colors" role="radiogroup" aria-labelledby="bot-color-label">
              <button
                id="bot-color"
                class="bot-color accent"
                role="radio"
                :aria-checked="!bot.color"
                aria-label="Theme Accent"
                title="Theme Accent"
                @click="save({ color: '' }, 'Color saved.')"
              />
              <button
                v-for="color in botColors"
                :key="color"
                class="bot-color"
                role="radio"
                :aria-checked="bot.color === color"
                :aria-label="color"
                :title="color"
                :style="botColorStyle(color)"
                @click="save({ color }, 'Color saved.')"
              />
              <label
                class="bot-color custom"
                :class="{ checked: customColor }"
                :style="customColor ? botColorStyle(bot.color) : undefined"
                title="Custom Color"
              >
                <Icon name="plus" :size="11" />
                <input
                  type="color"
                  aria-label="Custom Color"
                  :value="bot.color || '#3b82f6'"
                  @change="save({ color: $event.target.value }, 'Color saved.')"
                />
              </label>
            </div>
          </div>
        </div>
      </section>
      <section class="settings-group" aria-label="Behavior">
        <h3 class="settings-group-title">Behavior</h3>
        <div class="settings-card">
          <div>
            <label for="bot-prompt">System Prompt</label>
            <p class="muted caption">
              A change applies from the next message, which starts a new engine conversation with the recent messages as
              context. Orchestra always adds the bot's name, how to use its computer and the cards it can draw.
            </p>
          </div>
          <textarea
            id="bot-prompt"
            v-model="prompt"
            class="bot-prompt"
            rows="8"
            spellcheck="true"
            @keydown.meta.enter.prevent="promptChanged && savePrompt()"
            @keydown.ctrl.enter.prevent="promptChanged && savePrompt()"
          />
          <div class="bot-prompt-actions">
            <button class="standard-button" :disabled="promptIsDefault && !bot.prompt" @click="restorePrompt">
              Restore Default
            </button>
            <button class="standard-button primary" :disabled="!promptChanged" @click="savePrompt">Save</button>
          </div>
        </div>
      </section>
      <section class="settings-group" aria-labelledby="bot-memory-title" tabindex="0">
        <h3 class="settings-group-title" id="bot-memory-title" tabindex="-1">
          Memory<span v-if="memory.length" class="bot-count">{{ memory.length }}</span>
        </h3>
        <div class="settings-card bot-memory">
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

      <section class="settings-group" aria-labelledby="bot-journal-title" tabindex="0">
        <h3 class="settings-group-title" id="bot-journal-title" tabindex="-1">Journal</h3>
        <div class="settings-card bot-journal">
          <div v-if="journal.length" class="bot-journal-list">
            <section v-for="d in journal" :key="d.day" :aria-label="journalDayLabel(d.day)">
              <h3>{{ journalDayLabel(d.day) }}</h3>
              <ul>
                <li v-for="e in d.entries" :key="e.index">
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
          </div>
          <p v-else class="caption muted">
            {{ bot.name }} notes here what it does for you, and every scheduled task it runs.
          </p>
          <div class="bot-prompt-actions">
            <button class="standard-button" :disabled="busy" @click="run(() => call('OpenBotJournalFolder'))">
              Open Journal Folder
            </button>
          </div>
        </div>
      </section>
      <section class="settings-group" aria-labelledby="bot-debug-title">
        <h3 id="bot-debug-title" class="settings-group-title">Debug</h3>
        <div class="settings-card">
          <div class="setting-row">
            <div>
              <label for="bot-debug">Debug Mode</label>
              <p class="muted caption">Show tool calls and their results in the conversation.</p>
            </div>
            <button
              id="bot-debug"
              class="switch"
              :class="{ on: bot.debug }"
              role="switch"
              :aria-checked="!!bot.debug"
              :disabled="busy"
              @click="run(() => call('SetBotDebug', !bot.debug))"
            >
              <span />
            </button>
          </div>
        </div>
      </section>
      <section class="settings-group" aria-label="Access">
        <h3 id="bot-connectors" class="settings-group-title" tabindex="-1">Access</h3>
        <div class="settings-card">
          <label class="bot-model">
            <span>Agent</span>
            <div class="theme-select general-select">
              <select
                :value="bot.agent"
                :disabled="busy || !!bot.replying"
                @change="run(() => call('SetBotAgent', $event.target.value))"
              >
                <option value="claude">Claude Code</option>
                <option value="codex">Codex</option>
                <option value="antigravity">Antigravity CLI</option>
              </select>
              <Icon name="chevron.up.chevron.down" :size="10" />
            </div>
          </label>
          <label class="bot-model">
            <span>Model</span>
            <div class="theme-select general-select">
              <select :value="bot.model" :disabled="busy" @change="run(() => call('SetBotModel', $event.target.value))">
                <option value="">Default</option>
                <option v-if="bot.model && !models.some((m) => m.id === bot.model)" :value="bot.model">
                  {{ bot.model }}
                </option>
                <option v-for="m in models" :key="m.id" :value="m.id">{{ m.name }}</option></select
              ><Icon name="chevron.up.chevron.down" :size="10" />
            </div>
          </label>
          <p v-if="bot.agent === 'antigravity'" class="muted caption bot-connectors-intro">
            The bot runs on the Antigravity CLI with your Google sign-in. It can use its computer, but not connectors
            yet.
          </p>
          <p v-else-if="bot.agent === 'codex'" class="muted caption bot-connectors-intro">
            Choose which of your connected ChatGPT apps and enabled Codex MCP servers the bot can use. Tools marked
            read-only run on their own. Other tools ask for approval, and scheduled tasks can only read.
          </p>
          <p v-else class="muted caption bot-connectors-intro">
            Let the bot use the connectors you use with Claude, such as Gmail or Google Calendar. It searches, lists and
            reads on its own. Before a tool that sends, creates, changes or deletes something, it asks you to allow that
            call, and scheduled tasks can only read.
          </p>
          <template v-if="bot.agent !== 'antigravity'">
            <p v-if="!connectors && !connectorError" class="muted caption" role="status">Checking your connectors…</p>
            <p v-else-if="connectorError" class="caption error" role="alert">{{ connectorError }}</p>
            <p v-else-if="!connectors.length" class="muted caption">
              {{
                bot.agent === 'codex'
                  ? 'No connected ChatGPT apps or enabled MCP servers found in Codex.'
                  : 'No claude.ai connectors found. Connect them on claude.ai, then check again.'
              }}
            </p>
            <div v-for="c in connectors || []" :key="c.name" class="setting-row">
              <div>
                <label :for="`connector-${c.name}`">{{ c.label || connectorLabel(c.name) }}</label>
                <p v-if="connectorStatus[c.status]" class="muted caption">{{ connectorStatus[c.status] }}</p>
              </div>
              <button
                :id="`connector-${c.name}`"
                class="switch"
                :class="{ on: bot.connectors?.includes(c.name) }"
                role="switch"
                :aria-checked="!!bot.connectors?.includes(c.name)"
                :aria-label="`Let the bot use ${c.label || connectorLabel(c.name)}`"
                :disabled="
                  busy || (c.status !== 'connected' && c.status !== 'configured' && !bot.connectors?.includes(c.name))
                "
                @click="toggleConnector(c.name)"
              >
                <span />
              </button>
            </div>
            <div v-if="connectors || connectorError" class="bot-prompt-actions">
              <button class="standard-button" @click="loadConnectors">Check Again</button>
            </div>
          </template>
        </div>
      </section>
      <section class="settings-group" aria-label="Scheduled Tasks">
        <h3 id="bot-routines" class="settings-group-title" tabindex="-1">Scheduled Tasks</h3>
        <div class="settings-card">
          <p class="muted caption bot-connectors-intro">
            Ask the bot to remind you, check something or write to you later, once or on a schedule. Tasks run while
            Orchestra is open; one missed while it was closed runs when it opens.
          </p>
          <p v-if="!bot.routines?.length" class="muted caption">Nothing is scheduled.</p>
          <div v-for="r in bot.routines || []" :key="r.id" class="setting-row">
            <div>
              <span>{{ r.title }}</span>
              <p class="muted caption">{{ routineSchedule(r) }}</p>
            </div>
            <button class="standard-button" :aria-label="`Cancel ${r.title}`" @click="cancelRoutine(r)">Cancel</button>
          </div>
        </div>
      </section>
    </template>
    <p v-if="error" class="caption error" role="alert">{{ error }}</p>
    <p v-else class="muted caption" role="status">{{ saved }}</p>
  </div>
</template>

<style scoped>
.bot-mascot-setting {
  flex-direction: column;
  align-items: stretch;
}
.bot-mascot-options {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 84px), 1fr));
  gap: 6px;
}
.bot-mascot-option {
  display: grid;
  grid-template-rows: 60px auto;
  justify-items: center;
  gap: 4px;
  padding: 6px;
  border: 1px solid var(--rule);
  border-radius: 10px;
  background: var(--surface);
  color: var(--text);
  font: inherit;
}
.bot-mascot-option:hover,
.bot-mascot-option[aria-pressed='true'] {
  background: var(--selection);
  border-color: var(--accent);
}
.bot-mascot-option:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-mascot-sample {
  display: grid;
  place-items: center;
  width: 60px;
  height: 60px;
}
.bot-mascot-sample:not(:has(img)) {
  align-self: center;
  width: 40px;
  height: 40px;
  border-radius: 50%;
  background: var(--bot-color, var(--accent));
  color: var(--on-bot-color, var(--on-accent));
}
.bot-mascot-sample img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.bot-name-input {
  width: 220px;
  flex-shrink: 0;
}
.bot-colors {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}
.bot-color {
  position: relative;
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  border-radius: 50%;
  color: var(--muted);
  background: var(--bot-color);
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--text) 15%, transparent);
  cursor: pointer;
}
.bot-color.accent {
  background: var(--accent);
}
.bot-color.custom {
  border: 1px dashed var(--rule);
  background: var(--bot-color, transparent);
  box-shadow: none;
}
.bot-color.custom.checked {
  color: var(--on-bot-color);
}
.bot-color.custom input {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  opacity: 0;
  cursor: pointer;
}
.bot-color[aria-checked='true'],
.bot-color.custom.checked {
  outline: 2px solid var(--text);
  outline-offset: 2px;
}
.bot-color:focus-visible,
.bot-color.custom:focus-within {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.bot-prompt {
  width: 100%;
  min-height: 160px;
  margin-top: 12px;
  resize: vertical;
  line-height: 1.5;
}
.bot-connectors-intro {
  margin: 0 0 4px;
}
.bot-prompt-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 12px;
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
  max-height: none;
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
.bot-model {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.bot-model > span {
  font-size: 0.9em;
}
.bot-count {
  margin-left: 6px;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--rule);
  font-size: 0.9em;
}
</style>
