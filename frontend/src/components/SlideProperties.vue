<script setup>
import { computed } from 'vue'
import { slideFonts } from '../shared/deck.js'
import Icon from './Icon.vue'
// The selected slide element's properties, floating beside the stage like the slide list. Each
// field edits the element through the stage's editor, which saves it to the slide's source.
const props = defineProps({ editor: Object })
const emit = defineEmits(['close'])
const style = computed(() => props.editor?.style)
const weights = [
  ['300', 'Light'],
  ['400', 'Regular'],
  ['500', 'Medium'],
  ['600', 'Semibold'],
  ['700', 'Bold'],
  ['800', 'Heavy'],
]
const alignments = ['left', 'center', 'right']
const set = (property, value, keep = true) => props.editor.setStyle(property, value, keep)
// Number fields commit on change, and only when they hold a number.
function number(event, apply) {
  const value = event.target.value.trim()
  if (value !== '' && Number.isFinite(Number(value))) apply(Number(value))
}
function keys(event) {
  if (event.key !== 'Escape') return
  event.stopPropagation()
  emit('close')
}
</script>
<template>
  <aside class="float-rail deck-properties" aria-label="Properties" @keydown="keys">
    <header class="float-rail-header">
      <span class="muted caption"
        >Properties<template v-if="style">
          · <code>{{ style.tag }}</code></template
        ></span
      >
      <span class="deck-properties-actions">
        <button
          v-if="style"
          class="icon-button float-button"
          aria-label="Comment"
          title="Comment: ask the agent to change this element"
          @click="editor.openComment()"
        >
          <Icon name="text.bubble" :size="14" />
        </button>
        <button
          class="icon-button float-button"
          aria-label="Hide Properties"
          title="Hide properties"
          @click="emit('close')"
        >
          <Icon name="sidebar.right" :size="14" />
        </button>
      </span>
    </header>
    <p v-if="!style" class="deck-properties-empty muted caption">
      Select text on the slide to see and edit its properties.
    </p>
    <div v-else class="deck-properties-body">
      <section v-if="style.text !== null">
        <h3 class="caption muted">Text</h3>
        <textarea
          class="deck-property-text"
          rows="3"
          aria-label="Text"
          :value="style.text"
          @change="editor.setText($event.target.value)"
        />
      </section>
      <section>
        <h3 class="caption muted">Typography</h3>
        <label class="deck-property wide"
          ><span>Font</span
          ><span class="theme-select"
            ><select
              :value="style.font"
              @change="set('fontFamily', slideFonts.find(([label]) => label === $event.target.value)[1])"
            >
              <option v-for="[label, stack] in editor.fonts" :key="label" :value="label" :disabled="!stack">
                {{ label }}
              </option></select
            ><Icon name="chevron.up.chevron.down" :size="10" /></span
        ></label>
        <label class="deck-property wide"
          ><span>Weight</span
          ><span class="theme-select"
            ><select :value="style.weight" @change="set('fontWeight', $event.target.value)">
              <option v-if="!weights.some(([w]) => w === style.weight)" :value="style.weight">
                {{ style.weight }}
              </option>
              <option v-for="[value, label] in weights" :key="value" :value="value">{{ label }}</option></select
            ><Icon name="chevron.up.chevron.down" :size="10" /></span
        ></label>
        <div class="deck-property-grid">
          <label class="deck-property"
            ><span>Size</span
            ><input
              type="number"
              min="8"
              max="400"
              :value="style.size"
              @change="number($event, (v) => v >= 8 && set('fontSize', v + 'px'))"
          /></label>
          <label class="deck-property"
            ><span>Line</span
            ><input
              type="number"
              min="0.5"
              max="4"
              step="0.05"
              placeholder="Auto"
              :value="style.lineHeight"
              @change="
                $event.target.value.trim() === ''
                  ? set('lineHeight', '')
                  : number($event, (v) => v > 0 && set('lineHeight', String(v)))
              "
          /></label>
          <label class="deck-property"
            ><span>Spacing</span
            ><input
              type="number"
              step="0.5"
              :value="style.letterSpacing"
              @change="number($event, (v) => set('letterSpacing', v ? v + 'px' : ''))"
          /></label>
          <label class="deck-property"
            ><span>Color</span
            ><span class="slide-color" :style="{ background: style.color }"
              ><input
                type="color"
                :value="style.color"
                aria-label="Text color"
                @input="set('color', $event.target.value, false)"
                @change="set('color', $event.target.value)" /></span
          ></label>
        </div>
        <div class="deck-property-buttons" role="group" aria-label="Text style">
          <button
            class="icon-button"
            :class="{ active: style.bold }"
            :aria-pressed="style.bold"
            aria-label="Bold"
            title="Bold"
            @click="set('fontWeight', style.bold ? '400' : '700')"
          >
            <Icon name="bold" :size="14" />
          </button>
          <button
            class="icon-button"
            :class="{ active: style.italic }"
            :aria-pressed="style.italic"
            aria-label="Italic"
            title="Italic"
            @click="set('fontStyle', style.italic ? '' : 'italic')"
          >
            <Icon name="italic" :size="14" />
          </button>
          <span class="deck-property-divider" />
          <button
            v-for="align in alignments"
            :key="align"
            class="icon-button"
            :class="{ active: style.align === align }"
            :aria-pressed="style.align === align"
            :aria-label="'Align ' + align"
            :title="'Align ' + align"
            @click="set('textAlign', align)"
          >
            <Icon :name="'text.align' + align" :size="14" />
          </button>
        </div>
      </section>
      <section>
        <h3 class="caption muted">Layout</h3>
        <div class="deck-property-grid">
          <label class="deck-property"
            ><span>X</span
            ><input type="number" :value="style.x" @change="number($event, (v) => editor.moveTo(v, style.y))"
          /></label>
          <label class="deck-property"
            ><span>Y</span
            ><input type="number" :value="style.y" @change="number($event, (v) => editor.moveTo(style.x, v))"
          /></label>
          <label class="deck-property"
            ><span>Width</span
            ><input
              type="number"
              min="20"
              :value="style.width"
              @change="number($event, (v) => v >= 20 && set('width', v + 'px'))"
          /></label>
          <label class="deck-property"
            ><span>Padding</span
            ><input
              type="number"
              min="0"
              :value="style.padding"
              @change="number($event, (v) => v >= 0 && set('padding', v ? v + 'px' : ''))"
          /></label>
        </div>
      </section>
      <section>
        <h3 class="caption muted">Appearance</h3>
        <div class="deck-property-grid">
          <label class="deck-property"
            ><span>Opacity</span
            ><input
              type="number"
              min="0"
              max="100"
              step="5"
              :value="style.opacity"
              @change="number($event, (v) => v >= 0 && v <= 100 && set('opacity', v === 100 ? '' : String(v / 100)))"
          /></label>
          <label class="deck-property"
            ><span>Radius</span
            ><input
              type="number"
              min="0"
              :value="style.radius"
              @change="number($event, (v) => v >= 0 && set('borderRadius', v ? v + 'px' : ''))"
          /></label>
          <div class="deck-property">
            <span>Fill</span
            ><span class="deck-property-fill"
              ><label
                class="slide-color"
                :class="{ empty: !style.background }"
                :style="{ background: style.background }"
                ><input
                  type="color"
                  :value="style.background || '#ffffff'"
                  aria-label="Fill color"
                  @input="set('backgroundColor', $event.target.value, false)"
                  @change="set('backgroundColor', $event.target.value)" /></label
              ><button
                v-if="style.background"
                class="icon-button"
                aria-label="Remove Fill"
                title="Remove fill"
                @click="set('backgroundColor', 'transparent')"
              >
                <Icon name="xmark" :size="10" /></button
            ></span>
          </div>
        </div>
      </section>
    </div>
  </aside>
</template>
