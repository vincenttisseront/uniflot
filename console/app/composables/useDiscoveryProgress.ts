export type DiscoveryStepStatus = 'pending' | 'active' | 'done' | 'error' | 'skipped'

export type DiscoveryStep = {
  id: string
  label: string
  detail?: string
  status: DiscoveryStepStatus
}

export const SSH_DISCOVERY_STEPS: Omit<DiscoveryStep, 'status' | 'detail'>[] = [
  { id: 'ssh', label: 'Connexion SSH' },
  { id: 'inventory', label: 'Inventaire matériel' },
  { id: 'gpu', label: 'GPU / driver / VRAM' },
  { id: 'services', label: 'Services LLM' },
  { id: 'models', label: 'Catalogue modèles' },
  { id: 'enroll', label: 'Enregistrement flotte' },
]

export function useDiscoveryProgress(stepDefs = SSH_DISCOVERY_STEPS) {
  const steps = ref<DiscoveryStep[]>(
    stepDefs.map((s) => ({ ...s, status: 'pending' as DiscoveryStepStatus })),
  )
  const running = ref(false)
  const percent = computed(() => {
    const done = steps.value.filter((s) => s.status === 'done' || s.status === 'skipped').length
    const activeBoost = steps.value.some((s) => s.status === 'active') ? 0.35 : 0
    return Math.min(100, Math.round(((done + activeBoost) / steps.value.length) * 100))
  })
  const currentLabel = computed(() => {
    const active = steps.value.find((s) => s.status === 'active')
    if (active) return active.label
    const lastDone = [...steps.value].reverse().find((s) => s.status === 'done')
    return lastDone?.label || ''
  })

  let timer: ReturnType<typeof setInterval> | null = null

  function reset() {
    stopAdvance()
    steps.value = stepDefs.map((s) => ({ ...s, status: 'pending' as DiscoveryStepStatus, detail: undefined }))
    running.value = false
  }

  function start() {
    reset()
    running.value = true
    if (steps.value.length) {
      steps.value[0].status = 'active'
    }
    // Optimistic advance while the single API call runs.
    let i = 0
    timer = setInterval(() => {
      if (!running.value) return
      if (i >= steps.value.length - 1) return
      if (steps.value[i].status === 'active') {
        steps.value[i].status = 'done'
        i += 1
        if (steps.value[i]) steps.value[i].status = 'active'
      }
    }, 900)
  }

  function stopAdvance() {
    if (timer) {
      clearInterval(timer)
      timer = null
    }
  }

  function finishFromResult(result: any, failed = false) {
    stopAdvance()
    running.value = false
    if (failed) {
      const activeIdx = steps.value.findIndex((s) => s.status === 'active')
      const idx = activeIdx >= 0 ? activeIdx : 0
      for (let i = 0; i < steps.value.length; i++) {
        if (i < idx) steps.value[i].status = 'done'
        else if (i === idx) {
          steps.value[i].status = 'error'
          steps.value[i].detail = result?.test?.error || result?.discovery_error || result?.error || 'échec'
        } else {
          steps.value[i].status = 'pending'
        }
      }
      return
    }

    const detections: string[] = result?.detections || []
    const hasGPU = !!(result?.hardware?.gpu_summary || result?.hardware?.gpu_driver || result?.hardware_profile?.vendor === 'amd' || result?.hardware_profile?.vendor === 'nvidia')
    const nServices = (result?.discovered_services || result?.services || []).length
    const nModels = (result?.models || []).length
    const nEnrolled = (result?.enrolled_services || []).filter((x: any) => x.ok !== false).length

    const details: Record<string, string> = {
      ssh: result?.test?.ok === false ? (result?.test?.error || 'SSH KO') : 'OK',
      inventory: detections.find((d) => d.startsWith('CPU ') || d.startsWith('hostname ')) || (result?.hardware?.cpu_model ? `CPU ${result.hardware.cpu_model}` : 'OK'),
      gpu: hasGPU
        ? [result?.hardware?.gpu_summary, result?.hardware?.gpu_driver && `drv ${result.hardware.gpu_driver}`, result?.hardware?.gpu_vram_mb_total || result?.hardware?.gpu_vram_mb ? `${result.hardware.gpu_vram_mb_total || result.hardware.gpu_vram_mb} Mo` : '']
            .filter(Boolean)
            .join(' · ')
        : 'aucun GPU / driver',
      services: nServices ? `${nServices} service(s)` : 'aucun service LLM',
      models: nModels ? `${nModels} modèle(s)` : 'aucun modèle',
      enroll: nEnrolled ? `${nEnrolled} enrollé(s)` : (nServices ? '0 enrollé' : '—'),
    }

    for (const step of steps.value) {
      step.status = 'done'
      step.detail = details[step.id] || 'OK'
      if (step.id === 'gpu' && !hasGPU) step.status = 'skipped'
      if (step.id === 'models' && !nModels) step.status = 'skipped'
      if (step.id === 'enroll' && !nEnrolled) step.status = nServices ? 'done' : 'skipped'
      if (step.id === 'ssh' && result?.test?.ok === false) {
        step.status = 'error'
        step.detail = details.ssh
      }
    }
  }

  function fail(message: string) {
    finishFromResult({ error: message }, true)
  }

  return {
    steps,
    running,
    percent,
    currentLabel,
    start,
    reset,
    finishFromResult,
    fail,
  }
}
