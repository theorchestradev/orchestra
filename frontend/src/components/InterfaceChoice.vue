<script setup>
defineProps({ label: String, modelValue: String, disabled: Boolean })
const emit = defineEmits(['update:modelValue'])
const choices = [
  ['cli', 'CLI'],
  ['chat', 'Chat'],
]
</script>

<template>
  <div class="mode-switch interface-choice" role="group" :aria-label="label">
    <button
      v-for="[value, text] in choices"
      :key="value"
      type="button"
      :disabled="disabled"
      :aria-pressed="modelValue === value"
      :class="{ selected: modelValue === value }"
      @click="modelValue !== value && emit('update:modelValue', value)"
    >
      {{ text }}
    </button>
  </div>
</template>
