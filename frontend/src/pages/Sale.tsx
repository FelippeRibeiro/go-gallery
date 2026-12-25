import { useCallback, useEffect, useState } from 'react'
import { useParams, Link } from 'react-router-dom'
import { ArrowLeft, PackageX } from 'lucide-react'
import { getSale } from '@/api/sales'
import type { PagamentoVenda, VendaDetalhe } from '@/types'
import Layout from '@/components/Layout'
import SkeletonImage from '@/components/SkeletonImage'
import StateMessage from '@/components/StateMessage'
import { Badge, type BadgeProps } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { apiError, formatBRL } from '@/lib/format'
import { STATUS_PEDIDO, formatData, nomeMetodo, plural } from '@/lib/pedidos'

const STATUS_PAGAMENTO: Record<string, { label: string; variant: BadgeProps['variant'] }> = {
  approved: { label: 'Aprovado', variant: 'success' },
  pending: { label: 'Aguardando', variant: 'warning' },
  in_process: { label: 'Em análise', variant: 'warning' },
  authorized: { label: 'Autorizado', variant: 'warning' },
  in_mediation: { label: 'Em disputa', variant: 'warning' },
  rejected: { label: 'Recusado', variant: 'destructive' },
  cancelled: { label: 'Expirado ou cancelado', variant: 'secondary' },
  refunded: { label: 'Estornado', variant: 'secondary' },
  charged_back: { label: 'Chargeback', variant: 'destructive' },
}

function Pagamento({ p, comissao }: { p: PagamentoVenda; comissao: number }) {
  const status = STATUS_PAGAMENTO[p.status] ?? { label: p.status, variant: 'secondary' as const }
  const linhas: [string, string][] = [['Valor', formatBRL(p.valor_bruto)]]
  if (p.aprovado_em) {
    linhas.push([comissao > 0 ? 'Taxas e comissão' : 'Taxa do Mercado Pago', p.valor_taxa === null ? 'Não informada' : `− ${formatBRL(p.valor_taxa)}`])
    if (comissao > 0) linhas.push(['Comissão da plataforma, incluída acima', formatBRL(comissao)])
    linhas.push(['Líquido', p.valor_liquido === null ? 'Não informado' : formatBRL(p.valor_liquido)])
  }
  if (Number(p.valor_estornado) > 0) linhas.push(['Estornado', `− ${formatBRL(p.valor_estornado)}`])
  return (
    <li className="space-y-3 rounded-xl border bg-card p-4">
      <div className="flex items-start justify-between gap-3">
        <div>
          <p className="font-medium">{nomeMetodo(p.metodo) || 'Método não informado'}</p>
          <p className="text-sm text-muted-foreground">{formatData(p.aprovado_em ?? p.criado_em, true)}</p>
        </div>
        <Badge variant={status.variant}>{status.label}</Badge>
      </div>
      {p.duplicado && (
        <p className="text-sm text-warning">
          O cliente pagou este pedido mais de uma vez. Devolva este pagamento pelo painel do Mercado Pago.
        </p>
      )}
      <dl className="space-y-1 text-sm">
        {linhas.map(([nome, valor]) => (
          <div key={nome} className="flex justify-between gap-4">
            <dt className="text-muted-foreground">{nome}</dt>
            <dd className="tabular-nums">{valor}</dd>
          </div>
        ))}
      </dl>
    </li>
  )
}

