<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { call } from '../shared/api'
import {
  changedRange,
  clampDocSplit,
  docPrintHTML,
  docBlocks,
  docMarkdown,
  maxDocSplit,
  minDocSplit,
} from '../shared/doc.js'
import ExportButton from './ExportButton.vue'
import Icon from './Icon.vue'
// split is the terminal's share of the row; the document takes the rest. agent names the
// session's agent on the block it wrote last.
const props = defineProps({ session: Object, visible: Boolean, split: Number, agent: String })
const emit = defineEmits(['resize', 'resized', 'error'])
const editor = ref(null),
  root = ref(null),
  error = ref(''),
  message = ref(''),
  loaded = ref(false),
  blocks = ref([]),
  scroller = ref(null),
  // The block index of the heading the reader is in, marked in the outline.
  currentHeading = ref(-1),
  // Maximized, the document fills the row and the conversation beside it is hidden.
  maximized = ref(false),
  // Saving, Saved or empty, for the header's status.
  status = ref(''),
  blockStyle = ref('p')
// source is the file as last read or saved; edits are saved against it so an agent's change
// made meanwhile is never overwritten.
let source = null,
  original = new Map(),
  dirty = false,
  saving = null,
  saveTimer,
  pollTimer,
  request = 0
const outline = computed(() =>
  blocks.value.map((block, index) => ({ ...block.heading, index })).filter((heading) => heading.depth),
)

// The caret as its block and the text before it there, so it survives the blocks being rebuilt.
function caret() {
  const selection = getSelection()
  if (!selection.rangeCount || !editor.value.contains(selection.anchorNode)) return null
  const range = selection.getRangeAt(0)
  const block = [...editor.value.children].findIndex((child) => child.contains(range.startContainer))
  if (block < 0) return null
  const before = document.createRange()
  before.selectNodeContents(editor.value.children[block])
  before.setEnd(range.startContainer, range.startOffset)
  return { block, offset: before.toString().length }
}
function restoreCaret(position) {
  const block = position && editor.value.children[Math.min(position.block, editor.value.children.length - 1)]
  if (!block) return
  const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT)
  let offset = position.offset,
    node
  while ((node = walker.nextNode())) {
    if (offset <= node.length) break
    offset -= node.length
  }
  const range = document.createRange()
  if (node) range.setStart(node, offset)
  else range.selectNodeContents(block)
  range.collapse(true)
  getSelection().removeAllRanges()
  getSelection().addRange(range)
}

// Each block gets its own wrapper, remembered with the HTML it was rendered with, so saving
// keeps the Markdown of every block the user did not touch.
function render(next) {
  finishStream()
  const position = document.activeElement === editor.value ? caret() : null
  original = new Map()
  editor.value.replaceChildren(
    ...next.map((block) => {
      const element = document.createElement('div')
      element.className = 'doc-block'
      element.innerHTML = block.html
      for (const mark of element.querySelectorAll('.task-mark')) {
        mark.removeAttribute('aria-disabled')
        mark.setAttribute('contenteditable', 'false')
      }
      original.set(element, { raw: block.raw, html: element.innerHTML })
      return element
    }),
  )
  if (position) restoreCaret(position)
}

