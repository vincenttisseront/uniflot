<template>
  <dialog ref="dlg" class="uf-dialog" @close="onNativeClose">
    <form method="dialog" class="uf-dialog-form" @submit.prevent>
      <header v-if="title" class="uf-dialog-head">
        <h2>{{ title }}</h2>
      </header>
      <div class="uf-dialog-body">
        <slot />
      </div>
      <footer class="uf-dialog-foot">
        <slot name="actions">
          <button class="btn" type="button" @click="close">Annuler</button>
          <button class="btn btn-primary" type="button" @click="confirm">Confirmer</button>
        </slot>
      </footer>
    </form>
  </dialog>
</template>

<script setup lang="ts">
const props = defineProps<{ open?: boolean; title?: string }>()
const emit = defineEmits<{ 'update:open': [boolean]; confirm: []; close: [] }>()
const dlg = ref<HTMLDialogElement | null>(null)

watch(() => props.open, (v) => {
  if (v) dlg.value?.showModal()
  else dlg.value?.close()
})

function close() {
  emit('update:open', false)
  emit('close')
}
function confirm() {
  emit('confirm')
  close()
}
function onNativeClose() {
  emit('update:open', false)
}
</script>

<style scoped>
.uf-dialog {
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 0;
  width: min(440px, 92vw);
  background: var(--surface-raised);
  color: var(--text);
  box-shadow: var(--elevation-2);
}
.uf-dialog::backdrop { background: color-mix(in srgb, var(--bg-depth-0) 50%, transparent); }
.uf-dialog-head { padding: var(--space-4); border-bottom: 1px solid var(--border); }
.uf-dialog-head h2 { margin: 0; font-size: 1.1rem; font-family: var(--font-display); }
.uf-dialog-body { padding: var(--space-4); }
.uf-dialog-foot {
  display: flex; justify-content: flex-end; gap: 8px;
  padding: var(--space-3) var(--space-4);
  border-top: 1px solid var(--border);
}
</style>
