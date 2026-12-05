<template>
  <div class="uf-dt-wrap" :class="{ 'uf-dt-panel': panel }">
    <div class="uf-dt-scroll">
      <table class="table uf-dt" :aria-label="ariaLabel">
        <colgroup>
          <col
            v-for="c in columns"
            :key="c.key"
            :style="{ width: widthFor(c) + 'px', minWidth: widthFor(c) + 'px' }"
          />
        </colgroup>
        <thead>
          <tr>
            <th
              v-for="c in columns"
              :key="c.key"
              :class="[c.class, { 'uf-dt-num': c.align === 'right' }]"
              scope="col"
            >
              <div class="uf-dt-head">
                <span class="uf-dt-label">
                  <slot :name="`header-${c.key}`" :col="c">{{ c.label }}</slot>
                </span>
                <span
                  class="uf-dt-resize"
                  role="separator"
                  :aria-orientation="'vertical'"
                  :aria-label="`Redimensionner ${c.label}`"
                  @mousedown.prevent="startResize(c.key, $event)"
                />
              </div>
            </th>
          </tr>
          <tr v-if="showFilters" class="uf-dt-filters">
            <th v-for="c in columns" :key="'f-' + c.key" :class="c.class">
              <input
                v-if="c.filterable !== false"
                v-model="filters[c.key]"
                type="search"
                class="uf-dt-filter"
                :placeholder="filterPlaceholder"
                :aria-label="`${filterPlaceholder} ${c.label}`"
              />
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(row, i) in visibleRows"
            :key="resolveRowKey(row, i)"
            :class="rowClass?.(row, i)"
          >
            <td
              v-for="c in columns"
              :key="c.key"
              :class="[c.class, { 'uf-dt-num': c.align === 'right', num: c.align === 'right' }]"
            >
              <slot :name="`cell-${c.key}`" :row="row" :value="rawValue(row, c)" :col="c">
                {{ displayValue(row, c) }}
              </slot>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="!visibleRows.length" class="uf-dt-empty">
      <slot name="empty">
        <p class="muted">{{ emptyText }}</p>
      </slot>
    </div>
  </div>
</template>

<script setup lang="ts" generic="T extends Record<string, any>">
import type { UfColumn } from '~/types/table'

const props = withDefaults(defineProps<{
  columns: UfColumn<T>[]
  rows: T[]
  storageKey: string
  rowKey?: string | ((row: T, index: number) => string | number)
  rowClass?: (row: T, index: number) => string | Record<string, boolean> | (string | Record<string, boolean>)[] | undefined
  panel?: boolean
  ariaLabel?: string
  emptyText?: string
  filterPlaceholder?: string
}>(), {
  panel: false,
  emptyText: 'Aucun élément',
  filterPlaceholder: 'Filtrer…',
})

const widths = ref<Record<string, number>>({})
const filters = reactive<Record<string, string>>({})

const showFilters = computed(() => props.columns.some(c => c.filterable !== false))

function defaultWidth(c: UfColumn<T>) {
  return c.width ?? Math.max(96, Math.min(220, 12 * (c.label?.length || 8) + 48))
}

function widthFor(c: UfColumn<T>) {
  return widths.value[c.key] ?? defaultWidth(c)
}

function loadWidths() {
  if (!import.meta.client || !props.storageKey) return
  try {
    const raw = localStorage.getItem(`uniflot-table-${props.storageKey}`)
    if (!raw) return
    const parsed = JSON.parse(raw) as Record<string, number>
    if (parsed && typeof parsed === 'object') widths.value = parsed
  } catch {
    /* ignore */
  }
}

function saveWidths() {
  if (!import.meta.client || !props.storageKey) return
  try {
    localStorage.setItem(`uniflot-table-${props.storageKey}`, JSON.stringify(widths.value))
  } catch {
    /* ignore */
  }
}

watch(() => props.columns.map(c => c.key).join(','), () => {
  for (const c of props.columns) {
    if (filters[c.key] === undefined) filters[c.key] = ''
    if (widths.value[c.key] == null) widths.value[c.key] = defaultWidth(c)
  }
}, { immediate: true })

onMounted(loadWidths)

function startResize(key: string, e: MouseEvent) {
  const startX = e.clientX
  const startW = widths.value[key] ?? 120
  function onMove(ev: MouseEvent) {
    const next = Math.max(64, startW + (ev.clientX - startX))
    widths.value = { ...widths.value, [key]: next }
  }
  function onUp() {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
    saveWidths()
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

function rawValue(row: T, c: UfColumn<T>) {
  if (c.getValue) return c.getValue(row)
  return row[c.key]
}

function displayValue(row: T, c: UfColumn<T>) {
  const v = rawValue(row, c)
  if (v == null || v === '') return '—'
  return String(v)
}

function resolveRowKey(row: T, i: number) {
  if (typeof props.rowKey === 'function') return props.rowKey(row, i)
  if (typeof props.rowKey === 'string' && row[props.rowKey] != null) return String(row[props.rowKey])
  return i
}

const visibleRows = computed(() => {
  const active = props.columns.filter(c => c.filterable !== false && (filters[c.key] || '').trim())
  if (!active.length) return props.rows
  return props.rows.filter((row) => {
    return active.every((c) => {
      const q = (filters[c.key] || '').trim().toLowerCase()
      if (!q) return true
      const v = rawValue(row, c)
      return String(v ?? '').toLowerCase().includes(q)
    })
  })
})
</script>

<style scoped>
.uf-dt-wrap {
  width: 100%;
  min-width: 0;
}
.uf-dt-panel {
  background: var(--surface-raised);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 0;
  overflow: hidden;
}
.uf-dt-scroll {
  width: 100%;
  overflow-x: auto;
}
.uf-dt {
  width: 100%;
  table-layout: fixed;
  margin: 0;
}
.uf-dt th,
.uf-dt td {
  overflow: hidden;
  text-overflow: ellipsis;
}
.uf-dt-head {
  position: relative;
  display: flex;
  align-items: center;
  gap: 4px;
  padding-right: 8px;
  min-height: 1.2em;
}
.uf-dt-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.uf-dt-resize {
  position: absolute;
  top: -8px;
  right: -6px;
  bottom: -8px;
  width: 10px;
  cursor: col-resize;
  z-index: 2;
}
.uf-dt-resize::after {
  content: '';
  position: absolute;
  top: 20%;
  bottom: 20%;
  left: 4px;
  width: 2px;
  border-radius: 1px;
  background: color-mix(in srgb, var(--border) 80%, transparent);
  opacity: 0;
  transition: opacity var(--duration-fast) ease;
}
.uf-dt th:hover .uf-dt-resize::after,
.uf-dt-resize:hover::after {
  opacity: 1;
  background: var(--accent-cyan);
}
.uf-dt-filters th {
  padding-top: 4px;
  padding-bottom: 8px;
  font-weight: 400;
  vertical-align: middle;
  border-bottom: 1px solid var(--border);
}
.uf-dt-filter {
  width: 100%;
  min-width: 0;
  padding: 5px 8px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--text);
  font: inherit;
  font-size: 0.82rem;
}
.uf-dt-filter:focus {
  outline: 2px solid color-mix(in srgb, var(--focus) 45%, transparent);
  outline-offset: 1px;
}
.uf-dt-num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.uf-dt-empty {
  padding: var(--space-4);
}
.muted { color: var(--muted); margin: 0; }
</style>