// Agents write during a turn, so the document is read again while it is on screen.
async function refresh() {
  const id = ++request
  try {
    const file = await call('SessionFiles', props.session.id, props.session.doc)
    if (id !== request) return
    error.value = ''
    message.value = file.message
    // Unsaved edits win until they are saved; a save against an older file is refused.
    if (file.message || file.content === source || dirty || saving) return
    const next = docBlocks(file.content)
    const changed = source === null ? null : changedRange(blocks.value, next)
    source = file.content
    blocks.value = next
    await nextTick()
    render(next)
    if (changed) streamBlocks(changed.start, changed.end)
  } catch (e) {
    if (id === request) error.value = String(e)
  } finally {
    if (id === request) loaded.value = true
  }
}
// Follow the agent: the blocks it wrote appear as if typed, with its name on the block being
// written, and keep in view. The text is restored exactly, so saving sees untouched blocks.
let stream = null
function markWriting(block) {
  stream.marked?.classList.remove('doc-agent')
  stream.marked?.removeAttribute('data-agent')
  stream.marked = block
  block.classList.remove('doc-pending')
  block.classList.add('doc-agent')
  block.setAttribute('data-agent', props.agent)
  if (document.activeElement !== editor.value) block.scrollIntoView({ block: 'nearest' })
}
function streamBlocks(start, end) {
  const queue = [...editor.value.children].slice(start, end).map((block) => {
    const nodes = []
    const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT)
    for (let node; (node = walker.nextNode());) nodes.push({ node, text: node.data })
    return { block, nodes }
  })
  if (!queue.length) return
  if (matchMedia('(prefers-reduced-motion: reduce)').matches) {
    if (document.activeElement !== editor.value) queue[0].block.scrollIntoView({ block: 'nearest' })
    return
  }
  const total = queue.reduce((sum, item) => sum + item.nodes.reduce((n, { text }) => n + text.length, 0), 0)
  // Long writes still finish within a few seconds.
  const rate = Math.max(600, total / 2.5)
  for (const item of queue) {
    item.block.classList.add('doc-pending')
    for (const entry of item.nodes) entry.node.data = ''
  }
  stream = { queue, frame: 0, marked: null }
  let block = 0,
    node = 0,
    last = performance.now()
  const tick = (now) => {
    let budget = Math.max(1, Math.round(((now - last) * rate) / 1000))
    last = now
    while (budget > 0 && block < queue.length) {
      const item = queue[block]
      if (stream.marked !== item.block) markWriting(item.block)
      const entry = item.nodes[node]
      if (!entry) {
        block++
        node = 0
        continue
      }
      const shown = Math.min(entry.text.length, entry.node.data.length + budget)
      budget -= shown - entry.node.data.length
      entry.node.data = entry.text.slice(0, shown)
      if (shown === entry.text.length) node++
    }
    if (block >= queue.length) finishStream()
    else stream.frame = requestAnimationFrame(tick)
  }
  stream.frame = requestAnimationFrame(tick)
}
// Showing everything at once, also before the user edits, so an edit never meets partial text.
function finishStream() {
  if (!stream) return
  cancelAnimationFrame(stream.frame)
  for (const item of stream.queue) {
    item.block.classList.remove('doc-pending')
    for (const entry of item.nodes) entry.node.data = entry.text
  }
  stream.marked?.classList.remove('doc-agent')
  stream.marked?.removeAttribute('data-agent')
  stream = null
}
function schedule() {
  clearTimeout(pollTimer)
  if (props.visible) pollTimer = setTimeout(() => refresh().finally(schedule), 1000)
}
watch(
  () => [props.session.id, props.visible],
  ([, visible]) => {
    if (visible) refresh().finally(schedule)
    else {
      clearTimeout(pollTimer)
      save()
    }
  },
  { immediate: true },
)

function edited() {
  dirty = true
  status.value = ''
  for (const element of editor.value.querySelectorAll('.doc-agent')) element.classList.remove('doc-agent')
  clearTimeout(saveTimer)
  saveTimer = setTimeout(save, 600)
}
// The download copies the file after saving any edit still waiting, through the app's save dialog.
const exporting = ref(false)
const formats = [
  { id: 'md', label: 'Markdown', icon: 'doc.text', detail: 'The document file as it is saved' },
  { id: 'pdf', label: 'PDF', icon: 'note.text', detail: 'Printed on A4 pages' },
]
async function download(format) {
  exporting.value = true
  try {
    await save()
    const path =
      format.id === 'pdf'
        ? await call('ExportDocPDF', props.session.id, docPrintHTML(props.session.name, blocks.value))
        : await call('ExportDoc', props.session.id)
    if (path) status.value = 'Saved ' + path.split('/').pop()
  } catch (e) {
    emit('error', String(e))
  } finally {
    exporting.value = false
  }
}
async function save() {
  finishStream()
  clearTimeout(saveTimer)
  if (!dirty || saving || !editor.value) return saving
  dirty = false
  const content = docMarkdown(editor.value, original, blocks.value.definitions)
  if (content === source) return
  status.value = 'Saving…'
  saving = call('WriteDoc', props.session.id, content, source)
    .then(() => {
      // The page stays as edited; the blocks follow the file so the outline updates and the
      // agent's next change is found against the user's version.
      source = content
      blocks.value = docBlocks(content)
      status.value = 'Saved'
    })
    .catch((e) => {
      // The file changed under the edit: show what is there now.
      emit('error', String(e))
      status.value = ''
      source = null
    })
    .finally(() => {
      saving = null
      if (dirty) save()
      else if (source === null) refresh()
    })
  return saving
}

