<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { call } from '../shared/api'
import { mac } from '../shared/platform'
import {
  changedSlide,
  clampDeckRail,
  clampDeckSplit,
  deckSlides,
  maxDeckRail,
  maxDeckSplit,
  minDeckRail,
  minDeckSplit,
  slideComment,
  slideScale,
} from '../shared/deck.js'
import { sidebarDragLayout } from '../shared/sidebarDrag'
import ExportButton from './ExportButton.vue'
import Icon from './Icon.vue'
import SlideProperties from './SlideProperties.vue'
import SlideStage from './SlideStage.vue'
// split is the terminal's share of the row; the deck takes the rest.
const props = defineProps({ session: Object, visible: Boolean, split: Number, railWidth: Number, railHidden: Boolean })
const emit = defineEmits(['resize', 'resized', 'error', 'comment'])
const slides = ref([]),
  selected = ref(0),
  error = ref(''),
  loaded = ref(false),
  stage = ref(null),
  scale = ref(0.25),
  root = ref(null),
  rail = ref(null),
  // The slide the agent changed last, pulsing right after the change.
  pulse = ref(''),
  // Maximized, the deck fills the row and the conversation beside it is hidden.
  maximized = ref(false),
  // The Properties panel floats on the right of the stage with the selected element's style.
  propertiesOpen = ref(false)
const current = computed(() => slides.value[Math.min(selected.value, slides.value.length - 1)])
// DECK.md asks the agent to create a slide's file empty before writing it, so it shows as a placeholder.
const writing = (slide) => !slide.message && !slide.content.trim()
// SlideStage edits the stage's slide in place and hands back each new source to save.
const slideStage = ref(null)
// A comment names the slide and the element, and goes to the session's prompt unsent.
function comment(slide, { selector, text, note }) {
  emit('comment', slideComment({ path: slide.path, selector, text, note }))
}
async function saveEdit(slide, content) {
  try {
    // Show the edit right away, and keep an earlier read of the folder from undoing it.
    request++
    slides.value = slides.value.map((s) => (s === slide ? { ...slide, content } : s))
    try {
      await call('WriteDeckSlide', props.session.id, slide.name, content)
    } catch (e) {
      slides.value = slides.value.map((s) => (s.path === slide.path ? slide : s))
      throw e
    }
  } catch (e) {
    emit('error', String(e))
  }
}
// Exports have one page or slide per written slide; the save dialog comes from the app.
// PowerPoint slides are pictures of the HTML slides.
const formats = [
  { id: 'pdf', label: 'PDF', icon: 'doc.text', method: 'ExportDeckPDF', detail: 'One page per slide, text stays text' },
  { id: 'pptx', label: 'PowerPoint', icon: 'presentation', method: 'ExportDeckPPTX', detail: 'One picture per slide' },
]
const stageTop = 44
const exporting = ref(''),
  saved = ref(null),
  exportError = ref(''),
  failedFormat = ref(null)
async function download(format) {
  if (exporting.value) return
  exporting.value = format.label
  saved.value = null
  exportError.value = ''
  failedFormat.value = null
  try {
    const path = await call(format.method, props.session.id)
    if (path) saved.value = { path, name: path.split(/[\\/]/).pop(), format: format.label }
  } catch (e) {
    exportError.value = String(e)
    failedFormat.value = format
  } finally {
    exporting.value = ''
  }
}
async function openExport(reveal) {
  try {
    await call('OpenExportedFile', saved.value.path, reveal)
  } catch (e) {
    emit('error', String(e))
  }
}
function dismissExport() {
  saved.value = null
  exportError.value = ''
  failedFormat.value = null
}
let request = 0,
  timer,
  observer
