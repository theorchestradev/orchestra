<script setup>
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { menuKeys } from '../shared/menu'
import Icon from './Icon.vue'
// Export with a menu of formats ({ id, label, icon, detail }); the parent saves the chosen one.
const props = defineProps({ formats: Array, disabled: Boolean, visible: Boolean, title: String, busy: String })
const emit = defineEmits(['choose'])
const trigger = ref(null),
  menu = ref(null),
  open = ref(false),
  position = ref({})
function place() {
  if (!menu.value || !trigger.value) return
  const r = trigger.value.getBoundingClientRect(),
    width = menu.value.offsetWidth
  position.value = {
    left: Math.max(8, Math.min(r.right - width, innerWidth - width - 8)) + 'px',
    top: r.bottom + 4 + 'px',
  }
}
function outside(event) {
  if (!menu.value?.contains(event.target) && !trigger.value?.contains(event.target)) close()
}
function listen(on) {
  const method = on ? 'addEventListener' : 'removeEventListener'
  document[method]('pointerdown', outside)
  window[method]('resize', place)
}
async function show() {
  if (open.value || props.disabled || props.busy) return
  open.value = true
  listen(true)
  await nextTick()
  place()
  menu.value?.querySelector('button')?.focus()
}
function close(restoreFocus = false) {
  if (!open.value) return
  open.value = false
  listen(false)
  if (restoreFocus) trigger.value?.focus()
}
function choose(format) {
  close(true)
  emit('choose', format)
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
  () => [props.visible, props.disabled, props.busy],
  ([visible, disabled, busy]) => (!visible || disabled || busy) && close(),
)
onBeforeUnmount(() => listen(false))
</script>
<template>
  <button
    ref="trigger"
    class="standard-button export-button"
    :disabled="disabled || !!busy"
    :aria-busy="!!busy"
    :title="title"
    aria-haspopup="menu"
    :aria-expanded="open"
    @click="open ? close() : show()"
    @keydown.down.prevent="show"
  >
    <span v-if="busy" class="spinner" aria-hidden="true" />
    <Icon v-else name="square.and.arrow.up" :size="13" />
    <span role="status">{{ busy ? 'Exporting ' + busy + '…' : 'Export' }}</span>
    <Icon v-if="!busy" name="chevron.down" :size="10" />
  </button>
  <Teleport to=".app-shell"
    ><div
      v-if="open"
      ref="menu"
      class="context-menu export-menu"
      role="menu"
      aria-label="Export"
      :style="position"
      @keydown="keys"
      @pointerdown.stop
    >
      <button v-for="format in formats" :key="format.id" role="menuitem" @click="choose(format)">
        <Icon :name="format.icon" :size="14" /><span class="export-label"
          ><span>{{ format.label }}</span
          ><span class="muted caption">{{ format.detail }}</span></span
        >
      </button>
    </div></Teleport
  >
</template>
