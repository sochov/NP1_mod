<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { X } from '@lucide/vue'
import { api } from '../services/api'
import { updateEndpoint, type UpdateStatus } from '../services/np1cc-update'

const emit = defineEmits<{ open: [] }>()
const version = ref('')
const dismissed = new Set<string>()
const keyFor = (value: string) => 'ncc.update.dismissed.' + value
let timer: ReturnType<typeof setInterval> | undefined
let request: AbortController | undefined

function wasDismissed(value: string) {
  if (dismissed.has(value)) return true
  try { return localStorage.getItem(keyFor(value)) === '1' } catch { return false }
}

function dismiss() {
  const current = version.value
  dismissed.add(current)
  version.value = ''
  try { localStorage.setItem(keyFor(current), '1') } catch { /* Keep the tab's dismissal in memory. */ }
}

function syncDismissal(event: StorageEvent) {
  if (version.value && event.key === keyFor(version.value) && event.newValue === '1') version.value = ''
}

async function load() {
  if (document.hidden || request) return
  const controller = new AbortController()
  request = controller
  const deadline = setTimeout(() => controller.abort(), 8000)
  try {
    const { latest, current } = await api<UpdateStatus>(updateEndpoint, 'GET', undefined, true, controller.signal)
    if (controller.signal.aborted) return
    version.value = latest?.version && !latest.reason && latest.version !== current && !wasDismissed(latest.version)
      ? latest.version : ''
  } catch {
    // The updater may not have been installed on older devices.
  } finally {
    clearTimeout(deadline)
    if (request === controller) request = undefined
  }
}

onMounted(() => {
  void load()
  timer = setInterval(load, 30000)
  document.addEventListener('visibilitychange', load)
  window.addEventListener('online', load)
  window.addEventListener('storage', syncDismissal)
})
onUnmounted(() => {
  clearInterval(timer)
  request?.abort()
  document.removeEventListener('visibilitychange', load)
  window.removeEventListener('online', load)
  window.removeEventListener('storage', syncDismissal)
})
</script>

<template>
  <aside v-if="version" class="update-notice" aria-label="NP1CC 更新通知">
    <span role="status">NP1CC v{{ version }} が利用できます</span>
    <button type="button" class="text-button" @click="emit('open')">更新内容</button>
    <button type="button" class="icon-button" aria-label="更新通知を閉じる" @click="dismiss"><X :size="15"/></button>
  </aside>
</template>

<style scoped>
.update-notice {
  display: flex;
  align-items: center;
  gap: .5rem;
  width: max-content;
  max-width: 100%;
  margin: 0 auto .75rem;
  padding: .25rem .4rem .25rem .75rem;
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper);
  color: var(--text);
  font-size: .8rem;
}
.update-notice button { flex-shrink: 0; }
.stage > .update-notice {
  position: absolute;
  top: var(--stage-top);
  left: 50%;
  z-index: 3;
  max-width: calc(100% - 28px);
  transform: translateX(-50%);
  box-shadow: var(--shadow-float);
}
.stage:has(> .banner) > .update-notice { top: calc(var(--stage-top) + 62px); }
.stage:has(> .banner + .banner) > .update-notice { top: calc(var(--stage-top) + 124px); }
</style>
