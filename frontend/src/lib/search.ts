const normalizar = (s: string) =>
  s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()

/** Verdadeiro se todas as palavras da busca aparecem nos textos, sem diferenciar acentos. */
export function contemBusca(busca: string, ...textos: (string | null | undefined)[]): boolean {
  const alvo = normalizar(textos.filter(Boolean).join(' '))
  return normalizar(busca).split(/\s+/).every((p) => alvo.includes(p))
}
