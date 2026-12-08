<script setup>
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import {
  applySlideEdit,
  fontLabel,
  hexColor,
  slideFonts,
  slideHeight,
  slidePath,
  slideSelector,
  slideText,
  slideTranslation,
  slideWidth,
} from '../shared/deck.js'
import Icon from './Icon.vue'
// The selected slide, editable in place: text outlines on hover, a click selects it and shows the
// formatting toolbar, and a double-click edits its text. Enter or clicking elsewhere keeps the
// text, Shift-Enter adds a line and Escape restores it. Delete removes the selection and Command-Z
// undoes the editor's changes. Each change is saved as the slide's source.
const props = defineProps({ slide: Object, scale: Number })
const emit = defineEmits(['save', 'error', 'comment'])
const frame = ref(null),
  hovered = shallowRef(null),
  selection = shallowRef(null),
  editing = ref(false),
  // Bumped when the slide's layout may have moved, so outlines and the toolbar follow it.
  layout = ref(0)
// The frame keeps showing what it has while the editor saves its own changes, so a selection
// survives each save. Changes from the agent reload it.
const frameContent = ref(props.slide.content)
let source = props.slide.content,
  // Earlier sources of this slide, for Undo. Changes from the agent start a new history.
  history = []
watch(
  () => props.slide,
  (slide, previous) => {
    if (slide.path === previous?.path && slide.content === source) return
    source = slide.content
    history = []
    frameContent.value = slide.content
    clear()
  },
)
function commit(content) {
  history.push(source)
  source = content
  emit('save', content)
}
function undo() {
  if (!history.length) return
  finishEditing(true)
  source = history.pop()
  frameContent.value = source
  clear()
  emit('save', source)
}
// Delete hides the selected element but keeps its box, so nothing else on the slide moves.
function removeSelection() {
  if (!selection.value?.el.isConnected) return
  setStyle('visibility', 'hidden')
  select(null)
}
function clear() {
  hovered.value = selection.value = null
  editing.value = false
  closeComment()
}
const doc = () => frame.value?.contentDocument
function box(el) {
  layout.value
  if (!el?.isConnected) return null
  const r = el.getBoundingClientRect(),
    s = props.scale
  return { left: r.left * s, top: r.top * s, width: r.width * s, height: r.height * s }
}
// Outlines sit a few pixels outside the element, as in slide editors.
const outlineStyle = (b) => ({
  left: b.left - 4 + 'px',
  top: b.top - 4 + 'px',
  width: b.width + 8 + 'px',
  height: b.height + 8 + 'px',
})
const hoverBox = computed(() => (hovered.value && hovered.value !== selection.value?.el ? box(hovered.value) : null))
const selectionBox = computed(() => box(selection.value?.el))
// The toolbar sits above the selection, or below it when there is no room.
const toolbarStyle = computed(() => {
  const b = selectionBox.value
  if (!b) return null
  const width = slideWidth * props.scale,
    above = b.top - 48 >= -16
  return {
    left: Math.max(170, Math.min(width - 170, b.left + b.width / 2)) + 'px',
    top: (above ? b.top - 48 : b.top + b.height + 12) + 'px',
  }
})
const style = computed(() => {
  layout.value
  const el = selection.value?.el
  if (!el?.isConnected) return null
  const computed = el.ownerDocument.defaultView.getComputedStyle(el),
    size = parseFloat(computed.fontSize),
    [x, y] = slideTranslation(el)
  return {
    tag: el.localName,
    font: fontLabel(computed.fontFamily),
    color: hexColor(computed.color),
    bold: Number(computed.fontWeight) >= 600,
    weight: String(Math.round(Number(computed.fontWeight) / 100) * 100),
    italic: computed.fontStyle === 'italic',
    size: Math.round(size),
    lineHeight:
      computed.lineHeight === 'normal' ? '' : Math.round((parseFloat(computed.lineHeight) / size) * 100) / 100,
    letterSpacing: computed.letterSpacing === 'normal' ? 0 : Math.round(parseFloat(computed.letterSpacing) * 10) / 10,
    align: { start: 'left', end: 'right' }[computed.textAlign] || computed.textAlign,
    // A transparent background has no color of its own to show.
    background: /^rgba\(.*,\s*0\)$|^transparent$/.test(computed.backgroundColor)
      ? ''
      : hexColor(computed.backgroundColor),
    opacity: Math.round(parseFloat(computed.opacity) * 100),
    radius: Math.round(parseFloat(computed.borderTopLeftRadius) || 0),
    padding: Math.round(parseFloat(computed.paddingTop) || 0),
    width: Math.round(parseFloat(computed.width) || 0),
    x: Math.round(x),
    y: Math.round(y),
    // Only plain text can be edited as text; markup inside is edited on the slide.
    text: el.children.length ? null : el.textContent,
  }
})
const fonts = computed(() =>
  style.value && !slideFonts.some(([label]) => label === style.value.font)
    ? [[style.value.font, ''], ...slideFonts]
    : slideFonts,
)
function select(el) {
  if (selection.value?.el === el) return
  finishEditing(true)
  closeComment()
  hovered.value = null
  selection.value?.el.removeAttribute('data-orchestra-selected')
  el?.setAttribute('data-orchestra-selected', '')
  selection.value = el ? { el, html: el.innerHTML, style: el.getAttribute('style') || '' } : null
}
function startEditing() {
  const el = selection.value.el
  selection.value = { ...selection.value, before: el.innerHTML }
  editing.value = true
  el.contentEditable = 'true'
  el.focus()
}
function finishEditing(keep) {
  const sel = selection.value
  if (!editing.value || !sel) return
  editing.value = false
  sel.el.removeAttribute('contenteditable')
  if (!keep) sel.el.innerHTML = sel.before
  save()
}
// Saves the selected element's text and inline style when either changed.
function save() {
  const sel = selection.value
  if (!sel?.el.isConnected) return
  const html = sel.el.innerHTML,
    inline = sel.el.getAttribute('style') || ''
  if (html === sel.html && inline === sel.style) return
  try {
    const content = applySlideEdit(source, { path: slidePath(doc(), sel.el), before: sel.html, html, style: inline })
    selection.value = { ...sel, html, style: inline }
    commit(content)
  } catch (e) {
    emit('error', String(e))
  }
  layout.value++
}
function move(el, x, y) {
  el.style.translate = x || y ? `${Math.round(x)}px ${Math.round(y)}px` : ''
  layout.value++
}
// Dragging a handle sets the selection's width in its inline style; its height follows the text,
// as in slide editors. The west handles also move it, so the east edge stays where it is.
function resize(event, corner) {
  const el = selection.value?.el
  if (!el || event.button !== 0) return
  finishEditing(true)
  const computed = el.ownerDocument.defaultView.getComputedStyle(el),
    handle = event.currentTarget,
    start = { x: event.clientX },
    width = parseFloat(computed.width),
    [x, y] = slideTranslation(el)
  // Inline text has no box to size.
  if (computed.display === 'inline') el.style.display = 'inline-block'
  handle.setPointerCapture(event.pointerId)
  const resizing = (e) => {
    const dx = (e.clientX - start.x) / props.scale,
      west = corner.includes('w'),
      w = Math.round(Math.max(20, width + (west ? -dx : dx)))
    el.style.width = w + 'px'
    move(el, west ? x + width - w : x, y)
  }
  const stop = () => {
    handle.removeEventListener('pointermove', resizing)
    handle.removeEventListener('pointerup', stop)
    handle.removeEventListener('pointercancel', stop)
    save()
  }
  handle.addEventListener('pointermove', resizing)
  handle.addEventListener('pointerup', stop)
  handle.addEventListener('pointercancel', stop)
}
function setStyle(property, value, keep = true) {
  const el = selection.value?.el
  if (!el) return
  finishEditing(true)
  el.style[property] = value
  layout.value++
  if (keep) save()
}
function setText(text) {
  const el = selection.value?.el
  if (!el || el.textContent === text) return
  finishEditing(true)
  el.textContent = text
  save()
}
function moveTo(x, y) {
  const el = selection.value?.el
  if (!el) return
  finishEditing(true)
  move(el, x, y)
  save()
}
// A comment asks the agent to change the selection; it goes to the session's prompt unsent.
const commenting = ref(false),
  note = ref(''),
  noteField = ref(null)
