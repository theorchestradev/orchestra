<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { launchOptions } from '../shared/agentModels'
import { menuKeys } from '../shared/menu'
import { effortLabel, modelEfforts } from '../shared/workItems'
import Icon from './Icon.vue'
// Chooses the model and effort of a chat session; the parent applies them by resuming the conversation.
const props = defineProps({ session: Object, disabled: Boolean, hint: String, visible: Boolean })
const emit = defineEmits(['choose'])
const trigger = ref(null),
  popup = ref(null),
  open = ref(false),
  position = ref({}),
  options = ref(null),
  error = ref('')
const models = computed(() => options.value?.models || [])
// A model the catalog does not list, like one typed in New Session, stays shown and selected.
const listed = computed(() =>
  props.session.model && !models.value.some((m) => m.id === props.session.model)
    ? [...models.value, { id: props.session.model, name: props.session.model }]
    : models.value,
)
const effortsFor = (model) => (models.value.length ? modelEfforts(models.value, model) : options.value?.efforts || [])
const efforts = computed(() => effortsFor(props.session.model))
const supported = computed(
  () => !options.value || options.value.customModel || models.value.length || efforts.value.length,
)
const label = computed(() => {
  const model = props.session.model
  const name = model ? models.value.find((m) => m.id === model)?.name || model : 'Default model'
  return props.session.effort ? name + ' ' + effortLabel(props.session.effort) : name
})
async function load() {
  error.value = ''
  try {
    options.value = await launchOptions(props.session.agent, props.session.profileID || '')
  } catch (e) {
    error.value = String(e)
  }
  await nextTick()
  place()
}
load()
function place() {
  if (!popup.value || !trigger.value) return
  // The full list's height, even while a previous placement limits it.
  const r = trigger.value.getBoundingClientRect(),
    height = popup.value.scrollHeight + popup.value.offsetHeight - popup.value.clientHeight,
    width = popup.value.offsetWidth,
    above = r.top - 14,
    below = innerHeight - r.bottom - 14
  // Open above the composer when the list fits there, else on the roomier side, scrolling within it.
  const up = height <= above || above >= below,
    maxHeight = Math.max(0, up ? above : below)
  position.value = {
    left: Math.max(8, Math.min(r.right - width, innerWidth - width - 8)) + 'px',
    top: (up ? r.top - 6 - Math.min(height, maxHeight) : r.bottom + 6) + 'px',
    maxHeight: maxHeight + 'px',
  }
}
function outside(event) {
  if (!popup.value?.contains(event.target) && !trigger.value?.contains(event.target)) close()
}
function listen(on) {
  const method = on ? 'addEventListener' : 'removeEventListener'
  document[method]('pointerdown', outside)
  window[method]('resize', place)
}
async function show() {
  if (open.value || props.disabled) return
  open.value = true
  listen(true)
  if (error.value) load()
  await nextTick()
  place()
  ;(popup.value?.querySelector('[aria-checked="true"]') || popup.value?.querySelector('button'))?.focus()
}
function close(restoreFocus = false) {
  if (!open.value) return
  open.value = false
  listen(false)
  if (restoreFocus) trigger.value?.focus()
}
// A new model keeps the effort when it supports it.
function choose(model, effort) {
  close(true)
  if (effort !== '' && !effortsFor(model).includes(effort)) effort = ''
  if (model !== (props.session.model || '') || effort !== (props.session.effort || ''))
    emit('choose', { model, effort })
}
function keys(event) {
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    close(true)
  } else if (event.key === 'Tab') close()
  else menuKeys(event)
}
watch(
  () => [props.visible, props.disabled],
  ([visible, disabled]) => (!visible || disabled) && close(),
)
onBeforeUnmount(() => listen(false))
</script>
<template>
  <button
    v-if="supported"
    ref="trigger"
    type="button"
    class="chat-model"
    :disabled="disabled"
    :title="hint || 'Choose the model and effort. The conversation continues with the new choice.'"
    aria-haspopup="menu"
    :aria-expanded="open"
    @click="open ? close() : show()"
    @keydown.up.prevent="show"
  >
    <span class="truncate">{{ label }}</span
    ><Icon name="chevron.down" :size="10" />
  </button>
  <Teleport to=".app-shell"
    ><div
      v-if="open"
      ref="popup"
      class="context-menu chat-model-menu"
      role="menu"
      aria-label="Model and effort"
      :style="position"
      @keydown="keys"
      @pointerdown.stop
    >
      <p v-if="error" class="menu-heading" role="alert">{{ error }}</p>
      <p v-else-if="!options" class="menu-heading">Loading models…</p>
      <template v-else>
        <div role="group" aria-label="Model">
          <span class="menu-heading" aria-hidden="true">Model</span>
          <button role="menuitemradio" :aria-checked="!session.model" @click="choose('', session.effort || '')">
            <span class="truncate">Default</span
            ><Icon v-if="!session.model" class="open-in-check" name="checkmark" :size="12" />
          </button>
          <button
            v-for="model in listed"
            :key="model.id"
            role="menuitemradio"
            :aria-checked="session.model === model.id"
            :title="model.id"
            @click="choose(model.id, session.effort || '')"
          >
            <span class="truncate">{{ model.name }}</span
            ><Icon v-if="session.model === model.id" class="open-in-check" name="checkmark" :size="12" />
          </button>
        </div>
        <template v-if="efforts.length">
          <hr />
          <div role="group" aria-label="Effort">
            <span class="menu-heading" aria-hidden="true">Effort</span>
            <button role="menuitemradio" :aria-checked="!session.effort" @click="choose(session.model || '', '')">
              <span class="truncate">Default</span
              ><Icon v-if="!session.effort" class="open-in-check" name="checkmark" :size="12" />
            </button>
            <button
              v-for="effort in efforts"
              :key="effort"
              role="menuitemradio"
              :aria-checked="session.effort === effort"
              @click="choose(session.model || '', effort)"
            >
              <span class="truncate">{{ effortLabel(effort) }}</span
              ><Icon v-if="session.effort === effort" class="open-in-check" name="checkmark" :size="12" />
            </button>
          </div>
        </template>
      </template></div
  ></Teleport>
</template>
