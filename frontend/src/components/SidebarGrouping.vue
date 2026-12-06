<script setup>
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import { sidebarGroupingOptions } from '../shared/sessionGroups'
import Icon from './Icon.vue'

// value is the grouping shown (none, status, pr or project); choosing one emits its id.
const props = defineProps({ value: String, arcMode: Boolean })
const emit = defineEmits(['change'])
const trigger = ref(null),
  popup = ref(null),
  open = ref(false),
  position = ref({})
const options = computed(() => sidebarGroupingOptions(props.arcMode))
const label = computed(() => 'Group Sessions By ' + (options.value.find((o) => o.id === props.value)?.name || 'None'))

function place() {
  if (!popup.value || !trigger.value) return
  const r = trigger.value.getBoundingClientRect(),
    width = popup.value.offsetWidth,
    height = popup.value.offsetHeight
  position.value = {
    left: Math.max(8, Math.min(r.left, innerWidth - width - 8)) + 'px',
    top: Math.max(8, r.bottom + 6 + height > innerHeight ? r.top - height - 6 : r.bottom + 6) + 'px',
  }
}
function outside(event) {
  if (!popup.value?.contains(event.target) && !trigger.value?.contains(event.target)) close()
}
function listen(on) {
  const method = on ? 'addEventListener' : 'removeEventListener'
  document[method]('pointerdown', outside)
  window[method]('scroll', place, true)
  window[method]('resize', place)
}
async function toggle() {
  if (open.value) return close()
  open.value = true
  listen(true)
  await nextTick()
  place()
  popup.value?.querySelector('[aria-checked="true"]')?.focus()
}
function close(restoreFocus = false) {
  if (!open.value) return
  open.value = false
  listen(false)
  if (restoreFocus) trigger.value?.focus()
}
function choose(id) {
  if (id !== props.value) emit('change', id)
}
// Arrow keys move through the choices and pick the focused one, like a native radio group.
function step(event, delta) {
  const ids = options.value.map((o) => o.id)
  const id = ids[(ids.indexOf(props.value) + delta + ids.length) % ids.length]
  choose(id)
  nextTick(() => popup.value?.querySelector(`[data-group="${id}"]`)?.focus())
  event.preventDefault()
}
onBeforeUnmount(() => listen(false))
</script>
<template>
  <button
    ref="trigger"
    class="icon-button sidebar-grouping-button"
    :class="{ active: open }"
    :aria-label="label"
    :title="label"
    aria-haspopup="dialog"
    :aria-expanded="open"
    @pointerdown.stop
    @click.stop="toggle"
  >
    <Icon name="slider.horizontal.3" :size="14" />
  </button>
  <Teleport defer to=".app-shell"
    ><section
      v-if="open"
      ref="popup"
      class="sidebar-grouping-popover"
      :style="position"
      role="dialog"
      aria-label="Group Sessions"
      @keydown.esc.stop.prevent="close(true)"
    >
      <h2 id="sidebar-grouping-title">Group by</h2>
      <div
        class="sidebar-grouping-choices"
        role="radiogroup"
        aria-labelledby="sidebar-grouping-title"
        @keydown.right="step($event, 1)"
        @keydown.down="step($event, 1)"
        @keydown.left="step($event, -1)"
        @keydown.up="step($event, -1)"
      >
        <button
          v-for="option in options"
          :key="option.id"
          role="radio"
          :data-group="option.id"
          :aria-checked="option.id === value"
          :tabindex="option.id === value ? 0 : -1"
          @click="choose(option.id)"
        >
          {{ option.name }}
        </button>
      </div>
    </section></Teleport
  >
</template>
<style scoped>
.sidebar-grouping-button.active {
  opacity: 1;
  color: var(--text);
  background: color-mix(in srgb, var(--text) 9%, transparent);
}
.sidebar-grouping-popover {
  position: fixed;
  z-index: 30;
  padding: 12px;
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--rule);
  border-radius: 9px;
  box-shadow: 0 8px 20px rgb(0 0 0 / 0.2);
}
h2 {
  margin: 0 0 8px;
  color: var(--muted);
  font-size: 12px;
  font-weight: 500;
}
.sidebar-grouping-choices {
  display: flex;
  overflow: hidden;
  border: 1px solid var(--rule);
  border-radius: 8px;
}
.sidebar-grouping-choices button {
  min-width: 64px;
  padding: 6px 12px;
  border: 0;
  border-radius: 0;
  background: transparent;
  color: var(--text);
  font: inherit;
  font-size: 12px;
  font-weight: 500;
}
.sidebar-grouping-choices button + button {
  border-left: 1px solid var(--rule);
}
.sidebar-grouping-choices button:hover {
  background: color-mix(in srgb, var(--text) 6%, transparent);
}
.sidebar-grouping-choices button[aria-checked='true'] {
  background: var(--selection);
  font-weight: 600;
}
.sidebar-grouping-choices button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
</style>