// Pasted text arrives as plain text, so another app's markup never reaches the document.
function paste(event) {
  event.preventDefault()
  document.execCommand('insertText', false, event.clipboardData.getData('text/plain'))
}
function toggleTask(event) {
  const mark = event.target.closest('.task-mark')
  if (!mark) return
  event.preventDefault()
  mark.setAttribute('aria-checked', String(mark.getAttribute('aria-checked') !== 'true'))
  edited()
}

// Toolbar actions edit the selection in place; the buttons keep focus in the editor.
const currentElement = () => {
  const node = getSelection().anchorNode
  return editor.value?.contains(node) ? (node.nodeType === 1 ? node : node.parentElement) : null
}
function format(command, value) {
  editor.value.focus()
  document.execCommand(command, false, value)
  edited()
  updateStyle()
}
function setStyle(tag) {
  editor.value.focus()
  restoreCaret(styleCaret)
  format('formatBlock', `<${tag}>`)
}
function inlineCode() {
  const text = getSelection().toString()
  if (!text) return
  const code = document.createElement('code')
  code.textContent = text
  format('insertHTML', code.outerHTML)
}
function checklist() {
  if (!currentElement()?.closest('ul')) format('insertUnorderedList')
  const list = currentElement()?.closest('ul')
  if (!list) return
  for (const item of list.children) {
    if (item.tagName !== 'LI' || item.querySelector(':scope > .task-mark')) continue
    const mark = document.createElement('span')
    mark.className = 'task-mark'
    mark.setAttribute('role', 'checkbox')
    mark.setAttribute('aria-checked', 'false')
    mark.setAttribute('contenteditable', 'false')
    item.prepend(mark, ' ')
  }
  edited()
}
let styleCaret = null
function updateStyle() {
  const block = currentElement()?.closest('h1, h2, h3, h4, h5, h6, blockquote, p, li')
  blockStyle.value = block && /^H[1-3]$/.test(block.tagName) ? block.tagName.toLowerCase() : 'p'
  styleCaret = caret()
}
function shortcut(event) {
  if (!(event.metaKey || event.ctrlKey) || event.altKey) return
  const command = { b: 'bold', i: 'italic' }[event.key.toLowerCase()]
  if (!command || event.shiftKey) return
  event.preventDefault()
  format(command)
}
function jump(index) {
  editor.value.children[index]?.scrollIntoView({ block: 'start', behavior: 'smooth' })
}
// The current heading is the last one above the top of the view, or the first heading.
function trackHeading() {
  const top = (scroller.value?.getBoundingClientRect().top || 0) + 48
  let current = outline.value[0]?.index ?? -1
  for (const heading of outline.value) {
    const block = editor.value?.children[heading.index]
    if (!block || block.getBoundingClientRect().top > top) break
    current = heading.index
  }
  currentHeading.value = current
}
watch(outline, () => nextTick(trackHeading))

