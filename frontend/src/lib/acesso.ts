import { Globe, Lock, ScanFace, type LucideIcon } from 'lucide-react'
import type { Album } from '@/types'

/** Resumo de quem vê o álbum, para etiquetas do painel do fotógrafo. */
export function rotuloAcesso(a: Pick<Album, 'Publico' | 'PrivadoRosto' | 'ExigeConvite'>): { texto: string; Icone: LucideIcon } {
  if (!a.PrivadoRosto) return a.Publico ? { texto: 'Público', Icone: Globe } : { texto: 'Só convidados', Icone: Lock }
  if (a.Publico) return { texto: 'Público, fotos por rosto', Icone: ScanFace }
  return { texto: a.ExigeConvite ? 'Convidados, fotos por rosto' : 'Oculto, fotos por rosto', Icone: ScanFace }
}
