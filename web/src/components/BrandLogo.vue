<script setup lang="ts">
withDefaults(
  defineProps<{
    size?: number
  }>(),
  {
    size: 26,
  },
)
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 32 32"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    class="shrink-0"
    aria-hidden="true"
  >
    <rect x="1" y="1" width="30" height="30" rx="7.5" fill="var(--qb-logo-bg)" />
    <circle cx="7.4" cy="9.5" r="2" fill="var(--qb-logo-led)" />
    <rect x="6.2" y="14" width="2.4" height="10.5" rx="1.2" fill="var(--qb-logo-usb)" />
    <rect x="11.2" y="7.5" width="2.8" height="17" rx="1.1" fill="var(--qb-logo-bay)" />
    <rect x="15.4" y="7.5" width="2.8" height="17" rx="1.1" fill="var(--qb-logo-bay)" />
    <rect x="19.6" y="7.5" width="2.8" height="17" rx="1.1" fill="var(--qb-logo-bay)" />
    <rect x="23.8" y="7.5" width="2.8" height="17" rx="1.1" fill="var(--qb-logo-bay)" />
    <rect x="11.7" y="20.6" width="1.8" height="1.3" rx="0.5" fill="var(--qb-logo-notch)" />
    <rect x="15.9" y="20.6" width="1.8" height="1.3" rx="0.5" fill="var(--qb-logo-notch)" />
    <rect x="20.1" y="20.6" width="1.8" height="1.3" rx="0.5" fill="var(--qb-logo-notch)" />
    <rect x="24.3" y="20.6" width="1.8" height="1.3" rx="0.5" fill="var(--qb-logo-notch)" />
  </svg>
</template>
