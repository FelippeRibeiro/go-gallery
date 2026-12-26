/**
 * Destino depois de entrar ou criar conta (?redirect=). Só aceita caminhos deste
 * site; qualquer outro valor vira null. Resolver a URL cobre os disfarces que o
 * navegador normaliza, como "//site", "/\site" e "/<tab>/site".
 */
export function destinoSeguro(redirect: string | null): string | null {
  if (!redirect?.startsWith('/')) return null
  try {
    const url = new URL(redirect, window.location.origin)
    if (url.origin !== window.location.origin || url.pathname.startsWith('//')) return null
    return url.pathname + url.search + url.hash
  } catch {
    return null
  }
}

/**
 * Abre um destino externo (checkout do Mercado Pago, conexão da conta, etc.) em
 * uma nova aba, para a pessoa voltar facilmente ao site. Como o endereço só chega
 * depois de uma chamada à API, a aba é aberta já no clique com preAbrirAba (senão
 * o navegador bloqueia o popup, que perdeu o gesto do usuário no await) e
 * preenchida depois com concluirAba. Se o popup for bloqueado, cai no
 * comportamento antigo de navegar na mesma aba.
 */
export function preAbrirAba(): Window | null {
  const aba = window.open('about:blank', '_blank')
  if (aba) aba.opener = null // equivale a rel="noopener": a aba não controla a origem
  return aba
}

export function concluirAba(aba: Window | null, url: string) {
  if (aba && !aba.closed) aba.location.href = url
  else window.location.href = url
}

export function cancelarAba(aba: Window | null) {
  if (aba && !aba.closed) aba.close()
}
