<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { call, preview } from '../shared/api'
import { browserLabel, covered, frameOf, noticeText, overlaySelector, sameFrame } from '../shared/browser.js'
import { mac, shortcutLabel } from '../shared/platform'
import Icon from './Icon.vue'
// `live` is the native view's latest state; `hidden` hides the page while the app covers it.
const props = defineProps({ browser: Object, live: Object, hidden: Boolean, supported: Boolean })
const emit = defineEmits(['dismiss', 'external'])
const address = ref(''),
  editing = ref(false),
  inputError = ref(''),
  field = ref(null),
  frame = ref(null)
const live = computed(() => props.live || {})
// A failed load shows the address that failed, which Try Again loads.
const url = computed(() => live.value.error?.url || live.value.url || props.browser.url || '')
const label = computed(() => browserLabel(props.browser, props.live))
const empty = computed(() => !url.value)
const failed = computed(() => Boolean(live.value.error))
// The native page draws above the app, so it is shown only when nothing else should be visible.
const showsPage = computed(() => props.supported && !props.hidden && !empty.value && !failed.value)
watch(
  url,
  (value) => {
    if (!editing.value) address.value = value
  },
  { immediate: true },
)
async function navigate(target = address.value) {
  inputError.value = ''
  try {
    const loaded = await call('BrowserNavigate', props.browser.id, target)
    address.value = loaded
    editing.value = false
    emit('dismiss', props.browser.id)
    field.value?.blur()
    await nextTick()
    call('BrowserFocus', props.browser.id)
  } catch (e) {
    inputError.value = String(e).replace(/^Error: /, '')
  }
}
function retry() {
  navigate(url.value)
}
function reset() {
  editing.value = false
  inputError.value = ''
  address.value = url.value
  field.value?.blur()
}
const run = (method) => call(method, props.browser.id)
function focusAddress() {
  field.value?.focus()
  field.value?.select()
}
// ⌘L focuses the address and ⌘R reloads while focus is in the app; the page handles its own keys.
function keys(event) {
  if (!(mac ? event.metaKey : event.ctrlKey) || event.altKey || event.shiftKey) return
  if (event.code === 'KeyL') {
    event.preventDefault()
    focusAddress()
  } else if (event.code === 'KeyR' && !empty.value) {
    event.preventDefault()
    run('BrowserReload')
  }
}
defineExpose({ focusAddress })

// The native view follows the reserved rectangle and hides under overlays. WebKit pauses animation
// frames in occluded windows, so layout changes and a timer also place it.
let raf = 0,
  timer = 0,
  shown = null,
  observer
