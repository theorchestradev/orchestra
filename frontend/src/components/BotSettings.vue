<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import Icon from './Icon.vue'
import { call, on } from '../shared/api'
import { botColors, botColorStyle, routineSchedule } from '../shared/bot'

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
// Connectors come from the signed-in Claude Code, which takes a few seconds to check them.
const connectors = ref(null)
const connectorError = ref('')
async function loadConnectors() {
  connectors.value = null
  connectorError.value = ''
  try {
    connectors.value = await call('BotConnectors')
  } catch (e) {
    connectorError.value = String(e?.message || e)
  }
}
const connectorLabel = (name) => name.replace(/^claude\.ai /, '')
const connectorStatus = { 'needs-auth': 'Needs sign-in on claude.ai', failed: 'Not responding' }
async function toggleConnector(name) {
  const enabled = bot.value.connectors || []
  const next = enabled.includes(name) ? enabled.filter((n) => n !== name) : [...enabled, name]
  error.value = saved.value = ''
  try {
    bot.value = await call('SetBotConnectors', next)
    saved.value = 'Connectors saved. The next reply uses them.'
  } catch (e) {
    error.value = String(e?.message || e)
  }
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

onMounted(async () => {
  stop = on('bot', load)
  try {
    load(await call('BotState'))
  } catch (e) {
    error.value = String(e?.message || e)
  }
  loadConnectors()
})
onBeforeUnmount(() => stop?.())
</script>

<template>
  <div class="settings-groups general-settings bot-settings">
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
          <div class="setting-row">
            <div>
              <span id="bot-color-label">Color</span>
              <p class="muted caption">Used for the bot's avatar and sidebar icon.</p>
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
              A change applies from the next message, which starts a new Claude Code session with the recent messages as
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
      <section class="settings-group" aria-label="Connectors">
        <h3 id="bot-connectors" class="settings-group-title" tabindex="-1">Connectors</h3>
        <div class="settings-card">
          <p class="muted caption bot-connectors-intro">
            Let the bot read the connectors you use with Claude, such as Gmail or Google Calendar. It can only search,
            list and read: tools that send, create, change or delete are refused. Each one it uses appears in its reply.
          </p>
          <p v-if="!connectors && !connectorError" class="muted caption" role="status">Checking your connectors…</p>
          <p v-else-if="connectorError" class="caption error" role="alert">{{ connectorError }}</p>
          <p v-else-if="!connectors.length" class="muted caption">
            No claude.ai connectors found. Connect them on claude.ai, then check again.
          </p>
          <div v-for="c in connectors || []" :key="c.name" class="setting-row">
            <div>
              <label :for="`connector-${c.name}`">{{ connectorLabel(c.name) }}</label>
              <p v-if="connectorStatus[c.status]" class="muted caption">{{ connectorStatus[c.status] }}</p>
            </div>
            <button
              :id="`connector-${c.name}`"
              class="switch"
              :class="{ on: bot.connectors?.includes(c.name) }"
              role="switch"
              :aria-checked="!!bot.connectors?.includes(c.name)"
              :aria-label="`Let the bot read ${connectorLabel(c.name)}`"
              :disabled="c.status !== 'connected' && !bot.connectors?.includes(c.name)"
              @click="toggleConnector(c.name)"
            >
              <span />
            </button>
          </div>
          <div v-if="connectors || connectorError" class="bot-prompt-actions">
            <button class="standard-button" @click="loadConnectors">Check Again</button>
          </div>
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
</style>
