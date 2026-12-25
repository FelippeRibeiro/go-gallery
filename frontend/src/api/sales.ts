import api from './client'
import type { StatusPedido, VendaDetalhe, VendasPainel } from '../types'

export interface FiltroVendas {
  de?: string // AAAA-MM-DD
  ate?: string
  status?: StatusPedido
}

export const listSales = (filtro: FiltroVendas, offset = 0) =>
  api.get<VendasPainel>('/sales', { params: { ...filtro, offset } }).then((r) => r.data)

/** Endereço do CSV; o navegador baixa direto, com o cookie da sessão. */
export function exportSalesUrl(filtro: FiltroVendas): string {
  const q = new URLSearchParams()
  Object.entries(filtro).forEach(([k, v]) => v && q.set(k, v))
  return `/api/sales/export?${q}`
}

export const getSale = (orderId: number) =>
  api.get<VendaDetalhe>(`/sales/${orderId}`).then((r) => r.data)