function loop() {
  raf = requestAnimationFrame(loop)
  place()
}
function place() {
  if (preview || !frame.value) return
  const rect = frame.value.getBoundingClientRect()
  const visible =
    showsPage.value && rect.width > 0 && rect.height > 0 && !covered(rect, document.querySelectorAll(overlaySelector))
  if (!visible) {
    if (shown) call('BrowserHide', props.browser.id)
    shown = null
    return
  }
  const next = frameOf(rect)
  if (sameFrame(shown, next)) return
  shown = next
  call('BrowserShow', props.browser.id, next.x, next.y, next.width, next.height).catch(() => (shown = null))
}
watch(showsPage, () => nextTick(place))
onMounted(() => {
  addEventListener('keydown', keys)
  addEventListener('resize', place)
  observer = new ResizeObserver(place)
  observer.observe(frame.value)
  timer = setInterval(place, 250)
  loop()
  if (empty.value) nextTick(focusAddress)
})
onBeforeUnmount(() => {
  removeEventListener('keydown', keys)
  removeEventListener('resize', place)
  observer?.disconnect()
  clearInterval(timer)
  cancelAnimationFrame(raf)
  if (!preview) call('BrowserHide', props.browser.id)
})
</script>
<template>
  <section class="browser-view" :aria-label="'Browser: ' + label">
    <form class="browser-toolbar" @submit.prevent="navigate()">
      <button
        type="button"
        class="icon-button"
        aria-label="Back"
        title="Back"
        :disabled="!live.canGoBack"
        @click="run('BrowserBack')"
      >
        <Icon name="chevron.left" :size="14" /></button
      ><button
        type="button"
        class="icon-button"
        aria-label="Forward"
        title="Forward"
        :disabled="!live.canGoForward"
        @click="run('BrowserForward')"
      >
        <Icon name="chevron.right" :size="14" /></button
      ><button
        v-if="live.loading"
        type="button"
        class="icon-button"
        aria-label="Stop Loading"
        title="Stop Loading"
        @click="run('BrowserStop')"
      >
        <Icon name="xmark" :size="12" /></button
      ><button
        v-else
        type="button"
        class="icon-button"
        aria-label="Reload"
        :title="'Reload (' + shortcutLabel('⌘R') + ')'"
        :disabled="empty"
        @click="failed ? retry() : run('BrowserReload')"
      >
        <Icon name="arrow.clockwise" :size="13" />
      </button>
      <div class="browser-address" :class="{ invalid: inputError }">
        <input
          ref="field"
          v-model="address"
          type="text"
          inputmode="url"
          autocapitalize="off"
          autocomplete="off"
          autocorrect="off"
          spellcheck="false"
          placeholder="Enter a web address or local HTML path"
          :aria-label="'Address (' + shortcutLabel('⌘L') + ')'"
          :aria-invalid="Boolean(inputError)"
          :aria-describedby="inputError ? 'browser-address-error-' + browser.id : undefined"
          :title="url"
          @focus="editing = true"
          @blur="editing = false"
          @keydown.esc.prevent="reset"
        />
        <span
          v-if="live.loading"
          class="browser-progress"
          role="progressbar"
          aria-label="Loading"
          :aria-valuenow="Math.round((live.progress || 0) * 100)"
          aria-valuemin="0"
          aria-valuemax="100"
          :style="{ width: Math.max(8, (live.progress || 0) * 100) + '%' }"
        />
      </div>
      <button
        v-if="supported && !preview"
        type="button"
        class="icon-button"
        aria-label="Toggle Developer Tools"
        title="Toggle Developer Tools"
        :disabled="!showsPage"
        @click="run('BrowserToggleDevTools')"
      >
        <Icon name="terminal" :size="14" />
      </button>
      <button
        type="button"
        class="icon-button"
        aria-label="Open in External Browser"
        title="Open in External Browser"
        :disabled="empty"
        @click="emit('external', url)"
      >
        <Icon name="arrow.up.right.square" :size="14" />
      </button>
    </form>
    <p v-if="inputError" :id="'browser-address-error-' + browser.id" class="browser-notice error" role="alert">
      {{ inputError }}
    </p>
    <div v-else-if="live.notice" class="browser-notice" role="status">
      <span class="truncate">{{ noticeText(live.notice) }} {{ live.notice.url }}</span>
      <button class="standard-button" @click="emit('external', live.notice.url)">Open Externally</button>
      <button class="icon-button" aria-label="Dismiss" title="Dismiss" @click="emit('dismiss', browser.id)">
        <Icon name="xmark" :size="10" />
      </button>
    </div>
    <div ref="frame" class="browser-frame" :class="{ live: showsPage }">
      <div v-if="!supported" class="empty-state">
        <Icon name="globe" :size="48" />
        <h2>Browser Unavailable</h2>
        <p>{{ preview ? 'The visual preview cannot show web pages.' : 'This platform cannot embed web pages.' }}</p>
        <button v-if="!empty" class="standard-button" @click="emit('external', url)">Open in External Browser</button>
      </div>
      <div v-else-if="failed" class="empty-state" role="alert">
        <Icon name="exclamationmark.triangle" :size="40" />
        <h2>Can’t Open This Page</h2>
        <p>{{ live.error.message }}</p>
        <p class="muted caption truncate browser-failed-url" :title="live.error.url">{{ live.error.url }}</p>
        <div class="browser-actions">
          <button class="standard-button" data-default-action @click="retry">Try Again</button>
          <button class="standard-button" @click="emit('external', live.error.url || url)">
            Open in External Browser
          </button>
        </div>
      </div>
      <div v-else-if="empty" class="empty-state">
        <Icon name="globe" :size="48" />
        <h2>New Browser</h2>
        <p>Enter the address of a local development server or a website.</p>
      </div>
    </div>
  </section>
</template>