// Agents write slides during a turn, so the deck reads its folder while it is on screen.
async function refresh() {
  const id = ++request
  try {
    const folder = await call('SessionFiles', props.session.id, props.session.deck)
    const files = deckSlides(folder.entries)
    const next = await Promise.all(
      files.map(async (file) => {
        const result = await call('SessionFiles', props.session.id, file.path)
        return { ...file, content: result.message ? '' : result.content, message: result.message }
      }),
    )
    if (id !== request) return
    // Unchanged slides keep their objects so their frames do not reload.
    const previous = new Map(slides.value.map((slide) => [slide.path, slide]))
    const changed = changedSlide(slides.value, next)
    slides.value = next.map((slide) => {
      const old = previous.get(slide.path)
      return old && old.content === slide.content && old.message === slide.message ? old : slide
    })
    error.value = ''
    // Follow the agent: show the slide it just wrote.
    if (changed >= 0) {
      const path = next[changed].path
      selected.value = changed
      // Clearing first restarts the animation when the same slide changes again.
      pulse.value = ''
      requestAnimationFrame(() => (pulse.value = path))
      nextTick(() => rail.value?.children[changed]?.scrollIntoView({ block: 'nearest' }))
    }
  } catch (e) {
    if (id === request) error.value = String(e)
  } finally {
    if (id === request) loaded.value = true
  }
}
function schedule() {
  clearTimeout(timer)
  if (props.visible) timer = setTimeout(() => refresh().finally(schedule), 1000)
}
watch(
  () => [props.session.id, props.visible],
  ([, visible]) => {
    if (visible) refresh().finally(schedule)
    else clearTimeout(timer)
  },
  { immediate: true },
)
watch(stage, (element) => {
  observer?.disconnect()
  if (!element) return
  // The stage's top padding keeps the slide clear of the floating actions.
  observer = new ResizeObserver(() => (scale.value = slideScale(element.clientWidth, element.clientHeight - stageTop)))
  observer.observe(element)
})
function step(event, delta) {
  if (!slides.value.length) return
  event.preventDefault()
  selected.value = Math.max(0, Math.min(slides.value.length - 1, selected.value + delta))
  // In the rail, focus follows the slide so the arrows keep working from the new thumbnail.
  if (rail.value?.contains(event.target))
    nextTick(() => {
      const thumbnail = rail.value?.children[selected.value]?.querySelector('button')
      thumbnail?.focus()
      thumbnail?.scrollIntoView({ block: 'nearest' })
    })
}
// WebKit does not focus buttons on click, so a thumbnail takes focus itself for the arrow keys.
function choose(event, index) {
  if (ignoreClick) return
  selected.value = index
  event.currentTarget.focus()
}
// Thumbnails reorder by dragging them, or with Option-Up and Option-Down. The slides' files are
// renamed so their names sort in the new order.
const slideDrag = ref(null)
let slidePointer = null,
  ignoreClick = false
function beginSlideDrag(event, index) {
  ignoreClick = false
  if (event.button !== 0 || slidePointer) return
  slidePointer = {
    from: index,
    pointer: event.pointerId,
    element: event.currentTarget,
    startY: event.clientY,
    rows: [...rail.value.children].map((item) => {
      const rect = item.getBoundingClientRect()
      return { top: rect.top, bottom: rect.bottom }
    }),
  }
  event.currentTarget.setPointerCapture(event.pointerId)
}
function moveSlideDrag(event) {
  const d = slidePointer
  if (!d || event.pointerId !== d.pointer) return
  const delta = event.clientY - d.startY
  if (!slideDrag.value && Math.abs(delta) < 5) return
  ignoreClick = true
  slideDrag.value = { from: d.from, ...sidebarDragLayout(d.rows, d.from, delta) }
}
function finishSlideDrag(event) {
  const d = slidePointer
  if (!d || event.pointerId !== d.pointer) return
  const index = slideDrag.value?.index
  cancelSlideDrag()
  if (index !== undefined && index !== d.from) moveSlide(d.from, index)
}
function cancelSlideDrag() {
  const d = slidePointer
  slidePointer = null
  slideDrag.value = null
  if (d?.element.hasPointerCapture(d.pointer)) d.element.releasePointerCapture(d.pointer)
}
function slideStyle(index) {
  const d = slideDrag.value
  if (d) return { transform: `translateY(${(d.from === index ? d.y : d.offsets[index]) || 0}px)` }
}
async function moveSlide(from, to) {
  if (to < 0 || to >= slides.value.length || from === to) return
  const order = [...slides.value]
  order.splice(to, 0, ...order.splice(from, 1))
  // Keep an earlier read of the folder from showing the old order.
  request++
  try {
    const names = await call(
      'ReorderDeck',
      props.session.id,
      order.map((slide) => slide.name),
    )
    slides.value = order.map((slide, i) => ({ ...slide, name: names[i], path: props.session.deck + '/' + names[i] }))
    selected.value = to
    nextTick(() => rail.value?.children[to]?.querySelector('button')?.focus())
  } catch (e) {
    emit('error', String(e))
    refresh()
  }
}
// The split divider sets the terminal's share of the row; the rail divider sets the rail's width.
let dragCleanup
function drag(event, kind) {
  const row = root.value.parentElement.getBoundingClientRect(),
    start = event.clientX,
    width = props.railWidth
  const move = (e) =>
    emit(
      'resize',
      kind === 'split'
        ? { deckSplit: clampDeckSplit((e.clientX - row.left) / row.width) }
        : { deckRailWidth: clampDeckRail(width + e.clientX - start) },
    )
  const stop = () => {
    removeEventListener('pointermove', move)
    removeEventListener('pointerup', stop)
    dragCleanup = null
    emit('resized')
  }
  addEventListener('pointermove', move)
  addEventListener('pointerup', stop)
  dragCleanup = stop
}
function resizeKeys(event, kind) {
  const split = kind === 'split',
    step = split ? (event.shiftKey ? 0.08 : 0.02) : event.shiftKey ? 64 : 16,
    value = split ? props.split : props.railWidth
  const next = {
    ArrowLeft: value - step,
    ArrowRight: value + step,
    Home: split ? minDeckSplit : minDeckRail,
    End: split ? maxDeckSplit : maxDeckRail,
  }[event.key]
  if (next === undefined) return
  event.preventDefault()
  emit('resize', split ? { deckSplit: clampDeckSplit(next) } : { deckRailWidth: clampDeckRail(next) })
  emit('resized')
}
// Present shows the written slides one at a time over the whole window, full screen, without editing.
const presenting = ref(false),
  presentIndex = ref(0),
  presentScale = ref(0.25),
  presenter = ref(null),
  presentButton = ref(null)
