import type { BadgeProps } from '@/components/ui/badge'
import type { StatusPedido } from '@/types'

/** Nome e cor de cada status de pedido, iguais para cliente e fotógrafo. */
export const STATUS_PEDIDO: Record<StatusPedido, { label: string; variant: BadgeProps['variant'] }> = {
  pendente: { label: 'Pendente', variant: 'warning' },
  pago: { label: 'Pago', variant: 'success' },
  falhou: { label: 'Não concluído', variant: 'destructive' },
  estornado: { label: 'Estornado', variant: 'secondary' },
}

export const FILTROS_STATUS: { valor: StatusPedido | ''; label: string }[] = [
  { valor: '', label: 'Todos' },
  { valor: 'pendente', label: 'Pendentes' },
  { valor: 'pago', label: 'Pagos' },
  { valor: 'falhou', label: 'Não concluídos' },
  { valor: 'estornado', label: 'Estornados' },
]

const METODOS: Record<string, string> = {
  pix: 'PIX', master: 'Mastercard', visa: 'Visa', elo: 'Elo', amex: 'American Express', hipercard: 'Hipercard',
  account_money: 'Saldo Mercado Pago', bolbradesco: 'Boleto',
}

/** Nome do método de pagamento; os desconhecidos aparecem como o MP informou. */
export const nomeMetodo = (metodo: string) => METODOS[metodo] ?? metodo

/** Data e, opcionalmente, hora em horário de Brasília. */
export function formatData(iso: string | null | undefined, comHora = false): string {
  const d = new Date(iso ?? '')
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleString('pt-BR', {
    timeZone: 'America/Sao_Paulo', day: '2-digit', month: 'short', year: 'numeric',
    ...(comHora ? { hour: '2-digit', minute: '2-digit' } : {}),
  })
}

export const plural = (n: number, um: string, varios = `${um}s`) => `${n} ${n === 1 ? um : varios}`
