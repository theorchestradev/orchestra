<script>
// Drafts and attachments outlive the view, which remounts when the session restarts.
const composing = new Map()
</script>
<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { call, on, onFileDrop, openURL } from '../shared/api'
import ChatMarkdown from './ChatMarkdown.vue'
import ChatModelPicker from './ChatModelPicker.vue'
import Icon from './Icon.vue'
import Attachments from './Attachments.vue'
import { agentIcon, agents } from '../shared/appearance'
import {
  applyChatUpdate,
  base64,
  maxPastedImage,
  pastedImages,
  splitAttachments,
  withAttachments,
} from '../shared/chat'
const props = defineProps({
  session: Object,
  appearance: String,
  visible: Boolean,
  showTools: Boolean,
})
const emit = defineEmits(['error', 'key', 'model'])
const state = ref({ revision: -1, messages: [], busy: false, ready: false })
const saved = composing.get(props.session.id)
const draft = ref(saved?.draft || '')
const attachments = ref(saved?.attachments || [])
const form = ref(null)
const draggingFiles = ref(false)
function dragFiles(event) {
  if (!Array.from(event.dataTransfer?.types || []).includes('Files')) return
  event.preventDefault()
  draggingFiles.value = true
}
function leaveFiles(event) {
  if (!form.value?.contains(event.relatedTarget)) draggingFiles.value = false
}
const answers = ref({})
const sending = ref(false)
const started = ref(false)
watch(
  () => state.value.messages,
  (messages) => {
    if (messages.some((message) => !['diagnostic', 'error'].includes(message.role))) started.value = true
  },
)
const responding = ref(new Set())
const scroller = ref(null)
// The composer floats over the conversation, which keeps room for it below the last message.
const composerHeight = ref(0)
const composerObserver = new ResizeObserver(([entry]) => {
  composerHeight.value = entry.target.offsetHeight
  scroll()
})
const composer = ref(null)
let unsubscribe,
  unsubscribeDrop,
  alive = true,
  attaching = true,
  pending = [],
  follow = true
