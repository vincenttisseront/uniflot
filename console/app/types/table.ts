export type UfColumn<T = Record<string, any>> = {
  key: string
  label: string
  /** default true — set false for action / checkbox columns */
  filterable?: boolean
  class?: string
  align?: 'left' | 'right'
  width?: number
  getValue?: (row: T) => string | number | boolean | null | undefined
}
