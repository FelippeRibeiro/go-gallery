import api from './client'
import type { PlanoInfo } from '../types'

export const getPlan = () => api.get<PlanoInfo>('/plan').then((r) => r.data)

export const subscribe = (email: string) =>
  api.post<{ init_point: string }>('/plan/subscribe', { email }).then((r) => r.data)

export const cancelSubscription = () => api.post('/plan/cancel')

export const connectMP = () => api.post<{ url: string }>('/mp/connect').then((r) => r.data)

export const disconnectMP = () => api.delete('/mp/connect')