const shown = computed(() => slides.value.filter((slide) => !writing(slide) && !slide.message))
const presented = computed(() => shown.value[Math.min(presentIndex.value, shown.value.length - 1)])
let madeFullscreen = false
const fitPresentation = () => (presentScale.value = slideScale(innerWidth, innerHeight, 0))
async function present() {
  if (!shown.value.length) return
  slideStage.value?.deselect()
  presentIndex.value = Math.max(0, shown.value.indexOf(current.value))
  fitPresentation()
  presenting.value = true
  addEventListener('resize', fitPresentation)
  nextTick(() => presenter.value?.focus())
  try {
    madeFullscreen = !!window.runtime && !(await window.runtime.WindowIsFullscreen())
    if (madeFullscreen) window.runtime.WindowFullscreen()
  } catch {
    madeFullscreen = false
  }
}
function stopPresenting() {
  if (!presenting.value) return
  presenting.value = false
  removeEventListener('resize', fitPresentation)
  if (madeFullscreen) window.runtime?.WindowUnfullscreen()
  madeFullscreen = false
  // Come back to the slide the presentation ended on.
  const index = slides.value.indexOf(presented.value)
  if (index >= 0) selected.value = index
  nextTick(() => presentButton.value?.focus())
}
function advance(delta) {
  presentIndex.value = Math.max(0, Math.min(shown.value.length - 1, presentIndex.value + delta))
}
function presentKeys(event) {
  const delta = {
    ArrowRight: 1,
    ArrowDown: 1,
    PageDown: 1,
    ' ': 1,
    Enter: 1,
    ArrowLeft: -1,
    ArrowUp: -1,
    PageUp: -1,
    Backspace: -1,
  }[event.key]
  if (event.key === 'Escape') stopPresenting()
  else if (event.key === 'Home') presentIndex.value = 0
  else if (event.key === 'End') presentIndex.value = shown.value.length - 1
  else if (delta) advance(event.shiftKey && event.key === ' ' ? -1 : delta)
  else return
  // The app's own shortcuts, like Escape, must not act while presenting.
  event.preventDefault()
  event.stopPropagation()
}
watch(
  () => [props.visible, shown.value.length],
  ([visible, count]) => (!visible || !count) && stopPresenting(),
)
function toggleRail() {
  emit('resize', { deckRailHidden: !props.railHidden })
  emit('resized')
}
onBeforeUnmount(() => {
  stopPresenting()
  request++
  clearTimeout(timer)
  observer?.disconnect()
  dragCleanup?.()
})
</script>
<template>
  <section
    ref="root"
    class="deck-view"
    :class="{ maximized }"
    aria-label="Slides"
    :style="{ flexBasis: maximized ? '100%' : (1 - split) * 100 + '%' }"
  >
    <div
      v-if="!maximized"
      class="diff-resizer"
      role="separator"
      tabindex="0"
      aria-label="Resize conversation and slides"
      aria-orientation="vertical"
      :aria-valuenow="Math.round(split * 100)"
      :aria-valuemin="minDeckSplit * 100"
      :aria-valuemax="maxDeckSplit * 100"
      @pointerdown.prevent="drag($event, 'split')"
      @keydown="resizeKeys($event, 'split')"
    />
    <!-- The actions float over the stage; the slide list has its own count and toggle. -->
    <div class="float-actions">
      <button
        ref="presentButton"
        class="standard-button deck-download"
        :disabled="!shown.length"
        title="Present the deck full screen. Use the arrow keys to move between slides and Esc to stop."
        @click="present"
      >
        <Icon name="play.fill" :size="12" />Present
      </button>
      <ExportButton
        :formats="formats"
        :visible="visible"
        :busy="exporting"
        :disabled="!slides.some((slide) => !writing(slide) && !slide.message)"
        title="Export the deck as a PDF or PowerPoint file"
        @choose="download"
      />
      <button
        class="icon-button float-button"
        :class="{ active: propertiesOpen }"
        aria-label="Properties"
        :aria-pressed="propertiesOpen"
        title="Show the selected element's properties"
        @click="propertiesOpen = !propertiesOpen"
      >
        <Icon name="slider.horizontal.3" :size="14" />
      </button>
      <button
        class="icon-button float-button"
        :aria-label="maximized ? 'Restore Slides' : 'Maximize Slides'"
        :aria-pressed="maximized"
        :title="maximized ? 'Restore slides and show the conversation' : 'Maximize slides and hide the conversation'"
        @click="maximized = !maximized"
      >
        <Icon
          :name="maximized ? 'arrow.down.right.and.arrow.up.left' : 'arrow.up.left.and.arrow.down.right'"
          :size="14"
        />
      </button>
    </div>
    <div v-if="saved || exportError" class="deck-export-notice">
      <div class="deck-export-result" :role="exportError ? 'alert' : 'status'">
        <Icon :name="exportError ? 'exclamationmark.triangle' : 'checkmark.circle'" :size="18" />
        <div class="deck-export-copy">
          <strong>{{ exportError ? 'Export failed' : saved.format + ' exported' }}</strong>
          <span class="muted caption" :title="saved?.path">{{ exportError || saved.name }}</span>
        </div>
      </div>
      <button class="icon-button" aria-label="Dismiss export notification" @click="dismissExport">
        <Icon name="xmark" :size="12" />
      </button>
      <div class="deck-export-actions">
        <button v-if="exportError" class="standard-button" @click="download(failedFormat)">Try Again</button>
        <template v-else>
          <button class="standard-button" @click="openExport(false)">Open</button>
          <button class="standard-button" @click="openExport(true)">
            {{ mac ? 'Show in Finder' : 'Open Folder' }}
          </button>
        </template>
      </div>
    </div>
    <div v-if="error" class="diff-empty" role="alert">
      <p>{{ error }}</p>
      <button class="standard-button" @click="refresh">Try Again</button>
    </div>
    <div v-else-if="!loaded" class="diff-empty"><span class="spinner" /></div>
    <div v-else-if="!slides.length" class="diff-empty">
      <Icon name="presentation" :size="28" />
      <p>Slides appear here as the agent writes them to {{ session.deck }}.</p>
    </div>
    <div v-else class="deck-body">
      <aside
        v-if="!railHidden"
        class="float-rail deck-rail"
        :style="{ flexBasis: railWidth + 'px' }"
        aria-label="Slides"
      >
        <header class="float-rail-header">
          <span class="muted caption">{{ slides.length }} {{ slides.length === 1 ? 'slide' : 'slides' }}</span>
          <button
            class="icon-button float-button"
            aria-label="Hide Slide List"
            title="Hide the slide list"
            @click="toggleRail"
          >
            <Icon name="sidebar.left" :size="14" />
          </button>
        </header>
        <ol
          ref="rail"
          class="deck-thumbnails"
          :style="{ '--thumbnail-scale': (railWidth - 64) / 1920 }"
          :class="{ sorting: slideDrag }"
          aria-label="Slide list"
          @keydown.up.exact="step($event, -1)"
          @keydown.down.exact="step($event, 1)"
        >
          <li
            v-for="(slide, index) in slides"
            :key="slide.path"
            :class="{ dragging: slideDrag?.from === index }"
            :style="slideStyle(index)"
          >
            <button
              class="deck-thumbnail"
              :class="{
                selected: current === slide,
                pulsing: pulse === slide.path,
                'deck-placeholder': writing(slide),
              }"
              :aria-current="current === slide ? 'true' : undefined"
              :aria-label="`Slide ${index + 1}: ${slide.name}${writing(slide) ? ', being written' : ''}`"
              :title="slide.name"
              :tabindex="current === slide ? 0 : -1"
              @click="choose($event, index)"
              @pointerdown="beginSlideDrag($event, index)"
              @pointermove="moveSlideDrag"
              @pointerup="finishSlideDrag"
              @pointercancel="cancelSlideDrag"
              @lostpointercapture="cancelSlideDrag"
              @keydown.alt.up.prevent="moveSlide(index, index - 1)"
              @keydown.alt.down.prevent="moveSlide(index, index + 1)"
            >
              <span class="deck-number caption">{{ index + 1 }}</span>
              <span class="deck-frame deck-frame-small">
                <iframe
                  v-if="!writing(slide)"
                  :srcdoc="slide.content"
                  sandbox=""
                  tabindex="-1"
                  aria-hidden="true"
                  loading="lazy"
                />
              </span>
            </button>
          </li>
        </ol>
      </aside>
      <button
        v-else
        class="icon-button float-button float-rail-show"
        aria-label="Show Slide List"
        title="Show the slide list"
        @click="toggleRail"
      >
        <Icon name="sidebar.left" :size="14" />
      </button>
      <div
        v-if="!railHidden"
        class="deck-rail-resizer"
        role="separator"
        tabindex="0"
        aria-label="Resize slide list"
        aria-orientation="vertical"
        :aria-valuenow="railWidth"
        :aria-valuemin="minDeckRail"
        :aria-valuemax="maxDeckRail"
        @pointerdown.prevent="drag($event, 'rail')"
        @keydown="resizeKeys($event, 'rail')"
      />
      <div
        ref="stage"
        class="deck-stage"
        tabindex="0"
        :aria-label="`Slide ${selected + 1} of ${slides.length}`"
        @keydown.left="step($event, -1)"
        @keydown.right="step($event, 1)"
        @pointerdown="$event.target.closest('.slide-stage') || slideStage?.deselect()"
      >
        <p v-if="current.message" class="diff-placeholder muted" role="status">{{ current.message }}</p>
        <span v-else-if="writing(current)" class="deck-placeholder">
          <span class="deck-frame" :style="{ '--slide-scale': scale }" role="status">
            <span class="diff-empty">Writing slide {{ selected + 1 }}…</span>
          </span>
        </span>
        <SlideStage
          v-else
          ref="slideStage"
          :slide="current"
          :scale="scale"
          @save="saveEdit(current, $event)"
          @error="emit('error', $event)"
          @comment="comment(current, $event)"
        />
      </div>
      <SlideProperties v-if="propertiesOpen" :editor="slideStage" @close="propertiesOpen = false" />
    </div>
    <Teleport v-if="presenting" to="body">
      <div
        ref="presenter"
        class="deck-presenter"
        role="dialog"
        aria-modal="true"
        :aria-label="'Presenting ' + session.name"
        tabindex="-1"
        @keydown="presentKeys"
        @click="advance(1)"
        @contextmenu.prevent="advance(-1)"
      >
        <span class="deck-frame deck-presented" :style="{ '--slide-scale': presentScale }">
          <iframe
            :key="presented.path"
            :srcdoc="presented.content"
            sandbox=""
            tabindex="-1"
            :title="`Slide ${presentIndex + 1}`"
          />
        </span>
        <span class="deck-presenter-count caption" role="status">{{ presentIndex + 1 }} / {{ shown.length }}</span>
        <button
          class="deck-presenter-close"
          aria-label="Stop Presenting"
          title="Stop Presenting (Esc)"
          @click.stop="stopPresenting"
        >
          <Icon name="xmark" :size="14" />
        </button>
      </div>
    </Teleport>
  </section>
</template>
