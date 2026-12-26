import type { ResultadoRosto } from '@/api/faces'

// Guarda, só na memória da aba, a última busca por rosto e a selfie usada. Serve
// para dois propósitos: o FindMe restaura o resultado ao voltar de um álbum, e o
// AlbumDetail reaproveita a selfie para destravar um álbum liberado por rosto sem
// pedir o reconhecimento de novo. Vale para a conta que fez a busca; a feita sem
// conta (0) segue valendo depois do login. Some ao recarregar a página.
export interface BuscaRosto {
  usuario: number
  resultado: ResultadoRosto
  arquivo: File
}

let ultimo: BuscaRosto | null = null

export const guardarBuscaRosto = (b: BuscaRosto) => {
  ultimo = b
}

export const buscaRostoGuardada = (usuario: number): BuscaRosto | null =>
  ultimo && (ultimo.usuario === usuario || ultimo.usuario === 0) ? ultimo : null

// Selfie da busca desta conta, se a busca encontrou a pessoa neste álbum.
export const selfieParaAlbum = (usuario: number, albumId: number): File | null => {
  const busca = buscaRostoGuardada(usuario)
  return busca?.resultado.albuns.some((a) => a.album.ID === albumId) ? busca.arquivo : null
}
