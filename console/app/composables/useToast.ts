export type ToastKind = 'healthy' | 'drain' | 'down' | 'canary'

export type ToastItem = {
  id: number
  kind: ToastKind
  title: string
  detail?: string
}

let seq = 0

export function useToast() {
  const toasts = useState<ToastItem[]>('uniflot-toasts', () => [])

  function dismiss(id: number) {
    toasts.value = toasts.value.filter((t) => t.id !== id)
  }

  function push(kind: ToastKind, title: string, detail?: string, ttlMs = 4200) {
    const id = ++seq
    toasts.value = [...toasts.value, { id, kind, title, detail }]
    if (ttlMs > 0) {
      setTimeout(() => dismiss(id), ttlMs)
    }
    return id
  }

  return {
    toasts,
    dismiss,
    push,
    success: (title: string, detail?: string) => push('healthy', title, detail),
    warn: (title: string, detail?: string) => push('drain', title, detail),
    error: (title: string, detail?: string) => push('down', title, detail),
    info: (title: string, detail?: string) => push('canary', title, detail),
  }
}
