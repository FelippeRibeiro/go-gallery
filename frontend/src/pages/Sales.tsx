import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Download, ShoppingBag, TriangleAlert } from 'lucide-react'
import { exportSalesUrl, listSales, type FiltroVendas } from '@/api/sales'
import type { StatusPedido, VendasMes, VendasPainel } from '@/types'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import StateMessage from '@/components/StateMessage'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { useConfig } from '@/context/ConfigContext'
import { apiError, formatBRL } from '@/lib/format'
import { FILTROS_STATUS, STATUS_PEDIDO, formatData, nomeMetodo, plural } from '@/lib/pedidos'
import { toast } from 'sonner'

/** Dia de hoje em Brasília, AAAA-MM-DD. */
const hoje = () => new Date().toLocaleDateString('sv-SE', { timeZone: 'America/Sao_Paulo' })

function periodo(chave: string): { de?: string; ate?: string } {
  const ate = hoje()
  if (chave === 'mes') return { de: `${ate.slice(0, 8)}01`, ate }
  if (chave === 'ano') return { de: `${ate.slice(0, 4)}-01-01`, ate }
  if (chave === '30') {
    const d = new Date(`${ate}T12:00:00Z`)
    d.setUTCDate(d.getUTCDate() - 29)
    return { de: d.toISOString().slice(0, 10), ate }
  }
  return {}
}

const PERIODOS = [
  { valor: '30', label: 'Últimos 30 dias' },
  { valor: 'mes', label: 'Este mês' },
  { valor: 'ano', label: 'Este ano' },
  { valor: 'tudo', label: 'Todo o período' },
  { valor: 'outro', label: 'Personalizado' },
]

function nomeMes(mes: string, estilo: 'short' | 'long') {
  return new Date(`${mes}-15T12:00:00Z`).toLocaleDateString('pt-BR', { month: estilo, year: estilo === 'long' ? 'numeric' : '2-digit', timeZone: 'UTC' })
}

function Valor({ titulo, valor, nota, destaque }: { titulo: string; valor: string; nota?: string; destaque?: boolean }) {
  return (
    <div className="rounded-xl border bg-card p-4">
      <dt className="text-sm text-muted-foreground">{titulo}</dt>
      <dd className={destaque ? 'mt-1 text-2xl font-semibold tabular-nums' : 'mt-1 text-xl font-semibold tabular-nums'}>
        {formatBRL(valor)}
      </dd>
      {nota && <dd className="mt-1 text-xs text-muted-foreground">{nota}</dd>}
    </div>
  )
}

