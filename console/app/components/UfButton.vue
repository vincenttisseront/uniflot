<template>
  <component
    :is="to ? NuxtLink : 'button'"
    :to="to"
    class="btn"
    :class="[
      variant === 'primary' ? 'btn-primary' : '',
      variant === 'danger' ? 'btn-danger' : '',
      variant === 'ghost' ? 'btn-ghost' : '',
    ]"
    :type="to ? undefined : type"
    :disabled="disabled || loading"
    :aria-busy="loading ? 'true' : undefined"
  >
    <UfIcon v-if="icon" :name="icon" />
    <slot />
  </component>
</template>

<script setup lang="ts">
import { NuxtLink } from '#components'

withDefaults(defineProps<{
  variant?: 'default' | 'primary' | 'danger' | 'ghost'
  type?: 'button' | 'submit' | 'reset'
  to?: string
  icon?: string
  disabled?: boolean
  loading?: boolean
}>(), {
  variant: 'default',
  type: 'button',
  disabled: false,
  loading: false,
})
</script>
