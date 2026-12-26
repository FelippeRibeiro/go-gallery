import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams, useSearchParams, Link } from 'react-router-dom'
import { ArrowLeft, Check, Copy, CreditCard, Download, Loader2, PackageX, QrCode, RefreshCw } from 'lucide-react'
import { getOrder, createCheckout, createPix, verificarDownload } from '@/api/orders'
import type { PedidoDetalhe, Pix } from '@/types'
import Layout from '@/components/Layout'
import SkeletonImage from '@/components/SkeletonImage'
import StateMessage from '@/components/StateMessage'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { apiError, formatBRL } from '@/lib/format'
import { preAbrirAba, concluirAba, cancelarAba } from '@/lib/redirect'
import { STATUS_PEDIDO, plural } from '@/lib/pedidos'
import { toast } from 'sonner'

const INTERVALO_MS = 4000
// Sem um PIX na tela (cartão em análise, volta do checkout), para de consultar
// depois disso e deixa o botão "Verificar agora".
const LIMITE_MS = 5 * 60 * 1000

const relogio = (s: number) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`

/** Copia o texto; o fallback cobre http sem TLS, onde a API não existe. */
async function copiar(texto: string, campo: HTMLInputElement | null): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(texto)
    return true
  } catch {
    campo?.focus()
    campo?.select()
    try {
      return document.execCommand('copy')
    } catch {
      return false
    }
  }
}

const pedidoEmAberto = (e: unknown) =>
  (e as { response?: { data?: { pedido_em_aberto?: number } } })?.response?.data?.pedido_em_aberto ?? null

export default function Order() {
  const { id } = useParams<{ id: string }>()
  const orderId = Number(id)
  const [searchParams, setSearchParams] = useSearchParams()

  const [dados, setDados] = useState<PedidoDetalhe | null>(null)
  const [erro, setErro] = useState('')
  const [payLoading, setPayLoading] = useState<'pix' | 'card' | null>(null)
  const [payErro, setPayErro] = useState('')
  // Outro pedido com as mesmas fotos e um pagamento em aberto.
  const [outroPedido, setOutroPedido] = useState<number | null>(null)
  const [baixando, setBaixando] = useState(false)
  const [downloadErro, setDownloadErro] = useState('')
  const [verificando, setVerificando] = useState(false)
  // fim: instante local calculado com os segundos do servidor, para não depender
  // do relógio do aparelho.
  const [pix, setPix] = useState<(Pix & { fim: number }) | null>(null)
  const [restante, setRestante] = useState(0)
  const [copiado, setCopiado] = useState(false)
  // O Checkout Pro volta com payment_id/status na URL. Servem só para saber que
  // o cliente voltou: o status vem sempre do servidor.
  const [voltou, setVoltou] = useState(() => searchParams.has('payment_id') || searchParams.has('collection_id'))
  const [esgotado, setEsgotado] = useState(false)
  const codigoRef = useRef<HTMLInputElement>(null)
  const statusAnterior = useRef<string>()

  const atualizar = useCallback(async () => {
    const res = await getOrder(orderId)
    const antes = statusAnterior.current
    statusAnterior.current = res.pedido.Status
    setDados(res)
    if (antes && antes !== 'pago' && res.pedido.Status === 'pago') {
      toast.success('Pagamento confirmado!')
    }
    if (res.pedido.Status !== 'pendente') {
      setPix(null)
      setVoltou(false)
    }
    return res
  }, [orderId])

  const carregar = useCallback(() => {
    setErro('')
    atualizar().catch((e) => setErro(apiError(e, 'Não foi possível carregar o pedido.')))
  }, [atualizar])

  useEffect(() => {
    statusAnterior.current = undefined
    setPayErro('')
    setOutroPedido(null)
    setDownloadErro('')
    setDados(null)
    setPix(null)
    carregar()
  }, [carregar])

  // Tira os dados do Mercado Pago da barra de endereço.
  useEffect(() => {
    if (searchParams.size > 0) setSearchParams({}, { replace: true })
  }, [searchParams, setSearchParams])

  // O botão "voltar" do navegador pode restaurar a página com o checkout ainda
  // marcado como "abrindo".
  useEffect(() => {
    const aoRestaurar = (e: PageTransitionEvent) => {
      if (!e.persisted) return
      setPayLoading(null)
      setVoltou(true)
      carregar()
    }
    window.addEventListener('pageshow', aoRestaurar)
    return () => window.removeEventListener('pageshow', aoRestaurar)
  }, [carregar])

  const status = dados?.pedido.Status
  const pixAtivo = !!pix && restante > 0
  const emAberto = dados?.pagamento.em_aberto ?? null
  const aguardando = status === 'pendente' && (pixAtivo || voltou || !!emAberto)

  // Consulta o status enquanto há um pagamento em andamento. Para no estado
  // final e enquanto a aba está escondida.
  useEffect(() => {
    if (!aguardando) return
    setEsgotado(false)
    const inicio = Date.now()
    let timer: number | undefined
    let ativo = true
    const agendar = () => {
      window.clearTimeout(timer)
      if (ativo && !document.hidden) timer = window.setTimeout(consultar, INTERVALO_MS)
    }
    const consultar = async () => {
      if (!pixAtivo && Date.now() - inicio > LIMITE_MS) {
        setEsgotado(true)
        return
      }
      try {
        await atualizar()
      } catch { /* erro passageiro: tenta na próxima */ }
      agendar()
    }
    const aoMudarVisibilidade = () => {
      window.clearTimeout(timer)
      if (!document.hidden) consultar()
    }
    agendar()
    document.addEventListener('visibilitychange', aoMudarVisibilidade)
    return () => {
      ativo = false
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', aoMudarVisibilidade)
    }
  }, [aguardando, pixAtivo, atualizar])

  // Contagem regressiva do PIX.
  useEffect(() => {
    if (!pix) return
    const contar = () => setRestante(Math.max(0, Math.ceil((pix.fim - Date.now()) / 1000)))
    contar()
    const t = window.setInterval(contar, 1000)
    return () => window.clearInterval(t)
  }, [pix])

  const gerarPix = async () => {
    setPayLoading('pix')
    setPayErro('')
    setOutroPedido(null)
    try {
      const novo = await createPix(orderId)
      setRestante(novo.segundos_restantes)
      setPix({ ...novo, fim: Date.now() + novo.segundos_restantes * 1000 })
      setCopiado(false)
      await atualizar().catch(() => undefined)
    } catch (e) {
      setPayErro(apiError(e, 'Não foi possível gerar o PIX. Tente de novo.'))
      setOutroPedido(pedidoEmAberto(e))
      // O pedido pode ter sido pago em outra aba.
      atualizar().catch(() => undefined)
    } finally {
      setPayLoading(null)
    }
  }

  const abrirCheckout = async () => {
    setPayLoading('card')
    setPayErro('')
    setOutroPedido(null)
    // Abre o checkout do Mercado Pago em nova aba, para a pessoa voltar ao site.
    const aba = preAbrirAba()
    try {
      const { init_point } = await createCheckout(orderId)
      concluirAba(aba, init_point)
    } catch (e) {
      cancelarAba(aba)
      setPayErro(apiError(e, 'Não foi possível abrir o checkout. Tente de novo.'))
      setOutroPedido(pedidoEmAberto(e))
      atualizar().catch(() => undefined)
    } finally {
      setPayLoading(null)
    }
  }

  // Confere antes: num link de download, o erro apareceria como uma página em branco.
  const baixarTudo = async () => {
    setBaixando(true)
    setDownloadErro('')
    try {
      await verificarDownload(orderId)
      window.location.href = `/api/orders/${orderId}/download`
    } catch (e) {
      setDownloadErro(apiError(e, 'Não foi possível baixar as fotos. Tente de novo.'))
    } finally {
      setBaixando(false)
    }
  }

  const verificar = async () => {
    setVerificando(true)
    try {
      const { pedido } = await atualizar()
      if (pedido.Status === 'pendente') toast.info('O pagamento ainda não foi confirmado.')
    } catch (e) {
      toast.error(apiError(e, 'Não foi possível verificar o pagamento.'))
    } finally {
      setVerificando(false)
    }
  }

  const copiarPix = async () => {
    if (!pix) return
    if (await copiar(pix.qr_code, codigoRef.current)) {
      setCopiado(true)
      window.setTimeout(() => setCopiado(false), 2500)
    } else {
      toast.error('Não foi possível copiar. Selecione o código e copie manualmente.')
    }
  }

  if (!dados) {
    return (
      <Layout>
        <div className="mx-auto max-w-2xl space-y-4">
          {erro ? (
            <StateMessage
              icon={PackageX}
              tone="error"
              title="Não foi possível abrir o pedido"
              description={erro}
              action={
                <>
                  <Button onClick={carregar}>Tentar de novo</Button>
                  <Button asChild variant="outline"><Link to="/orders">Ver meus pedidos</Link></Button>
                </>
              }
            />
          ) : (
            <>
              <Skeleton className="h-8 w-1/3" />
              <Skeleton className="h-48 w-full rounded-xl" />
            </>
          )}
        </div>
      </Layout>
    )
  }

  const { pedido, album, fotos, pagamento } = dados
  const pago = pedido.Status === 'pago'
  const pagavel = pedido.Status === 'pendente' || pedido.Status === 'falhou'
  const rotulo = STATUS_PEDIDO[pedido.Status]
  const titulo = {
    pago: 'Pagamento confirmado',
    pendente: 'Aguardando pagamento',
    falhou: 'Pagamento não concluído',
    estornado: 'Pagamento estornado',
  }[pedido.Status]

  return (
    <Layout>
      <div className="mx-auto max-w-2xl space-y-6">
        <div className="flex items-center gap-3">
          <Button variant="ghost" size="icon" asChild>
            <Link to="/orders" aria-label="Voltar para pedidos e pagamentos"><ArrowLeft /></Link>
          </Button>
          <div className="min-w-0">
            <h1 className="text-2xl">Pedido #{pedido.ID}</h1>
            <p className="truncate text-sm text-muted-foreground">{album.Titulo}</p>
          </div>
        </div>

        {pagamento.simulado && (
          <p className="rounded-lg border border-warning/30 bg-warning/10 px-4 py-3 text-sm text-warning">
            Pagamentos em modo simulado: nenhum dinheiro é cobrado.
          </p>
        )}

        <section className="space-y-5 rounded-xl border bg-card p-5 sm:p-6" aria-label="Pagamento">
          <div className="flex items-start justify-between gap-3" aria-live="polite">
            <div>
              <p className="font-medium">{titulo}</p>
              <p className="text-sm text-muted-foreground">{plural(fotos.length, 'foto')}</p>
            </div>
            <Badge variant={rotulo.variant}>{rotulo.label}</Badge>
          </div>

          <div className="flex items-baseline justify-between border-t pt-4">
            <span className="text-sm text-muted-foreground">Total</span>
            <span className="text-xl font-semibold tabular-nums">{formatBRL(pedido.ValorTotal)}</span>
          </div>

          {pago && (
            <div className="space-y-2">
              {/* Download pelo servidor: baixa sem abrir aba nem expor o bucket. */}
              <Button className="w-full" onClick={baixarTudo} disabled={baixando}>
                {baixando ? <Loader2 className="animate-spin" aria-hidden="true" /> : <Download aria-hidden="true" />}
                Baixar todas as fotos (.zip)
              </Button>
              {downloadErro && <p role="alert" className="text-sm text-destructive">{downloadErro}</p>}
              <p className="text-center text-xs text-muted-foreground">
                Ou toque em uma foto abaixo para baixar só ela.
              </p>
            </div>
          )}

          {pedido.Status === 'estornado' && (
            <div className="space-y-3 border-t pt-4 text-sm text-muted-foreground">
              <p>O valor foi devolvido e as fotos deste pedido não estão mais disponíveis para download.</p>
              <Button variant="outline" asChild><Link to={`/albums/${album.ID}`}>Voltar ao álbum</Link></Button>
            </div>
          )}

          {pagavel && pagamento.bloqueio && (
            <div className="space-y-3 border-t pt-4 text-sm text-muted-foreground">
              <p role="status" className="first-letter:uppercase">{pagamento.bloqueio}.</p>
              <Button variant="outline" asChild><Link to="/orders">Ver meus pedidos</Link></Button>
            </div>
          )}

          {pagavel && !pagamento.bloqueio && !pagamento.configurado && (
            <p className="border-t pt-4 text-sm text-muted-foreground" role="status">
              Os pagamentos ainda não estão disponíveis neste site. Seu pedido está guardado: volte mais tarde ou
              fale com o fotógrafo.
            </p>
          )}

          {pagavel && !pagamento.bloqueio && pagamento.configurado && (
            <div className="space-y-4 border-t pt-4">
              {payErro && (
                <p role="alert" className="text-sm text-destructive first-letter:uppercase">
                  {payErro}
                  {outroPedido && <>. <Link to={`/orders/${outroPedido}`} className="underline">Abrir o pedido #{outroPedido}</Link></>}
                </p>
              )}

              {pix && pixAtivo ? (
                <div className="flex flex-col items-center gap-4">
                  <p className="font-medium">Pague com PIX pelo app do seu banco</p>
                  {pix.qr_code_base64 && (
                    <img
                      src={`data:image/png;base64,${pix.qr_code_base64}`}
                      alt="QR Code do PIX"
                      className="h-60 w-60 rounded-lg bg-white p-2"
                    />
                  )}
                  <p className="text-sm text-muted-foreground">
                    Expira em <span className="font-medium tabular-nums text-foreground">{relogio(restante)}</span>
                  </p>
                  <div className="w-full space-y-2">
                    <label htmlFor="codigo-pix" className="text-sm text-muted-foreground">PIX copia e cola</label>
                    <div className="flex gap-2">
                      <input
                        id="codigo-pix"
                        ref={codigoRef}
                        readOnly
                        value={pix.qr_code}
                        onFocus={(e) => e.currentTarget.select()}
                        className="min-w-0 flex-1 rounded-md border border-input bg-background px-3 text-xs text-muted-foreground"
                      />
                      <Button variant="outline" onClick={copiarPix}>
                        {copiado ? <Check className="text-success" aria-hidden="true" /> : <Copy aria-hidden="true" />}
                        <span aria-live="polite">{copiado ? 'Copiado' : 'Copiar'}</span>
                      </Button>
                    </div>
                  </div>
                  <p className="flex items-center gap-2 text-sm text-muted-foreground">
                    <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
                    A confirmação aparece aqui sozinha.
                  </p>
                  <Button variant="link" size="sm" onClick={() => setPix(null)}>Pagar de outra forma</Button>
                </div>
              ) : (
                <>
                  {pix && (
                    <p role="status" className="text-sm text-warning">Este PIX expirou. Gere outro para pagar.</p>
                  )}
                  {pedido.Status === 'falhou' && (
                    <p className="text-sm text-destructive">
                      {pagamento.motivo_recusa ?? 'O pagamento anterior não foi concluído. Tente de novo.'}
                    </p>
                  )}
                  {!pix && aguardando && (
                    <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-muted px-4 py-3 text-sm">
                      <p role="status">
                        {emAberto?.metodo === 'pix'
                          ? 'Você já tem um PIX gerado para este pedido.'
                          : esgotado
                            ? 'Ainda sem confirmação. Pagamentos em análise podem demorar.'
                            : 'Conferindo o pagamento com o Mercado Pago…'}
                      </p>
                      <Button size="sm" variant="outline" onClick={verificar} disabled={verificando}>
                        <RefreshCw className={verificando ? 'animate-spin' : ''} aria-hidden="true" />
                        Verificar agora
                      </Button>
                    </div>
                  )}
                  <p className="font-medium">Como você quer pagar?</p>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Button className="h-auto flex-col py-4" onClick={gerarPix} disabled={payLoading !== null}>
                      {payLoading === 'pix' ? <Loader2 className="animate-spin" aria-hidden="true" /> : <QrCode aria-hidden="true" />}
                      {emAberto?.metodo === 'pix' && !pix ? 'Ver QR Code do PIX' : pix ? 'Gerar novo PIX' : 'PIX'}
                    </Button>
                    <Button variant="outline" className="h-auto flex-col py-4" onClick={abrirCheckout} disabled={payLoading !== null}>
                      {payLoading === 'card' ? <Loader2 className="animate-spin" aria-hidden="true" /> : <CreditCard aria-hidden="true" />}
                      Cartão e outros meios
                    </Button>
                  </div>
                  <p className="text-xs text-muted-foreground">
                    O PIX aparece nesta página. Cartão e outros meios abrem o checkout do Mercado Pago
                    {pagamento.retorno_ao_site ? '.' : '; depois de pagar, volte a esta página para ver a confirmação.'}
                  </p>
                </>
              )}
            </div>
          )}
        </section>

        {fotos.length > 0 && pedido.Status !== 'estornado' && (
          <section className="space-y-3">
            <h2 className="font-display text-lg">{pago ? 'Fotos para baixar' : 'Fotos do pedido'}</h2>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
              {fotos.map((f) => {
                const imagem = (
                  <SkeletonImage
                    src={f.UrlBaixa}
                    alt={`Foto ${f.IDFotografia}`}
                    wrapperClassName="w-full aspect-square"
                    className="object-cover"
                    loading="lazy"
                  />
                )
                return pago ? (
                  <a
                    key={f.IDFotografia}
                    href={`/api/orders/${orderId}/download/${f.IDFotografia}`}
                    download
                    aria-label={`Baixar foto ${f.IDFotografia}`}
                    className="group relative block overflow-hidden rounded-lg border"
                  >
                    {imagem}
                    <span className="absolute bottom-2 right-2 rounded-md bg-background/80 p-1.5 transition-opacity can-hover:opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100">
                      <Download className="h-4 w-4" aria-hidden="true" />
                    </span>
                  </a>
                ) : (
                  <div key={f.IDFotografia} className="overflow-hidden rounded-lg border">{imagem}</div>
                )
              })}
            </div>
          </section>
        )}
      </div>
    </Layout>
  )
}
