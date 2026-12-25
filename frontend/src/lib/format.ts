const brl = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' })

/** Formata um valor (a API envia NUMERIC como string, ex.: "10.00") em reais. */
export function formatBRL(valor: string | number | null | undefined): string {
  const n = Number(valor ?? 0)
  return brl.format(Number.isFinite(n) ? n : 0)
}

/** Extrai a mensagem de erro da API, com um texto padrão se não houver. */
export function apiError(e: unknown, padrao: string): string {
  return (e as { response?: { data?: { error?: string } } })?.response?.data?.error ?? padrao
}