const commentStyle = computed(() => {
  const b = selectionBox.value
  if (!b) return null
  const width = slideWidth * props.scale,
    above = b.top - 140 >= -16
  return {
    left: Math.max(170, Math.min(width - 170, b.left + b.width / 2)) + 'px',
    top: (above ? b.top - 12 : b.top + b.height + 12) + 'px',
    transform: above ? 'translate(-50%, -100%)' : 'translateX(-50%)',
  }
})
function openComment() {
  if (!selection.value) return
  finishEditing(true)
  commenting.value = true
  nextTick(() => noteField.value?.focus())
}
function closeComment() {
  commenting.value = false
  note.value = ''
}
function sendComment() {
  const el = selection.value?.el
  if (!el?.isConnected || !note.value.trim()) return
  emit('comment', { selector: slideSelector(el), text: el.textContent, note: note.value })
  closeComment()
}
function commentKeys(event) {
  if (event.key === 'Escape') {
    event.stopPropagation()
    closeComment()
    frame.value?.focus()
  } else if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault()
    sendComment()
  }
}
const alignments = ['left', 'center', 'right']
function nextAlignment() {
  const index = alignments.indexOf(style.value.align)
  setStyle('textAlign', alignments[(index + 1) % alignments.length])
}
function attach() {
  const d = doc()
  clear()
  if (!d?.body) return
  d.addEventListener('mouseover', (event) => {
    if (!editing.value) hovered.value = slideText(d, event.target)
  })
  d.documentElement.addEventListener('mouseleave', () => (hovered.value = null))
  // Selected text moves with the selection's cursor; the slide's own styles cannot reach it.
  const cursor = d.createElement('style')
  cursor.textContent = '[data-orchestra-selected]:not([contenteditable]) { cursor: move; }'
  d.head.append(cursor)
  // Pressing on text selects it, and dragging it moves it with translate in its inline style.
  let drag = null
  d.addEventListener('pointerdown', (event) => {
    const el = slideText(d, event.target)
    if (event.button !== 0 || (editing.value && el === selection.value?.el)) return
    select(el)
    if (el)
      drag = {
        el,
        pointer: event.pointerId,
        x: event.clientX,
        y: event.clientY,
        from: slideTranslation(el),
        moved: false,
      }
  })
  d.addEventListener('pointermove', (event) => {
    if (drag?.pointer !== event.pointerId) return
    const dx = event.clientX - drag.x,
      dy = event.clientY - drag.y
    if (!drag.moved && Math.hypot(dx, dy) < 4) return
    if (!drag.moved) {
      drag.moved = true
      drag.el.setPointerCapture(event.pointerId)
      hovered.value = null
    }
    d.getSelection()?.removeAllRanges()
    move(drag.el, drag.from[0] + dx, drag.from[1] + dy)
  })
  const drop = (event) => {
    if (drag?.pointer !== event.pointerId) return
    if (drag.moved) save()
    drag = null
  }
  d.addEventListener('pointerup', drop)
  d.addEventListener('pointercancel', drop)
  d.addEventListener('dblclick', (event) => {
    const el = slideText(d, event.target)
    if (!el) return
    select(el)
    if (!editing.value) startEditing()
  })
  d.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
      event.preventDefault()
      if (editing.value) finishEditing(false)
      else select(null)
    } else if (editing.value && event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault()
      finishEditing(true)
    } else if (!editing.value && (event.metaKey || event.ctrlKey) && event.key === 'z' && !event.shiftKey) {
      event.preventDefault()
      undo()
    } else if (!editing.value && selection.value && (event.key === 'Delete' || event.key === 'Backspace')) {
      event.preventDefault()
      removeSelection()
    } else if (!editing.value && selection.value && event.key.startsWith('Arrow')) {
      // Arrow keys nudge the selection by a pixel, or ten with Shift.
      event.preventDefault()
      const step = event.shiftKey ? 10 : 1,
        [x, y] = slideTranslation(selection.value.el)
      move(
        selection.value.el,
        x + ({ ArrowLeft: -step, ArrowRight: step }[event.key] || 0),
        y + ({ ArrowUp: -step, ArrowDown: step }[event.key] || 0),
      )
      save()
    }
  })
  d.addEventListener('input', () => layout.value++)
  // Clicking the toolbar moves focus out of the slide; the text is kept and stays selected.
  d.addEventListener('focusout', () => finishEditing(true))
}
function toolbarKeys(event) {
  if (event.key !== 'Escape') return
  event.stopPropagation()
  select(null)
  frame.value?.focus()
}
watch(
  () => props.scale,
  () => nextTick(() => layout.value++),
)
onBeforeUnmount(() => finishEditing(true))
// The deck's Properties panel reads the selection's style and edits it through these.
defineExpose({ deselect: () => select(null), style, fonts, setStyle, setText, moveTo, openComment })
</script>
<template>
  <div class="slide-stage" :style="{ width: slideWidth * scale + 'px', height: slideHeight * scale + 'px' }">
    <span class="deck-frame" :style="{ '--slide-scale': scale }">
      <!-- Slide markup cannot run scripts: the app's CSP applies to the frame. WebKit only
      delivers the editor's listeners to a frame that allows scripts. -->
      <iframe
        ref="frame"
        :srcdoc="frameContent"
        sandbox="allow-same-origin allow-scripts"
        :title="slide.name"
        @load="attach"
      />
    </span>
    <div v-if="hoverBox" class="slide-outline" :style="outlineStyle(hoverBox)" />
    <div v-if="selectionBox" class="slide-outline selected" :style="outlineStyle(selectionBox)">
      <span
        v-for="corner in ['nw', 'ne', 'sw', 'se']"
        :key="corner"
        class="slide-handle"
        :class="corner"
        @pointerdown.prevent.stop="resize($event, corner)"
      />
    </div>
    <form
      v-if="commenting && commentStyle"
      class="slide-comment"
      :style="commentStyle"
      aria-label="Comment on this element"
      @submit.prevent="sendComment"
      @keydown="commentKeys"
    >
      <textarea
        ref="noteField"
        v-model="note"
        rows="3"
        aria-label="Comment"
        placeholder="What should the agent change here?"
      />
      <div class="slide-comment-actions">
        <button type="button" class="standard-button" @click="closeComment">Cancel</button>
        <button
          type="submit"
          class="standard-button primary"
          :disabled="!note.trim()"
          title="Add this comment to the session's prompt without sending it"
        >
          Add to Prompt
        </button>
      </div>
    </form>
    <div
      v-else-if="style && toolbarStyle"
      class="slide-toolbar"
      role="toolbar"
      aria-label="Text formatting"
      :style="toolbarStyle"
      @keydown="toolbarKeys"
    >
      <div class="theme-select slide-font">
        <select
          :value="style.font"
          aria-label="Font"
          @change="setStyle('fontFamily', slideFonts.find(([label]) => label === $event.target.value)[1])"
        >
          <option v-for="[label, stack] in fonts" :key="label" :value="label" :disabled="!stack">
            {{ label }}
          </option></select
        ><Icon name="chevron.up.chevron.down" :size="10" />
      </div>
      <label class="slide-color" :style="{ background: style.color }" title="Text color"
        ><input
          type="color"
          :value="style.color"
          aria-label="Text color"
          @input="setStyle('color', $event.target.value, false)"
          @change="setStyle('color', $event.target.value)"
      /></label>
      <button
        class="icon-button"
        :class="{ active: style.bold }"
        :aria-pressed="style.bold"
        aria-label="Bold"
        title="Bold"
        @click="setStyle('fontWeight', style.bold ? '400' : '700')"
      >
        <Icon name="bold" :size="14" />
      </button>
      <label class="slide-size" title="Font size in slide pixels"
        ><input
          type="number"
          min="8"
          max="400"
          :value="style.size"
          aria-label="Font size"
          @change="$event.target.value >= 8 && setStyle('fontSize', $event.target.value + 'px')"
        /><span class="muted">px</span></label
      >
      <button
        class="icon-button"
        :aria-label="`Alignment: ${style.align}`"
        :title="`Alignment: ${style.align}`"
        @click="nextAlignment"
      >
        <Icon :name="'text.align' + (alignments.includes(style.align) ? style.align : 'left')" :size="14" />
      </button>
      <button
        class="icon-button"
        aria-label="Comment"
        title="Comment: ask the agent to change this element"
        @click="openComment"
      >
        <Icon name="text.bubble" :size="14" />
      </button>
      <button class="icon-button" aria-label="Delete" title="Delete (⌫)" @click="removeSelection">
        <Icon name="trash" :size="14" />
      </button>
    </div>
  </div>
</template>
