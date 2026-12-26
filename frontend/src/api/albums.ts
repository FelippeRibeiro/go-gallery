import api from './client'
import type { Album, AlbumComFotos, Colaborador, ConviteCriado, Foto, FotoPublica, FotografoPublico, FotografoPublicoResponse, InvitesResponse } from '../types'

export const listAlbums = () =>
  api.get<Album[]>('/albums').then((r) => r.data)

export interface DadosAlbum {
  titulo: string
  descricao: string
  data_evento: string
  lote: boolean
  /** O evento aparece no site. Quem vê as fotos depende dos campos abaixo. */
  publico: boolean
  busca_facial: boolean
  /** Cada pessoa vê só as fotos em que aparece. */
  privado_rosto: boolean
  /** Com privado_rosto: só convidados passam pelo reconhecimento. */
  exige_convite: boolean
  valor_album: string
  valor_unitario_fotografia: string
  /** Ausente não altera; 0 remove a expiração; >0 expira em N dias a partir de hoje. */
  vida_util_dias?: number
}

export const createAlbum = (data: DadosAlbum) =>
  api.post<Album>('/albums', data).then((r) => r.data)

export const updateAlbum = (id: number, data: Partial<DadosAlbum>) =>
  api.patch<Album>(`/albums/${id}`, data).then((r) => r.data)

// O álbum some das listas; quem já comprou mantém os downloads.
export const deleteAlbum = (id: number) => api.delete(`/albums/${id}`)

export type PapelAlbum = 'dono' | 'colaborador' | 'cliente' | 'visitante'

export const getAlbum = (id: number) =>
  api.get<AlbumComFotos & { papel?: PapelAlbum; compradas?: number[]; comprado?: boolean; venda_disponivel?: boolean; bloqueado_rosto?: boolean }>(`/albums/${id}`).then((r) => r.data)

export const updateVisibility = (albumId: number, publico: boolean) =>
  api.patch<Album>(`/albums/${albumId}/visibility`, { publico }).then((r) => r.data)

export const inviteClient = (albumId: number, email: string) =>
  api.post<ConviteCriado>(`/albums/${albumId}/invite`, { email }).then((r) => r.data)

export const uploadPhoto = (albumId: number, file: File, onProgress?: (pct: number) => void) => {
  const form = new FormData()
  form.append('file', file)
  return api.post<Foto>(`/albums/${albumId}/photos`, form, {
    headers: { 'Content-Type': 'multipart/form-data' },
    onUploadProgress: (e) => {
      if (onProgress && e.total) onProgress(Math.round((e.loaded * 100) / e.total))
    },
  }).then((r) => r.data)
}

export const deletePhoto = (albumId: number, photoId: number) =>
  api.delete(`/albums/${albumId}/photos/${photoId}`)

export const uploadCover = (albumId: number, file: File) => {
  const form = new FormData()
  form.append('file', file)
  return api.post<Album>(`/albums/${albumId}/cover`, form, {
    headers: { 'Content-Type': 'multipart/form-data' },
  }).then((r) => r.data)
}

export const listPublicAlbums = () =>
  api.get<Album[]>('/public/albums').then((r) => r.data)

export const getPublicAlbum = (id: number) =>
  api.get<{ album: Album; fotos: FotoPublica[]; papel?: PapelAlbum; venda_disponivel?: boolean; bloqueado_rosto?: boolean }>(`/public/albums/${id}`).then((r) => r.data)

export const listInvites = (albumId: number) =>
  api.get<InvitesResponse>(`/albums/${albumId}/invites`).then((r) => r.data)

export const revokeInvite = (albumId: number, inviteId: number) =>
  api.delete(`/albums/${albumId}/invites/${inviteId}`)

export const invitePhotographer = (albumId: number, email: string) =>
  api.post<Colaborador>(`/albums/${albumId}/invite-photographer`, { email }).then((r) => r.data)

export const removePhotographer = (albumId: number, faId: number) =>
  api.delete(`/albums/${albumId}/photographers/${faId}`)

export const removeClient = (albumId: number, caId: number) =>
  api.delete(`/albums/${albumId}/clients/${caId}`)

export const resendInvite = (albumId: number, inviteId: number) =>
  api.post<{ expires_at: string }>(`/albums/${albumId}/invites/${inviteId}/resend`).then((r) => r.data)

export const reorderPhotos = (albumId: number, fotoIds: number[]) =>
  api.put(`/albums/${albumId}/photos/reorder`, { foto_ids: fotoIds })

export const listPhotos = (albumId: number, offset: number) =>
  api.get<{ fotos: Foto[], total: number, offset: number }>(`/albums/${albumId}/photos?offset=${offset}`).then((r) => r.data)

export const searchAlbums = (search: string) =>
  api.get<Album[]>(`/albums?search=${encodeURIComponent(search)}`).then((r) => r.data)

export const listPublicPhotographers = () =>
  api.get<FotografoPublico[]>('/public/photographers').then((r) => r.data)

export const getPublicPhotographer = (id: number) =>
  api.get<FotografoPublicoResponse>(`/public/photographers/${id}`).then((r) => r.data)
