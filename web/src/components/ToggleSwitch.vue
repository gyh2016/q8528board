<script setup lang="ts">
withDefaults(
  defineProps<{
    modelValue: boolean
    label?: string
    onText?: string
    offText?: string
    disabled?: boolean
    ariaLabel?: string
  }>(),
  {
    label: '',
    onText: '',
    offText: '',
    disabled: false,
    ariaLabel: '',
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
}>()
</script>

<template>
  <button
    type="button"
    role="switch"
    :aria-checked="modelValue"
    :aria-label="ariaLabel || label || '切换开关'"
    :disabled="disabled"
    class="group inline-flex shrink-0 items-center gap-2 rounded-lg px-2 py-1 text-xs font-medium transition hover:bg-slate-100 focus:outline-none focus-visible:ring-2 focus-visible:ring-sky-500 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-slate-800/80"
    @click="emit('update:modelValue', !modelValue)"
  >
    <span v-if="label" class="text-slate-700 dark:text-slate-200">{{ label }}</span>
    <span
      class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border border-transparent transition-colors duration-200"
      :class="modelValue ? 'bg-emerald-500' : 'bg-slate-300 dark:bg-slate-700'"
    >
      <span
        class="pointer-events-none inline-block h-4 w-4 rounded-full bg-white shadow-sm ring-0 transition-transform duration-200"
        :class="modelValue ? 'translate-x-4' : 'translate-x-0.5'"
      ></span>
    </span>
    <span
      v-if="onText || offText"
      class="text-[11px] transition-colors"
      :class="modelValue ? 'text-emerald-600 dark:text-emerald-400' : 'text-slate-500 dark:text-slate-400'"
    >
      {{ modelValue ? onText : offText }}
    </span>
  </button>
</template>
