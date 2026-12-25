import api from './client'
import type { DownloadLink, PedidoDetalhe, PedidoResumo, Pix, StatusPedido } from '../types'

export const listMyOrders = () =>
  api.get<{ pedidos: PedidoResumo[] }>('/orders').then((r) => r.data.pedidos)

export const createOrder = (albumId: number, fotoIds: number[], token?: string) =>
  api.post<{ pedido_id: number; valor_total: string; fotos: number; status: StatusPedido }>(
    `/albums/${albumId}/orders`,
    { foto_ids: fotoIds, token }
  ).then((r) => r.data)

// Checkout Pro (redirect): devolve o init_point do Mercado Pago.
export const createCheckout = (orderId: number) =>
  api.post<{ init_point: string }>(`/orders/${orderId}/checkout`).then((r) => r.data)

// PIX transparente: devolve o QR Code ainda válido do pedido ou gera um.
export const createPix = (orderId: number) =>
  api.post<Pix>(`/orders/${orderId}/pix`).then((r) => r.data)

export const getOrder = (orderId: number) =>
  api.get<PedidoDetalhe>(`/orders/${orderId}`).then((r) => r.data)

export const getDownloadLinks = (orderId: number) =>
  api.get<{ downloads: DownloadLink[] }>(`/orders/${orderId}/downloads`).then((r) => r.data)

// Confere se todas as fotos podem ser baixadas antes de o navegador abrir o zip.
export const verificarDownload = (orderId: number) =>
  api.get(`/orders/${orderId}/download?verificar=1`).then(() => undefined)
