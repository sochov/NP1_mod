export type UpdateMode = 'immediate' | 'next-boot' | 'check' | 'off'
export type UpdateSettings = { mode: UpdateMode; allow4G: boolean }
export type UpdateCandidate = { version: string; notes?: string; size?: number; reason?: string }
export type UpdateStatus = {
  settings: UpdateSettings
  current: string
  latest?: UpdateCandidate
  candidates?: UpdateCandidate[]
  pendingVersion?: string
  lastChecked?: string
  phase?: 'checking' | 'downloading' | 'applying'
  result?: string
  message?: string
}

export const updateEndpoint = '/system/np1cc-update'
