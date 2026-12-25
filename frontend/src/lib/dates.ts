/**
 * Data de evento: a API guarda só o dia e devolve meia-noite UTC. Formatar no
 * fuso local mostraria o dia anterior no Brasil.
 */
export function formatEventDate(valor: string): string {
  const d = new Date(valor)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleDateString('pt-BR', { day: '2-digit', month: 'short', year: 'numeric', timeZone: 'UTC' })
}
