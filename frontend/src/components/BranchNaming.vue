<script setup>
import { computed, ref, watch } from 'vue'
import { call } from '../shared/api'
import { branchFormats, branchFormatName, branchNamingUses } from '../shared/branchNaming'
import Icon from './Icon.vue'
// Edits a branch naming format: the global one, or with inherited set a workspace's override,
// where null means it uses the inherited format.
const props = defineProps({
  naming: Object,
  inherited: Object,
  id: { type: String, default: 'branch-naming' },
})
const emit = defineEmits(['change'])
const workspace = computed(() => !!props.inherited)
const draft = ref({})
const inheriting = computed(() => workspace.value && draft.value.format === 'inherit')
function reset() {
  draft.value =
    workspace.value && !props.naming ? { ...props.inherited, format: 'inherit' } : { format: '', ...props.naming }
}
watch(() => [props.naming, props.inherited], reset, { immediate: true, deep: true })
// What the preview and the saved value are: the draft, or the inherited format.
const shown = computed(() => {
  if (inheriting.value) return { ...props.inherited }
  const { format, template, username, type } = draft.value
  return { format: format || '', template: format === 'custom' ? template || '' : '', username, type }
})
const uses = (variable) => branchNamingUses(shown.value, variable)
const preview = ref({ examples: [] })
let request = 0
async function load() {
  const token = ++request
  try {
    const result = await call('PreviewBranchNaming', shown.value)
    if (token === request) preview.value = result
    return result
  } catch (e) {
    if (token === request) preview.value = { error: String(e), examples: [] }
    return { error: String(e) }
  }
}
watch(shown, load, { immediate: true, deep: true })
// Each change saves once it is valid; an invalid draft stays here with its error.
async function commit() {
  if (inheriting.value) return emit('change', null)
  if (draft.value.format === 'custom' && !draft.value.template) draft.value.template = '{username}/{identifier}-{title}'
  if (!(await load()).error) emit('change', shown.value)
}
</script>
<template>
  <section class="settings-group branch-naming" :aria-labelledby="id + '-heading'">
    <h3 :id="id + '-heading'" class="settings-group-title">Branch Naming</h3>
    <div class="settings-card">
      <div class="setting-row">
        <div>
          <label :for="id">Format</label>
          <p :id="id + '-description'" class="muted caption">
            Names the branch of each new session worktree. Its folder in the worktrees folder takes the same name, with
            <code>/</code> as <code>-</code>. Existing sessions, branches and folders keep their names.
          </p>
        </div>
        <div class="theme-select general-select">
          <select :id="id" v-model="draft.format" :aria-describedby="id + '-description'" @change="commit">
            <option v-if="workspace" value="inherit">Use Default ({{ branchFormatName(inherited.format) }})</option>
            <option v-for="format in branchFormats" :key="format.id" :value="format.id">
              {{ format.name }}
            </option></select
          ><Icon name="chevron.up.chevron.down" :size="10" />
        </div>
      </div>
      <template v-if="!inheriting">
        <div v-if="draft.format === 'custom'" class="setting-row branch-naming-field">
          <div>
            <label :for="id + '-template'">Custom Format</label>
            <p :id="id + '-template-description'" class="muted caption">
              Use <code>{username}</code>, <code>{identifier}</code>, <code>{title}</code> and <code>{type}</code>, with
              letters, digits, <code>.</code>, <code>_</code>, <code>-</code> and <code>/</code> between them.
            </p>
          </div>
          <input
            :id="id + '-template'"
            v-model="draft.template"
            maxlength="100"
            spellcheck="false"
            autocapitalize="off"
            autocorrect="off"
            autocomplete="off"
            placeholder="{username}/{identifier}-{title}"
            :aria-describedby="id + '-template-description'"
            :aria-invalid="!!preview.error"
            @change="commit"
            @keydown.enter.prevent="$event.target.blur()"
          />
        </div>
        <div v-if="uses('username')" class="setting-row branch-naming-field">
          <div>
            <label :for="id + '-username'">Username</label>
            <p :id="id + '-username-description'" class="muted caption">
              Fills <code>{username}</code>, such as <code>leo</code>. Orchestra never reads it from your computer, Git,
              GitHub, Linear or Jira.
            </p>
          </div>
          <input
            :id="id + '-username'"
            v-model="draft.username"
            maxlength="100"
            spellcheck="false"
            autocapitalize="off"
            autocorrect="off"
            autocomplete="off"
            :aria-describedby="id + '-username-description'"
            @change="commit"
            @keydown.enter.prevent="$event.target.blur()"
          />
        </div>
        <div v-if="uses('type')" class="setting-row branch-naming-field">
          <div>
            <label :for="id + '-type'">Type</label>
            <p :id="id + '-type-description'" class="muted caption">
              Fills <code>{type}</code>, such as <code>feat</code> or <code>fix</code>. Orchestra never infers it from
              an item; edit the branch name when you start a session to use another.
            </p>
          </div>
          <input
            :id="id + '-type'"
            v-model="draft.type"
            maxlength="100"
            spellcheck="false"
            autocapitalize="off"
            autocorrect="off"
            autocomplete="off"
            :aria-describedby="id + '-type-description'"
            @change="commit"
            @keydown.enter.prevent="$event.target.blur()"
          />
        </div>
      </template>
      <div class="branch-naming-preview" aria-live="polite">
        <p v-if="preview.error" class="error" role="alert">{{ preview.error }}</p>
        <template v-else>
          <p class="muted caption">
            Work items fill <code>{identifier}</code> with a GitHub number or a Linear or Jira key, and
            <code>{title}</code> with their title; other sessions use the session name as the title. When a value is
            missing, Orchestra uses <code>orchestra/&lt;session name&gt;</code>. Names that exist get <code>-2</code>,
            <code>-3</code> and so on.
          </p>
          <dl>
            <div v-for="example in preview.examples" :key="example.label">
              <dt class="muted caption">{{ example.label }}</dt>
              <dd>
                <span class="branch-naming-value"
                  ><Icon name="arrow.triangle.branch" :size="12" /><span class="visually-hidden">Branch</span
                  ><code>{{ example.branch }}</code></span
                ><span class="branch-naming-value"
                  ><Icon name="folder" :size="12" /><span class="visually-hidden">Worktree folder</span
                  ><code>{{ example.folder }}</code></span
                ><small v-if="example.fallback" class="muted caption">{{ example.fallback }}</small>
              </dd>
            </div>
          </dl>
        </template>
      </div>
    </div>
  </section>
</template>
