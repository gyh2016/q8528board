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
    class="inline-flex shrink-0 items-center gap-2 rounded-[var(--qb-radius-sm)] px-1.5 py-1 text-xs font-medium transition-colors hover:bg-[var(--qb-bg-hover)] disabled:opacity-45"
    @click="emit('update:modelValue', !modelValue)"
  >
    <span v-if="label" class="text-[var(--qb-text-2)]">{{ label }}</span>
    <span
      class="relative inline-flex h-[18px] w-8 shrink-0 items-center rounded-full border transition-colors duration-150"
      :class="
        modelValue
          ? 'border-[var(--qb-accent)] bg-[var(--qb-accent-soft)]'
          : 'border-[var(--qb-border-strong)] bg-[var(--qb-bg-hover)]'
      "
    >
      <span
        class="pointer-events-none inline-block h-3 w-3 rounded-full transition-transform duration-150"
        :class="
          modelValue
            ? 'translate-x-[15px] bg-[var(--qb-accent)]'
            : 'translate-x-[2px] bg-[var(--qb-text-3)]'
        "
      ></span>
    </span>
    <span
      v-if="onText || offText"
      class="text-[11px]"
      :class="modelValue ? 'text-[var(--qb-accent)] font-medium' : 'text-[var(--qb-text-3)]'"
    >
      {{ modelValue ? onText : offText }}
    </span>
  </button>
</template>
