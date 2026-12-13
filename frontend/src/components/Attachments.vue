<script>
import { reactive } from 'vue'
import { call } from '../shared/api'
import { isImagePath } from '../shared/chat'
// Thumbnails are read once per path; null marks an image that could not be read.
const previews = reactive(new Map())
function preview(path) {
  if (!isImagePath(path) || previews.has(path)) return
  previews.set(path, undefined)
  call('AttachmentPreview', path).then(
    (url) => previews.set(path, url || null),
    () => previews.set(path, null),
  )
}
</script>
<script setup>
import { watchEffect } from 'vue'
import Icon from './Icon.vue'
import { fileName } from '../shared/chat'

const props = defineProps({ paths: Array, removable: Boolean, label: { type: String, default: 'Attached files' } })
const emit = defineEmits(['remove', 'error'])
watchEffect(() => props.paths?.forEach(preview))
async function open(path) {
  try {
    await call('OpenAttachment', path)
  } catch (error) {
    emit('error', String(error?.message || error))
  }
}
</script>
<template>
  <ul v-if="paths?.length" class="attachments" :aria-label="label">
    <li v-for="path in paths" :key="path" :class="{ 'attachment-image': previews.get(path) }" :title="path">
      <button type="button" class="attachment-open" :aria-label="'Open ' + fileName(path)" @click="open(path)">
        <img v-if="previews.get(path)" :src="previews.get(path)" alt="" draggable="false" />
        <template v-else>
          <Icon name="doc.text" :size="12" /><span class="truncate">{{ fileName(path) }}</span>
        </template>
      </button>
      <button
        v-if="removable"
        type="button"
        class="attachment-remove"
        :aria-label="'Remove ' + fileName(path)"
        :title="'Remove ' + fileName(path)"
        @click="emit('remove', path)"
      >
        <Icon name="xmark" :size="10" />
      </button>
    </li>
  </ul>
</template>
