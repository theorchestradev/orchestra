<script setup>
import { computed, ref } from 'vue'
import Modal from './Modal.vue'
import { call } from '../shared/api'

const props = defineProps({ mode: String, workspace: Object, folder: Object, session: Object })
const emit = defineEmits(['state', 'close'])
const name = ref(props.folder?.name || '')
const folderID = ref(props.session?.folderID || '')
const busy = ref(false)
const error = ref('')
const title = computed(
  () =>
    ({ create: 'New Folder', rename: 'Rename Folder', delete: 'Delete Folder', move: 'Move to Folder' })[props.mode],
)
async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const [method, ...args] =
      props.mode === 'create'
        ? ['CreateSessionFolder', props.workspace.id, name.value]
        : props.mode === 'rename'
          ? ['RenameSessionFolder', props.folder.id, name.value]
          : props.mode === 'delete'
            ? ['DeleteSessionFolder', props.folder.id]
            : ['SetSessionFolder', props.session.id, folderID.value]
    emit('state', await call(method, ...args))
    emit('close')
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Modal :label="title" @close="!busy && emit('close')">
    <form class="close-dialog" @submit.prevent="save">
      <h2>{{ mode === 'delete' ? 'Delete ' + folder.name + '?' : title }}</h2>
      <p v-if="mode === 'delete'">
        Sessions in this folder will move back to the workspace. No sessions will be deleted or stopped.
      </p>
      <label v-else-if="mode === 'move'"
        >Folder
        <select v-model="folderID" autofocus>
          <option value="">Outside folders</option>
          <option v-for="item in workspace.folders || []" :key="item.id" :value="item.id">{{ item.name }}</option>
        </select>
      </label>
      <label v-else
        >Folder Name<input v-model="name" autofocus autocomplete="off" @focus="$event.target.select()"
      /></label>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <footer>
        <button type="button" class="standard-button" :disabled="busy" @click="emit('close')">Cancel</button>
        <button
          class="standard-button"
          :class="mode === 'delete' ? 'destructive' : 'primary'"
          data-default-action
          :disabled="busy || (['create', 'rename'].includes(mode) && !name.trim())"
        >
          {{
            mode === 'delete'
              ? 'Delete Folder'
              : mode === 'move'
                ? 'Move Session'
                : mode === 'create'
                  ? 'Create Folder'
                  : 'Save'
          }}
        </button>
      </footer>
    </form>
  </Modal>
</template>
