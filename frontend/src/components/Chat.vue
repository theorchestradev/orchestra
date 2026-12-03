<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { call, on, openURL } from '../shared/api'
import ChatMarkdown from './ChatMarkdown.vue'
import { agentIcon, agents } from '../shared/appearance'
import { applyChatUpdate } from '../shared/chat'
const props = defineProps({
  session: Object,
  appearance: String,
  visible: Boolean,
  notice: { type: Boolean, default: true },
})
const emit = defineEmits(['error', 'key'])
const state = ref({ revision: -1, messages: [], busy: false, ready: false })
const draft = ref('')
const answers = ref({})
const sending = ref(false)
const responding = ref(new Set())
const scroller = ref(null)
const composer = ref(null)
let unsubscribe,
  alive = true,
  attaching = true,
  pending = [],
  follow = true
const pendingRequests = computed(() => state.value.messages.filter((m) => m.status === 'pending'))
const agentName = computed(() => agents.find((agent) => agent.id === props.session.agent)?.name || props.session.name)
const canSend = computed(
  () =>
    props.session.running && state.value.ready && !state.value.busy && !pendingRequests.value.length && !sending.value,
)
async function scroll() {
  await nextTick()
  if (follow && scroller.value) scroller.value.scrollTop = scroller.value.scrollHeight
}
function apply(update) {
  state.value = applyChatUpdate(state.value, update)
  scroll()
}
onMounted(async () => {
  unsubscribe = on('chat', (update) => {
    if (update.id !== props.session.id) return
    if (attaching) pending.push(update)
    else apply(update)
  })
  try {
    if (!props.session.running && !props.session.hasLaunched && !props.session.restored)
      await call('StartSession', props.session.id, false, 100, 32)
    const snapshot = await call('ChatSnapshot', props.session.id)
    if (!alive) return
    apply(snapshot)
    for (const update of pending.sort((a, b) => a.revision - b.revision)) apply(update)
    pending = []
  } catch (error) {
    if (alive) emit('error', String(error))
  } finally {
    attaching = false
    pending = []
  }
  if (props.visible) composer.value?.focus()
})
onBeforeUnmount(() => {
  alive = false
  unsubscribe?.()
})
watch(
  () => Boolean(draft.value.trim()),
  (hasDraft) => {
    call('SetChatDraft', props.session.id, hasDraft).catch((error) => emit('error', String(error)))
  },
)
watch(
  () => props.visible,
  (visible) => {
    if (visible) nextTick(() => composer.value?.focus())
  },
)
async function send() {
  if (!canSend.value || !draft.value.trim()) return
  const text = draft.value
  sending.value = true
  try {
    await call('SendChat', props.session.id, text)
    if (draft.value === text) draft.value = ''
    follow = true
    scroll()
  } catch (error) {
    emit('error', String(error))
  } finally {
    sending.value = false
    composer.value?.focus()
  }
}
async function interrupt() {
  try {
    await call('InterruptChat', props.session.id)
  } catch (error) {
    emit('error', String(error))
  }
}
// session allows the request's tool until the chat stops, as well as this request.
async function respond(message, allow = false, cancelled = false, session = false) {
  if (responding.value.has(message.id)) return
  responding.value.add(message.id)
  try {
    if (session) await call('AllowChatForSession', props.session.id, message.id)
    else
      await call(
        'RespondChat',
        props.session.id,
        message.id,
        answers.value[message.id] ?? (message.kind === 'editor' ? message.text : ''),
        allow,
        cancelled,
      )
  } catch (error) {
    emit('error', String(error))
  } finally {
    responding.value.delete(message.id)
  }
}
function keys(event) {
  emit('key')
  if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault()
    send()
  }
}
function link(event) {
  const anchor = event.target.closest('a')
  if (anchor) {
    event.preventDefault()
    openURL(anchor.getAttribute('href'))
  }
}
</script>
<template>
  <div class="chat-view">
    <p v-if="notice" class="chat-notice muted caption">
      Chat stops when Orchestra quits. Use CLI for attachments, terminal tools, and agent menus.
    </p>
    <div
      ref="scroller"
      class="chat-scroll"
      @scroll="follow = $event.target.scrollHeight - $event.target.scrollTop - $event.target.clientHeight < 80"
      @click="link"
    >
      <div v-if="!state.messages.length" class="chat-empty">
        <p class="muted">
          {{
            session.deck
              ? 'Tell the agent what the deck is about, who it is for and how it should look.'
              : session.doc
                ? 'Tell the agent what the document is about, who it is for and how it should read.'
                : 'Messages sent in Chat appear here.'
          }}
        </p>
      </div>
      <div class="chat-messages" role="log" aria-label="Conversation" aria-live="off">
        <article
          v-for="message in state.messages"
          :key="message.id"
          class="chat-message"
          :class="'chat-' + message.role"
        >
          <template v-if="message.role === 'tool'">
            <details>
              <summary>
                <strong>{{ message.title || 'Tool' }}</strong
                ><span class="muted caption">{{ message.status }}</span>
              </summary>
              <pre>{{ message.text }}</pre>
            </details>
          </template>
          <template v-else-if="message.role === 'permission'">
            <strong>{{ message.title || 'Agent request' }}</strong>
            <pre v-if="message.text && message.kind !== 'editor'">{{ message.text }}</pre>
            <form v-if="message.status === 'pending'" class="chat-permission" @submit.prevent="respond(message, true)">
              <select
                v-if="message.kind === 'select'"
                v-model="answers[message.id]"
                :aria-label="message.title"
                required
              >
                <option disabled :value="undefined">Choose an option</option>
                <option v-for="option in message.options" :key="option" :value="option">{{ option }}</option>
              </select>
              <textarea
                v-if="['input', 'editor'].includes(message.kind)"
                :value="answers[message.id] ?? (message.kind === 'editor' ? message.text : '')"
                :aria-label="message.title"
                rows="3"
                @input="answers[message.id] = $event.target.value"
              />
              <div class="chat-actions">
                <button
                  class="standard-button"
                  type="button"
                  :disabled="responding.has(message.id)"
                  @click="respond(message, false, !['permission', 'confirm'].includes(message.kind))"
                >
                  {{ ['permission', 'confirm'].includes(message.kind) ? 'Deny' : 'Cancel' }}
                </button>
                <button
                  v-if="message.kind === 'permission' && message.tool"
                  class="standard-button"
                  type="button"
                  :disabled="responding.has(message.id)"
                  :title="`Allow ${message.tool} without asking again until this chat stops`"
                  @click="respond(message, true, false, true)"
                >
                  Allow for Session
                </button>
                <button class="standard-button" type="submit" :disabled="responding.has(message.id)">
                  {{ ['permission', 'confirm'].includes(message.kind) ? 'Allow Once' : 'Submit' }}
                </button>
              </div>
            </form>
            <span v-else class="muted caption">{{ message.status }}</span>
          </template>
          <template v-else>
            <strong class="chat-author">
              <img v-if="message.role === 'assistant'" :src="agentIcon(session.agent, appearance)" alt="" />
              {{
                message.role === 'user'
                  ? 'You'
                  : message.role === 'assistant'
                    ? agentName
                    : message.role === 'error'
                      ? 'Error'
                      : 'Agent notice'
              }}
            </strong>
            <ChatMarkdown v-if="message.role === 'assistant'" :text="message.text" />
            <p v-else class="chat-plain">{{ message.text }}</p>
            <span v-if="message.status === 'interrupted'" class="muted caption">Interrupted</span>
          </template>
        </article>
      </div>
    </div>
    <form class="chat-composer" @submit.prevent="send">
      <label class="visually-hidden" :for="'message-' + session.id">Message {{ session.name }}</label>
      <textarea
        :id="'message-' + session.id"
        ref="composer"
        v-model="draft"
        rows="3"
        maxlength="1048576"
        :placeholder="'Message ' + session.name + '…'"
        @keydown="keys"
      />
      <div class="chat-composer-footer">
        <span class="muted caption" role="status">{{
          !session.running
            ? 'Session stopped'
            : !state.ready
              ? 'Connecting…'
              : pendingRequests.length
                ? 'Waiting for your response'
                : state.busy
                  ? 'Working…'
                  : 'Enter to send · Shift+Enter for a new line'
        }}</span>
        <button
          v-if="(state.busy || pendingRequests.length) && session.running"
          type="button"
          class="standard-button"
          @click="interrupt"
        >
          Interrupt
        </button>
        <button type="submit" class="standard-button" :disabled="!canSend || !draft.trim()">Send</button>
      </div>
    </form>
  </div>
</template>