// Tool calls are hidden unless the user turns them on in Settings → Chat Interface.
const shownMessages = computed(() =>
  props.showTools ? state.value.messages : state.value.messages.filter((m) => m.role !== 'tool'),
)
const pendingRequests = computed(() => state.value.messages.filter((m) => m.status === 'pending'))
const agentName = computed(() => agents.find((agent) => agent.id === props.session.agent)?.name || props.session.name)
const canSend = computed(
  () =>
    props.session.running && state.value.ready && !state.value.busy && !pendingRequests.value.length && !sending.value,
)
const hasMessage = computed(() => Boolean(draft.value.trim() || attachments.value.length))
const working = computed(() => props.session.running && (state.value.busy || pendingRequests.value.length > 0))
// Changing the model resumes the conversation, so it waits for the turn and needs the conversation ID.
const modelHint = computed(() =>
  props.session.running && props.session.hasLaunched && !props.session.agentSessionID
    ? 'Conversation ID unavailable. Choose a model when creating a new session.'
    : working.value
      ? 'Wait for the current turn or interrupt it before changing the model.'
      : '',
)
const status = computed(() =>
  !props.session.running
    ? 'Session stopped'
    : !state.value.ready
      ? 'Connecting…'
      : pendingRequests.value.length
        ? 'Waiting for your response'
        : state.value.busy
          ? 'Working…'
          : '',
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
  unsubscribeDrop = onFileDrop((x, y, paths) => {
    draggingFiles.value = false
    if (props.visible && form.value?.contains(document.elementFromPoint(x, y))) attach(paths)
  })
  grow()
  composerObserver.observe(form.value)
  if (props.visible) composer.value?.focus()
})
onBeforeUnmount(() => {
  alive = false
  composerObserver.disconnect()
  unsubscribe?.()
  unsubscribeDrop?.()
})
watch([draft, attachments], ([text, files]) => {
  if (text || files.length) composing.set(props.session.id, { draft: text, attachments: files })
  else composing.delete(props.session.id)
  nextTick(grow)
})
// The composer grows with its text up to the CSS maximum height.
function grow() {
  const element = composer.value
  if (!element) return
  element.style.height = 'auto'
  element.style.height = element.scrollHeight + 'px'
}
function attach(paths) {
  attachments.value = [...new Set([...attachments.value, ...paths])]
  composer.value?.focus()
}
async function chooseFiles() {
  try {
    const paths = await call('ChooseFiles')
    if (paths?.length) attach(paths)
    else composer.value?.focus()
  } catch (error) {
    emit('error', String(error))
  }
}
async function pasteImages(event) {
  const images = pastedImages(event.clipboardData)
  if (!images.length) return
  event.preventDefault()
  if (images.some((image) => image.size > maxPastedImage)) {
    emit('error', 'The clipboard image is larger than 20 MB.')
    return
  }
  // Images saved before a failure stay attached, so a partial paste is not lost.
  const paths = []
  try {
    for (const image of images) paths.push(await call('SavePastedImage', props.session.id, await base64(image)))
  } catch (error) {
    emit('error', String(error))
  }
  if (paths.length) attach(paths)
}
// A slide comment joins the draft on its own line; the user reviews and sends it.
function insert(text) {
  draft.value = draft.value.trim() ? draft.value.trimEnd() + '\n' + text : text
  nextTick(() => {
    grow()
    composer.value?.focus()
  })
  return true
}
defineExpose({ insert })
function detach(path) {
  attachments.value = attachments.value.filter((item) => item !== path)
  composer.value?.focus()
}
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
  if (!canSend.value || !hasMessage.value) return
  const text = draft.value,
    files = attachments.value
  sending.value = true
  try {
    await call('SendChat', props.session.id, withAttachments(text, files))
    started.value = true
    if (draft.value === text) draft.value = ''
    if (attachments.value === files) attachments.value = []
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
  <div class="chat-view" :class="{ 'chat-welcome': !started }" :style="{ '--composer-height': composerHeight + 'px' }">
    <div
      ref="scroller"
      class="chat-scroll"
      @scroll="follow = $event.target.scrollHeight - $event.target.scrollTop - $event.target.clientHeight < 80"
      @click="link"
    >
      <div v-show="started" class="chat-messages" role="log" aria-label="Conversation" aria-live="off">
        <article
          v-for="message in shownMessages"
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
            <ChatMarkdown v-if="message.role === 'assistant'" :text="message.text" :session-id="session.id" />
            <template v-else-if="message.role === 'user'">
              <p
                v-if="splitAttachments(message.text).text.trim()"
                class="chat-plain"
                v-text="splitAttachments(message.text).text"
              />
              <Attachments :paths="splitAttachments(message.text).paths" @error="emit('error', $event)" />
            </template>
            <p v-else class="chat-plain">{{ message.text }}</p>
            <span v-if="message.status === 'interrupted'" class="muted caption">Interrupted</span>
          </template>
        </article>
      </div>
    </div>
    <form
      ref="form"
      class="chat-composer"
      @submit.prevent="send"
      @dragenter="dragFiles"
      @dragover="dragFiles"
      @dragleave="leaveFiles"
      @drop="draggingFiles = false"
    >
      <div class="chat-input" :class="{ 'chat-drop-active': draggingFiles }">
        <div v-if="draggingFiles" class="chat-drop-hint" role="status">
          <Icon name="plus" :size="20" />
          <span>Drop files to attach</span>
        </div>
        <Attachments :paths="attachments" removable @remove="detach" @error="emit('error', $event)" />
        <label class="visually-hidden" :for="'message-' + session.id">Message {{ session.name }}</label>
        <textarea
          :id="'message-' + session.id"
          ref="composer"
          v-model="draft"
          autocomplete="off"
          autocorrect="off"
          autocapitalize="off"
          rows="2"
          maxlength="1048576"
          :placeholder="'Message ' + session.name + '… Enter to send, Shift+Enter for a new line'"
          @keydown="keys"
          @paste="pasteImages"
        />
        <div class="chat-input-bar">
          <button
            type="button"
            class="chat-round chat-attach"
            aria-label="Attach Files"
            title="Attach files. You can also drop or paste files here."
            @click="chooseFiles"
          >
            <Icon name="plus" :size="14" />
          </button>
          <span class="muted caption truncate" role="status">{{ status }}</span>
          <ChatModelPicker
            :session="session"
            :visible="visible"
            :disabled="!!modelHint"
            :hint="modelHint"
            @choose="emit('model', $event)"
          />
          <button
            v-if="working"
            type="button"
            class="chat-round chat-send"
            aria-label="Interrupt"
            title="Interrupt the agent"
            @click="interrupt"
          >
            <Icon name="stop.fill" :size="12" />
          </button>
          <button
            v-else
            type="submit"
            class="chat-round chat-send"
            aria-label="Send"
            title="Send"
            :disabled="!canSend || !hasMessage"
          >
            <Icon name="arrow.up" :size="14" />
          </button>
        </div>
      </div>
    </form>
  </div>
</template>
