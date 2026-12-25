import { useEffect, useRef } from 'react'
import type { FotoPublica } from '@/types'

type WsEvent =
  | { type: 'new_photo'; data: FotoPublica }
  | { type: 'photo_removed'; data: { id: number } }

interface Eventos {
  onNewPhoto: (foto: FotoPublica) => void
  onPhotoRemoved: (id: number) => void
  /** A conexão caiu e voltou: eventos podem ter se perdido no intervalo. */
  onReconnect: () => void
}

const MAX_FALHAS = 8

/** Recebe ao vivo as fotos adicionadas e removidas de um álbum. */
export function useAlbumSocket(albumId: number, ativo: boolean, eventos: Eventos) {
  const ref = useRef(eventos)
  ref.current = eventos

  useEffect(() => {
    // O cookie httpOnly é enviado automaticamente no handshake (mesma origem);
    // sem sessão, o servidor recusa a conexão.
    if (!ativo) return

    const protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
    const url = `${protocol}//${location.host}/ws/albums/${albumId}`
    let ws: WebSocket
    let timer: number | undefined
    let encerrado = false
    let jaConectou = false
    let falhas = 0

    const conectar = () => {
      ws = new WebSocket(url)
      ws.onopen = () => {
        falhas = 0
        if (jaConectou) ref.current.onReconnect()
        jaConectou = true
      }
      ws.onmessage = (e) => {
        try {
          const event: WsEvent = JSON.parse(e.data)
          if (event.type === 'new_photo') ref.current.onNewPhoto(event.data)
          else if (event.type === 'photo_removed') ref.current.onPhotoRemoved(event.data.id)
        } catch {
          // mensagem malformada: ignora
        }
      }
      ws.onclose = () => {
        if (encerrado || ++falhas > MAX_FALHAS) return
        timer = window.setTimeout(conectar, Math.min(30_000, 1000 * 2 ** (falhas - 1)))
      }
    }
    conectar()

    return () => {
      encerrado = true
      window.clearTimeout(timer)
      ws.close()
    }
  }, [albumId, ativo])
}
