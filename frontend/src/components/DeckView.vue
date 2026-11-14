<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { call } from '../shared/api'
import {
  changedSlide,
  clampDeckRail,
  clampDeckSplit,
  deckSlides,
  maxDeckRail,
  maxDeckSplit,
  minDeckRail,
  minDeckSplit,
  slideScale,
} from '../shared/deck.js'
import { sidebarDragLayout } from '../shared/sidebarDrag'
import Icon from './Icon.vue'
import SlideStage from './SlideStage.vue'
// split is the terminal's share of the row; the deck takes the rest.
const props = defineProps({ session: Object, visible: Boolean, split: Number, railWidth: Number })
const emit = defineEmits(['resize', 'resized', 'error'])
const slides = ref([]),
  selected = ref(0),
  error = ref(''),
  loaded = ref(false),
  stage = ref(null),
  scale = ref(0.25),
  root = ref(null),
  rail = ref(null),
  // The slide the agent changed last, highlighted until the next change, and pulsing right after it.
  updated = ref(''),
  pulse = ref('')
const current = computed(() => slides.value[Math.min(selected.value, slides.value.length - 1)])
// DECK.md asks the agent to create a slide's file empty before writing it, so it shows as a placeholder.
const writing = (slide) => !slide.message && !slide.content.trim()
// SlideStage edits the stage's slide in place and hands back each new source to save.
const slideStage = ref(null)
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
// The PDF has one page per written slide; the save dialog comes from the app.
const exporting = ref(false),
  saved = ref('')
async function download() {
  exporting.value = true
  saved.value = ''
  try {
    const path = await call('ExportDeckPDF', props.session.id)
    if (path) saved.value = 'Saved ' + path.split('/').pop()
  } catch (e) {
    emit('error', String(e))
  } finally {
    exporting.value = false
  }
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
      updated.value = path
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
  observer = new ResizeObserver(() => (scale.value = slideScale(element.clientWidth, element.clientHeight)))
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
    updated.value = ''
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
onBeforeUnmount(() => {
  request++
  clearTimeout(timer)
  observer?.disconnect()
  dragCleanup?.()
})
</script>
<template>
  <section ref="root" class="deck-view" aria-label="Slides" :style="{ flexBasis: (1 - split) * 100 + '%' }">
    <div
      class="diff-resizer"
      role="separator"
      tabindex="0"
      aria-label="Resize terminal and slides"
      aria-orientation="vertical"
      :aria-valuenow="Math.round(split * 100)"
      :aria-valuemin="minDeckSplit * 100"
      :aria-valuemax="maxDeckSplit * 100"
      @pointerdown.prevent="drag($event, 'split')"
      @keydown="resizeKeys($event, 'split')"
    />
    <header class="deck-header">
      <Icon name="presentation" :size="14" />
      <h2 class="truncate" :title="session.deck">{{ session.name }}</h2>
      <span class="muted caption">{{ slides.length }} {{ slides.length === 1 ? 'slide' : 'slides' }}</span>
      <span class="spacer" />
      <span class="muted caption truncate" role="status">{{ exporting ? 'Creating PDF…' : saved }}</span>
      <button
        class="standard-button deck-download"
        :disabled="exporting || !slides.some((slide) => !writing(slide) && !slide.message)"
        title="Download the deck as a PDF, one page per slide"
        @click="download"
      >
        <Icon name="arrow.down.circle" :size="13" />Download PDF
      </button>
    </header>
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
      <ol
        ref="rail"
        class="deck-thumbnails"
        :style="{ flexBasis: railWidth + 'px', '--thumbnail-scale': (railWidth - 50) / 1920 }"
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
              updated: updated === slide.path,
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
      <div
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
        />
      </div>
    </div>
  </section>
</template>
