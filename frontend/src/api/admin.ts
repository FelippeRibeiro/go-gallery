import api from './client'
import type { ConfigAdmin, ConfigPublica, PedidoAdmin, ResumoAdmin, UsuarioAdmin } from '../types'

export interface RespostaConfig {
  config: ConfigAdmin
  publica: ConfigPublica
}

export const getSummary = () => api.get<ResumoAdmin>('/admin/summary').then((r) => r.data)

export const getConfig = () => api.get<RespostaConfig>('/admin/config').then((r) => r.data)

export const updateConfig = (dados: Partial<ConfigAdmin>) =>
  api.patch<RespostaConfig>('/admin/config', dados).then((r) => r.data)

export const uploadLogo = (file: File) => {
  const form = new FormData()
  form.append('file', file)
  return api.post<RespostaConfig>('/admin/logo', form, { headers: { 'Content-Type': 'multipart/form-data' } }).then((r) => r.data)
}

export const deleteLogo = () => api.delete<RespostaConfig>('/admin/logo').then((r) => r.data)

export const listUsers = (busca: string, tipo: string, offset = 0) =>
  api.get<{ usuarios: UsuarioAdmin[]; total: number }>('/admin/users', { params: { busca, tipo, offset } }).then((r) => r.data)

export const updateUser = (id: number, dados: { ativo?: boolean; tipo?: string; cortesia_meses?: number }) =>
  api.patch<{ aviso: string }>(`/admin/users/${id}`, dados).then((r) => r.data)

export const listOrders = (offset = 0) =>
  api.get<{ pedidos: PedidoAdmin[]; total: number }>('/admin/orders', { params: { offset } }).then((r) => r.data)

export const listAudit = () =>
  api.get<{ registros: { admin: string; acao: string; detalhe: string; criado_em: string }[] }>('/admin/audit').then((r) => r.data.registros)
