import { formatBRL } from './format'
import type { Plano } from '@/types'

/** 1536 MB → "1,5 GB". */
export function formatBytes(bytes: number): string {
  const unidades = ['B', 'KB', 'MB', 'GB', 'TB']
  let n = bytes
  let i = 0
  for (; n >= 1024 && i < unidades.length - 1; i++) n /= 1024
  return `${n.toLocaleString('pt-BR', { maximumFractionDigits: n < 10 ? 1 : 0 })} ${unidades[i]}`
}

export const formatArmazenamento = (mb: number) => (mb === 0 ? 'Sem limite' : formatBytes(mb * 1024 * 1024))

/** Comissão do plano em palavras: "R$ 2,00 + 1,5%". */
export function formatTaxa({ taxa_fixa, taxa_percentual }: Plano): string {
  const partes = []
  if (taxa_fixa > 0) partes.push(formatBRL(taxa_fixa / 100))
  if (taxa_percentual > 0) partes.push(`${(taxa_percentual / 100).toLocaleString('pt-BR')}%`)
  return partes.length ? partes.join(' + ') : 'Sem comissão'
}