/** Receita por mês, já sem os estornos. A tabela traz os mesmos números. */
function ReceitaMensal({ meses }: { meses: VendasMes[] }) {
  const dados = meses.map((m) => ({ ...m, receita: Number(m.Bruto) - Number(m.Estornado) }))
  const maximo = Math.max(...dados.map((d) => d.receita), 1)
  const rolagem = useRef<HTMLDivElement>(null)
  // Com muitos meses, começa mostrando os mais recentes.
  useEffect(() => {
    if (rolagem.current) rolagem.current.scrollLeft = rolagem.current.scrollWidth
  }, [meses])

  return (
    <section className="rounded-xl border bg-card p-5">
      <h2 className="font-display text-lg">Receita por mês</h2>
      <p className="text-sm text-muted-foreground">Vendas brutas menos estornos, antes das taxas.</p>
      <div ref={rolagem} className="mt-4 overflow-x-auto pb-3" aria-hidden="true">
        <div className="flex h-48 min-w-full items-end gap-2 border-b" style={{ width: dados.length * 52 }}>
          {dados.map((d) => (
            <div
              key={d.Mes}
              title={`${nomeMes(d.Mes, 'long')}: ${formatBRL(d.receita)} em ${plural(d.Pedidos, 'pedido')}`}
              className="group flex h-full min-w-0 flex-1 flex-col items-center justify-end"
            >
              <span className={`mb-1 whitespace-nowrap text-xs tabular-nums ${d.receita === maximo ? '' : 'opacity-0 group-hover:opacity-100'}`}>
                {formatBRL(d.receita)}
              </span>
              <div
                className="w-full max-w-10 rounded-t bg-primary group-hover:bg-primary/80"
                style={{ height: `${(Math.max(d.receita, 0) / maximo) * 85}%`, minHeight: d.receita > 0 ? 2 : 0 }}
              />
            </div>
          ))}
        </div>
        <div className="flex min-w-full gap-2 pt-2" style={{ width: dados.length * 52 }}>
          {dados.map((d) => (
            <span key={d.Mes} className="min-w-0 flex-1 whitespace-nowrap text-center text-xs text-muted-foreground">
              {nomeMes(d.Mes, 'short').replace('. de ', '/').replace(' de ', '/')}
            </span>
          ))}
        </div>
      </div>
      <details className="mt-4 text-sm">
        <summary className="cursor-pointer text-muted-foreground hover:text-foreground">Ver em tabela</summary>
        <div className="overflow-x-auto">
          <table className="mt-3 w-full text-left">
            <thead className="text-muted-foreground">
              <tr>{['Mês', 'Pedidos', 'Bruto', 'Estornado', 'Receita'].map((h) => <th key={h} scope="col" className="py-1.5 pr-4 font-normal">{h}</th>)}</tr>
            </thead>
            <tbody className="tabular-nums">
              {dados.map((d) => (
                <tr key={d.Mes} className="border-t">
                  <th scope="row" className="py-1.5 pr-4 font-normal">{nomeMes(d.Mes, 'long')}</th>
                  <td className="pr-4">{d.Pedidos}</td>
                  <td className="pr-4">{formatBRL(d.Bruto)}</td>
                  <td className="pr-4">{formatBRL(d.Estornado)}</td>
                  <td>{formatBRL(d.receita)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </section>
  )
}

export default function Sales() {
  const { config } = useConfig()
  const [chave, setChave] = useState('30')
  const [datas, setDatas] = useState(() => periodo('30'))
  const [status, setStatus] = useState<StatusPedido | ''>('')
  const [painel, setPainel] = useState<VendasPainel | null>(null)
  const [erro, setErro] = useState('')
  const [carregando, setCarregando] = useState(true)
  const [maisLoading, setMaisLoading] = useState(false)
  const consulta = useRef(0)

  const { de, ate } = datas
  const invalido = !!de && !!ate && de > ate
  const filtro: FiltroVendas = { de: de || undefined, ate: ate || undefined, status: status || undefined }

  const carregar = useCallback(() => {
    if (invalido) return
    // Só a resposta da última consulta vale: trocar de filtro rápido não pode
    // mostrar os números do filtro anterior.
    const atual = ++consulta.current
    setCarregando(true)
    setErro('')
    listSales({ de: de || undefined, ate: ate || undefined, status: status || undefined })
      .then((p) => { if (atual === consulta.current) setPainel(p) })
      .catch((e) => { if (atual === consulta.current) setErro(apiError(e, 'Não foi possível carregar as vendas.')) })
      .finally(() => { if (atual === consulta.current) setCarregando(false) })
  }, [de, ate, status, invalido])
  useEffect(carregar, [carregar])

  const carregarMais = async () => {
    if (!painel) return
    const atual = consulta.current
    setMaisLoading(true)
    try {
      const p = await listSales(filtro, painel.pedidos.length)
      if (atual === consulta.current) {
        // Uma venda nova desloca as páginas: ignora as que já estão na lista.
        const vistos = new Set(painel.pedidos.map((v) => v.ID))
        setPainel({ ...painel, total: p.total, pedidos: [...painel.pedidos, ...p.pedidos.filter((v) => !vistos.has(v.ID))] })
      }
    } catch (e) {
      toast.error(apiError(e, 'Não foi possível carregar mais vendas.'))
    } finally {
      setMaisLoading(false)
    }
  }

  const escolherPeriodo = (valor: string) => {
    setChave(valor)
    if (valor !== 'outro') setDatas(periodo(valor))
  }

  const r = painel?.resumo

  return (
    <Layout>
      <div className="mx-auto max-w-5xl space-y-6">
        <PageHeader
          title="Financeiro"
          description="Vendas dos seus álbuns, taxas e estornos."
          actions={
            painel && painel.total > 0 && !invalido ? (
              <Button variant="outline" asChild>
                <a href={exportSalesUrl(filtro)} download><Download aria-hidden="true" />Exportar CSV</a>
              </Button>
            ) : undefined
          }
        />

        <div className="space-y-3">
          <div className="flex flex-wrap gap-2" role="group" aria-label="Período">
            {PERIODOS.map(({ valor, label }) => (
              <Button key={valor} size="sm" variant={chave === valor ? 'default' : 'outline'} aria-pressed={chave === valor} onClick={() => escolherPeriodo(valor)}>
                {label}
              </Button>
            ))}
          </div>
          {chave === 'outro' && (
            <div className="flex flex-wrap items-end gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="de">De</Label>
                <Input id="de" type="date" value={de ?? ''} max={ate} onChange={(e) => setDatas({ ...datas, de: e.target.value })} />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="ate">Até</Label>
                <Input id="ate" type="date" value={ate ?? ''} min={de} onChange={(e) => setDatas({ ...datas, ate: e.target.value })} />
              </div>
              {invalido && <p role="alert" className="pb-2.5 text-sm text-destructive">A data inicial deve ser anterior à final.</p>}
            </div>
          )}
        </div>

        {erro ? (
          <StateMessage
            icon={TriangleAlert}
            tone="error"
            title="Não foi possível carregar"
            description={erro}
            action={<Button onClick={carregar}>Tentar de novo</Button>}
          />
        ) : !painel || !r ? (
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {[0, 1, 2, 3, 4, 5].map((i) => <Skeleton key={i} className="h-24 rounded-xl" />)}
          </div>
        ) : (
          <div className={`space-y-6 transition-opacity ${carregando ? 'opacity-60' : ''}`} aria-busy={carregando}>
            {painel.duplicados.Quantidade > 0 && (
              <p className="rounded-lg border border-warning/30 bg-warning/10 px-4 py-3 text-sm text-warning">
                {plural(painel.duplicados.Quantidade, 'pagamento em duplicidade', 'pagamentos em duplicidade')},
                somando {formatBRL(painel.duplicados.Total)}. Devolva pelo painel do Mercado Pago; esse valor não entra
                nos totais abaixo.
              </p>
            )}
            {painel.sobrepostos.Pedidos.length > 0 && (
              <p className="rounded-lg border border-warning/30 bg-warning/10 px-4 py-3 text-sm text-warning">
                {formatBRL(painel.sobrepostos.Total)} em fotos que o cliente já tinha pago em outro pedido. Confira e devolva
                pelo painel do Mercado Pago; até lá, esse valor continua nos totais abaixo. Vendas:{' '}
                {painel.sobrepostos.Pedidos.map((id, i) => (
                  <span key={id}>
                    {i > 0 && ', '}
                    <Link to={`/sales/${id}`} className="font-medium underline">#{id}</Link>
                  </span>
                ))}
              </p>
            )}

            <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              <Valor
                titulo="Líquido recebido"
                valor={r.TotalLiquido}
                destaque
                nota={r.PedidosSemTaxa > 0
                  ? `Não inclui ${plural(r.PedidosSemTaxa, 'pedido')} (${formatBRL(r.TotalSemTaxa)} brutos) sem taxa informada`
                  : 'Depois das taxas e dos estornos'}
              />
              <Valor titulo="Vendas brutas" valor={r.TotalBruto} nota={plural(r.PedidosPagos + r.PedidosEstornados, 'pedido')} />
              <Valor
                titulo={config.modo === 'saas' ? 'Taxas e comissão' : 'Taxas do Mercado Pago'}
                valor={r.TotalTaxas}
                nota={r.PedidosSemTaxa > 0 ? `Parcial: ${plural(r.PedidosSemTaxa, 'pedido')} sem taxa informada` : 'Dos pedidos pagos'}
              />
              <Valor titulo="Estornado" valor={r.TotalEstornado} nota={plural(r.PedidosEstornados, 'pedido estornado', 'pedidos estornados')} />
              <Valor titulo="Aguardando pagamento" valor={r.TotalPendente} nota={plural(r.PedidosPendentes, 'pedido')} />
              <Valor titulo="Ticket médio" valor={r.TicketMedio} nota="Por venda, sem os pedidos gratuitos" />
            </dl>
            <p className="text-xs text-muted-foreground">
              O período usa a data do pagamento ou, se ainda não foi pago, a do pedido, em horário de Brasília.
              Um estorno conta no período da venda original.
            </p>

            {painel.por_mes.length > 0 && (
              <div className="grid gap-6 lg:grid-cols-3">
                <div className="min-w-0 lg:col-span-2"><ReceitaMensal meses={painel.por_mes} /></div>
                <section className="rounded-xl border bg-card p-5">
                  <h2 className="font-display text-lg">Álbuns que mais venderam</h2>
                  {painel.top_albuns.length === 0 ? (
                    <p className="mt-3 text-sm text-muted-foreground">Nenhuma receita no período.</p>
                  ) : (
                    <ol className="mt-3 divide-y">
                      {painel.top_albuns.map((a) => (
                        <li key={a.IDAlbum} className="flex items-baseline justify-between gap-3 py-2.5 text-sm">
                          <span className="min-w-0">
                            <span className="block truncate">{a.AlbumTitulo}</span>
                            <span className="text-xs text-muted-foreground">{plural(a.Pedidos, 'pedido')}</span>
                          </span>
                          <span className="shrink-0 tabular-nums">{formatBRL(a.Total)}</span>
                        </li>
                      ))}
                    </ol>
                  )}
                </section>
              </div>
            )}

            <section className="space-y-3">
              <h2 className="font-display text-lg">Pedidos</h2>
              <div className="flex flex-wrap gap-2" role="group" aria-label="Filtrar pedidos por status">
                {FILTROS_STATUS.map(({ valor, label }) => (
                  <Button key={valor} size="sm" variant={status === valor ? 'default' : 'outline'} aria-pressed={status === valor} onClick={() => setStatus(valor)}>
                    {label}
                  </Button>
                ))}
              </div>
              {painel.pedidos.length === 0 ? (
                <StateMessage
                  icon={ShoppingBag}
                  title={status ? 'Nenhum pedido com esse status' : 'Nenhuma venda no período'}
                  description="Mude o período ou o status para ver outros pedidos."
                />
              ) : (
                <>
                  <ul className="divide-y rounded-xl border bg-card">
                    {painel.pedidos.map((v) => (
                      <li key={v.ID}>
                        <Link to={`/sales/${v.ID}`} className="flex items-center gap-4 px-4 py-3 transition-colors hover:bg-accent">
                          <div className="min-w-0 flex-1">
                            <p className="truncate font-medium">{v.AlbumTitulo}</p>
                            <p className="truncate text-sm text-muted-foreground">{v.ClienteNome} · {v.ClienteEmail}</p>
                            <p className="text-xs text-muted-foreground">
                              #{v.ID} · {plural(v.TotalFotos, 'foto')} · {formatData(v.CriadoEm)}
                              {v.Metodo && ` · ${nomeMetodo(v.Metodo)}`}
                            </p>
                          </div>
                          <div className="flex shrink-0 flex-col items-end gap-1">
                            <span className="font-semibold tabular-nums">{formatBRL(v.ValorTotal)}</span>
                            {v.Status === 'pago' && (
                              <span className="text-xs tabular-nums text-muted-foreground">
                                {v.ValorLiquido ? `líquido ${formatBRL(v.ValorLiquido)}` : 'taxa não informada'}
                              </span>
                            )}
                            <Badge variant={STATUS_PEDIDO[v.Status].variant}>{STATUS_PEDIDO[v.Status].label}</Badge>
                          </div>
                        </Link>
                      </li>
                    ))}
                  </ul>
                  {painel.pedidos.length < painel.total && (
                    <div className="text-center">
                      <Button variant="outline" onClick={carregarMais} disabled={maisLoading}>
                        {maisLoading ? 'Carregando…' : `Carregar mais (${painel.total - painel.pedidos.length})`}
                      </Button>
                    </div>
                  )}
                </>
              )}
            </section>
          </div>
        )}
      </div>
    </Layout>
  )
}
