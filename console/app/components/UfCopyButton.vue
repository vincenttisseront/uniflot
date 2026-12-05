<template>
  <button class="btn copy-flash" :class="{ copied, 'btn-primary': primary }" type="button" :data-flash="t('copy.done')" @click="copy">
    <UfIcon name="copy" />
    <slot>{{ copied ? t('copy.done') : label }}</slot>
  </button>
</template>

<script setup lang="ts">
const props = withDefaults(defineProps<{ text: string; label?: string; primary?: boolean }>(), {
  label: 'Copier',
  primary: false,
})
const { t } = useI18n()
const toast = useToast()
const copied = ref(false)
let timer: ReturnType<typeof setTimeout> | null = null

async function copy() {
  try {
    await navigator.clipboard.writeText(props.text)
    copied.value = true
    toast.success(t('copy.done'))
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => { copied.value = false }, 1300)
  } catch {
    toast.error('Copie impossible')
  }
}
</script>