// The divider sets the terminal's share of the row.
let dragCleanup
function drag() {
  const row = root.value.parentElement.getBoundingClientRect()
  const move = (e) => emit('resize', { docSplit: clampDocSplit((e.clientX - row.left) / row.width) })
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
function resizeKeys(event) {
  const step = event.shiftKey ? 0.08 : 0.02
  const next = {
    ArrowLeft: props.split - step,
    ArrowRight: props.split + step,
    Home: minDocSplit,
    End: maxDocSplit,
  }[event.key]
  if (next === undefined) return
  event.preventDefault()
  emit('resize', { docSplit: clampDocSplit(next) })
  emit('resized')
}
onBeforeUnmount(() => {
  finishStream()
  save()
  request++
  clearTimeout(pollTimer)
  dragCleanup?.()
})
</script>
<template>
  <section
    ref="root"
    class="doc-view"
    :class="{ maximized }"
    aria-label="Document"
    :style="{ flexBasis: maximized ? '100%' : (1 - split) * 100 + '%' }"
  >
    <div
      v-if="!maximized"
      class="diff-resizer"
      role="separator"
      tabindex="0"
      aria-label="Resize conversation and document"
      aria-orientation="vertical"
      :aria-valuenow="Math.round(split * 100)"
      :aria-valuemin="minDocSplit * 100"
      :aria-valuemax="maxDocSplit * 100"
      @pointerdown.prevent="drag"
      @keydown="resizeKeys"
    />
    <!-- The actions float over the document; the outline has its own toggle. -->
    <div class="float-actions doc-actions">
      <button
        class="icon-button float-button view-maximize"
        :aria-label="maximized ? 'Restore Document' : 'Maximize Document'"
        :aria-pressed="maximized"
        :title="
          maximized
            ? 'Restore the document and show the conversation'
            : 'Maximize the document and hide the conversation'
        "
        @click="maximized = !maximized"
      >
        <Icon
          :name="maximized ? 'arrow.down.right.and.arrow.up.left' : 'arrow.up.left.and.arrow.down.right'"
          :size="14"
        />
      </button>
      <span class="muted caption truncate" role="status">{{ status }}</span>
      <ExportButton
        :formats="formats"
        :visible="visible"
        :disabled="exporting || Boolean(error || message)"
        title="Export the document as a Markdown file or a PDF"
        @choose="download"
      />
    </div>
    <div v-if="error" class="diff-empty" role="alert">
      <p>{{ error }}</p>
      <button class="standard-button" @click="refresh">Try Again</button>
    </div>
    <div v-else-if="message" class="diff-empty" role="status">
      <p>{{ message }}</p>
    </div>
    <div v-show="!error && !message" class="doc-body">
      <!-- A mark per heading along the left edge; pointing at the marks or focusing the outline
           opens the headings beside them. -->
      <nav v-if="outline.length" class="doc-outline" aria-label="Outline">
        <div class="doc-outline-marks" aria-hidden="true">
          <span
            v-for="heading in outline"
            :key="heading.index"
            :class="['depth-' + Math.min(heading.depth, 3), { current: heading.index === currentHeading }]"
          />
        </div>
        <div class="doc-outline-menu">
          <button
            v-for="heading in outline"
            :key="heading.index"
            class="truncate"
            :class="{ current: heading.index === currentHeading }"
            :aria-current="heading.index === currentHeading ? 'location' : undefined"
            :style="{ paddingLeft: 8 + (Math.min(heading.depth, 3) - 1) * 10 + 'px' }"
            :title="heading.text"
            @click="jump(heading.index)"
          >
            {{ heading.text }}
          </button>
        </div>
      </nav>
      <div ref="scroller" class="doc-scroll" :class="{ 'has-outline': outline.length }" @scroll="trackHeading">
        <span v-if="!loaded" class="spinner" />
        <div
          ref="editor"
          class="markdown doc-editor"
          contenteditable="true"
          role="textbox"
          aria-multiline="true"
          :aria-label="session.name"
          spellcheck="true"
          @beforeinput="finishStream"
          @pointerdown="finishStream"
          @input="edited"
          @blur="save"
          @paste="paste"
          @mousedown="toggleTask"
          @keydown="shortcut"
          @keyup="updateStyle"
          @mouseup="updateStyle"
        />
      </div>
      <div class="doc-toolbar" role="toolbar" aria-label="Formatting">
        <div class="theme-select general-select doc-style">
          <select
            aria-label="Text style"
            :value="blockStyle"
            @mousedown="updateStyle"
            @change="setStyle($event.target.value)"
          >
            <option value="p">Text</option>
            <option value="h1">Heading 1</option>
            <option value="h2">Heading 2</option>
            <option value="h3">Heading 3</option></select
          ><Icon name="chevron.up.chevron.down" :size="10" />
        </div>
        <button class="icon-button" aria-label="Bold" title="Bold (⌘B)" @mousedown.prevent @click="format('bold')">
          <Icon name="bold" :size="14" /></button
        ><button
          class="icon-button"
          aria-label="Italic"
          title="Italic (⌘I)"
          @mousedown.prevent
          @click="format('italic')"
        >
          <Icon name="italic" :size="14" /></button
        ><button class="icon-button" aria-label="Code" title="Code" @mousedown.prevent @click="inlineCode">
          <Icon name="chevron.left.forwardslash.chevron.right" :size="14" /></button
        ><span class="doc-toolbar-rule" /><button
          class="icon-button"
          aria-label="Bulleted List"
          title="Bulleted List"
          @mousedown.prevent
          @click="format('insertUnorderedList')"
        >
          <Icon name="list.bullet" :size="14" /></button
        ><button
          class="icon-button"
          aria-label="Numbered List"
          title="Numbered List"
          @mousedown.prevent
          @click="format('insertOrderedList')"
        >
          <Icon name="list.number" :size="14" /></button
        ><button class="icon-button" aria-label="Checklist" title="Checklist" @mousedown.prevent @click="checklist">
          <Icon name="checklist" :size="14" /></button
        ><button
          class="icon-button"
          aria-label="Quote"
          title="Quote"
          @mousedown.prevent
          @click="format('formatBlock', '<blockquote>')"
        >
          <Icon name="text.quote" :size="14" />
        </button>
      </div>
    </div>
  </section>
</template>
