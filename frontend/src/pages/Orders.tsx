import { useCallback, useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { ChevronRight, ImageIcon, Package } from 'lucide-react'
import { listMyOrders } from '@/api/orders'
import type { PedidoResumo } from '@/types'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import SkeletonImage from '@/components/SkeletonImage'
import StateMessage from '@/components/StateMessage'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { apiError, formatBRL } from '@/lib/format'
import { FILTROS_STATUS, STATUS_PEDIDO, formatData, plural } from '@/lib/pedidos'

export default function Orders() {
  const [pedidos, setPedidos] = useState<PedidoResumo[] | null>(null)
  const [erro, setErro] = useState('')
  const [searchParams, setSearchParams] = useSearchParams()
  const filtro = searchParams.get('status') ?? ''

  const carregar = useCallback(() => {
    setErro('')
    listMyOrders()
      .then(setPedidos)
      .catch((e) => setErro(apiError(e, 'Não foi possível carregar os pedidos.')))
  }, [])
  useEffect(carregar, [carregar])

  const visiveis = pedidos?.filter((p) => !filtro || p.Status === filtro) ?? []

  return (
    <Layout>
      <div className="mx-auto max-w-3xl space-y-6">
        <PageHeader title="Pedidos e pagamentos" description="Pague pedidos em aberto e baixe as fotos que você comprou." />

        {erro ? (
          <StateMessage
            icon={Package}
            tone="error"
            title="Não foi possível carregar"
            description={erro}
            action={<Button onClick={carregar}>Tentar de novo</Button>}
          />
        ) : pedidos === null ? (
          <div className="space-y-3">
            {[0, 1, 2].map((i) => <Skeleton key={i} className="h-24 w-full rounded-xl" />)}
          </div>
        ) : pedidos.length === 0 ? (
          <StateMessage
            icon={Package}
            title="Nenhum pedido ainda"
            description="Quando você comprar fotos, elas aparecem aqui."
            action={<Button asChild><Link to="/discover">Descobrir álbuns</Link></Button>}
          />
        ) : (
          <>
            <div className="flex flex-wrap gap-2" role="group" aria-label="Filtrar por status">
              {FILTROS_STATUS.map(({ valor, label }) => {
                const n = valor ? pedidos.filter((p) => p.Status === valor).length : pedidos.length
                if (valor && n === 0 && filtro !== valor) return null
                return (
                  <Button
                    key={valor}
                    size="sm"
                    variant={filtro === valor ? 'default' : 'outline'}
                    aria-pressed={filtro === valor}
                    onClick={() => setSearchParams(valor ? { status: valor } : {}, { replace: true })}
                  >
                    {label} <span className="tabular-nums">({n})</span>
                  </Button>
                )
              })}
            </div>

            {visiveis.length === 0 && <StateMessage icon={Package} title="Nenhum pedido com esse status" />}

            <ul className="space-y-3">
              {visiveis.map((p) => (
                <li key={p.ID}>
                  <Link
                    to={`/orders/${p.ID}`}
                    className="flex items-center gap-4 rounded-xl border bg-card p-3 transition-colors hover:bg-accent"
                  >
                    <div className="h-16 w-16 shrink-0 overflow-hidden rounded-lg bg-muted">
                      {p.CapaUrl?.Valid ? (
                        <SkeletonImage src={p.CapaUrl.String} alt="" className="object-cover" />
                      ) : (
                        <div className="flex h-full w-full items-center justify-center text-muted-foreground">
                          <ImageIcon className="h-5 w-5" aria-hidden="true" />
                        </div>
                      )}
                    </div>
                    <div className="min-w-0 flex-1">
                      <p className="truncate font-medium">{p.AlbumTitulo}</p>
                      <p className="text-sm text-muted-foreground">
                        Pedido #{p.ID} · {plural(p.TotalFotos, 'foto')} · {formatData(p.CriadoEm)}
                      </p>
                      {(p.Status === 'pendente' || p.Status === 'falhou') && (
                        <p className="text-sm text-primary">Continuar pagamento</p>
                      )}
                    </div>
                    <div className="flex shrink-0 flex-col items-end gap-1.5">
                      <span className="font-semibold tabular-nums">{formatBRL(p.ValorTotal)}</span>
                      <Badge variant={STATUS_PEDIDO[p.Status].variant}>{STATUS_PEDIDO[p.Status].label}</Badge>
                    </div>
                    <ChevronRight className="hidden h-4 w-4 shrink-0 text-muted-foreground sm:block" aria-hidden="true" />
                  </Link>
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
    </Layout>
  )
}
