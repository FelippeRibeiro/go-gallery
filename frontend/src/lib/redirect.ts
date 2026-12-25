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
