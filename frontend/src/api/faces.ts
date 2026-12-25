import api from './client'
import type { Album, FotoPublica } from '../types'

export interface AlbumEncontrado {
  album: Album
  /** provavel = false: parecida, mas sem certeza. */
  fotos: (FotoPublica & { provavel: boolean })[]
}

export interface ResultadoRosto {
  albuns: AlbumEncontrado[]
  /** Fotos visíveis ao usuário que ainda não foram analisadas. */
  pendentes: number
}

export const searchFaces = (file: File) => {
  const form = new FormData()
  form.append('consentimento', 'true')
  form.append('file', file)
  return api.post<ResultadoRosto>('/faces/search', form, {
    headers: { 'Content-Type': 'multipart/form-data' },
  }).then((r) => r.data)
}

export interface UnlockRosto {
  album: Album
  fotos: (FotoPublica & { provavel: boolean })[]
  encontrou: boolean
  token?: string
  compradas?: number[]
  comprado?: boolean
  venda_disponivel?: boolean
}

// Destrava um álbum liberado por rosto: devolve as fotos em que a pessoa aparece
// e o token que autoriza comprá-las.
export const unlockAlbumFaces = (albumId: number, file: File) => {
  const form = new FormData()
  form.append('consentimento', 'true')
  form.append('file', file)
  return api.post<UnlockRosto>(`/albums/${albumId}/faces/unlock`, form, {
    headers: { 'Content-Type': 'multipart/form-data' },
  }).then((r) => r.data)
}