export default function Sale() {
  const { id } = useParams<{ id: string }>()
  const [venda, setVenda] = useState<VendaDetalhe | null>(null)
  const [erro, setErro] = useState('')

  const carregar = useCallback(() => {
    setErro('')
    setVenda(null)
    getSale(Number(id))
      .then(setVenda)
      .catch((e) => setErro(apiError(e, 'Não foi possível carregar a venda.')))
  }, [id])
  useEffect(carregar, [carregar])

  if (!venda) {
    return (
      <Layout>
        <div className="mx-auto max-w-2xl space-y-4">
          {erro ? (
            <StateMessage
              icon={PackageX}
              tone="error"
              title="Não foi possível abrir a venda"
              description={erro}
              action={
                <>
                  <Button onClick={carregar}>Tentar de novo</Button>
                  <Button asChild variant="outline"><Link to="/sales">Voltar ao financeiro</Link></Button>
                </>
              }
            />
          ) : (
            <>
              <Skeleton className="h-8 w-1/3" />
              <Skeleton className="h-40 w-full rounded-xl" />
            </>
          )}
        </div>
      </Layout>
    )
  }

  const { pedido, album, cliente, fotos, pagamentos, valor_sobreposto } = venda
  const status = STATUS_PEDIDO[pedido.Status]

  return (
    <Layout>
      <div className="mx-auto max-w-2xl space-y-6">
        <div className="flex items-center gap-3">
          <Button variant="ghost" size="icon" asChild>
            <Link to="/sales" aria-label="Voltar ao financeiro"><ArrowLeft /></Link>
          </Button>
          <div className="min-w-0 flex-1">
            <h1 className="text-2xl">Venda #{pedido.ID}</h1>
            <Link to={`/albums/${album.ID}`} className="block truncate text-sm text-muted-foreground hover:text-primary hover:underline">
              {album.Titulo}
            </Link>
          </div>
          <Badge className="shrink-0" variant={status.variant}>{status.label}</Badge>
        </div>

        <section className="space-y-4 rounded-xl border bg-card p-5 sm:p-6">
          <div className="min-w-0">
            <p className="truncate font-medium">{cliente.nome}</p>
            {cliente.email && (
              <a href={`mailto:${cliente.email}`} className="block truncate text-sm text-muted-foreground hover:underline">
                {cliente.email}
              </a>
            )}
          </div>
          <div className="flex items-baseline justify-between gap-4 border-t pt-4">
            <p className="text-sm text-muted-foreground">
              {plural(fotos.length, 'foto')} · pedido em {formatData(pedido.CriadoEm, true)}
            </p>
            <p className="text-xl font-semibold tabular-nums">{formatBRL(pedido.ValorTotal)}</p>
          </div>
        </section>

        <section className="space-y-3">
          <h2 className="font-display text-lg">Pagamentos</h2>
          {Number(valor_sobreposto) > 0 && (
            <p className="rounded-lg border border-warning/30 bg-warning/10 px-4 py-3 text-sm text-warning">
              O cliente já tinha pago {formatBRL(valor_sobreposto)} deste pedido em outra compra das mesmas fotos. Devolva
              esse valor pelo painel do Mercado Pago.
            </p>
          )}
          {pagamentos.length > 0 ? (
            <ul className="space-y-3">{pagamentos.map((p, i) => <Pagamento key={i} p={p} comissao={Number(venda.taxa_plataforma)} />)}</ul>
          ) : (
            <p className="text-sm text-muted-foreground">
              {Number(pedido.ValorTotal) === 0
                ? 'Pedido gratuito, sem pagamento.'
                : pedido.Status === 'pago'
                  ? 'Este pedido foi pago antes de o sistema registrar os detalhes do pagamento.'
                  : 'O cliente ainda não iniciou um pagamento.'}
            </p>
          )}
        </section>

        {fotos.length > 0 && (
          <section className="space-y-3">
            <h2 className="font-display text-lg">Fotos do pedido</h2>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
              {fotos.map((f) => (
                <figure key={f.IDFotografia} className="overflow-hidden rounded-lg border">
                  <SkeletonImage
                    src={f.UrlBaixa}
                    alt={`Foto ${f.IDFotografia}`}
                    wrapperClassName="w-full aspect-square"
                    className="object-cover"
                    loading="lazy"
                  />
                  {!album.Lote && (
                    <figcaption className="px-2 py-1.5 text-xs tabular-nums text-muted-foreground">
                      {formatBRL(f.ValorUnitario)}
                    </figcaption>
                  )}
                </figure>
              ))}
            </div>
          </section>
        )}
      </div>
    </Layout>
  )
}
