import { useEffect, useState } from 'react'
import { CheckCircle2, CircleAlert, CloudOff } from 'lucide-react'
import { getSummary } from '@/api/admin'
import StateMessage from '@/components/StateMessage'
import { Skeleton } from '@/components/ui/skeleton'
import { useConfig } from '@/context/ConfigContext'
import { formatBRL } from '@/lib/format'
import { plural } from '@/lib/pedidos'
import { formatBytes } from '@/lib/planos'
import type { ResumoAdmin } from '@/types'

export default function Resumo() {
  const { config } = useConfig()
  const saas = config.modo === 'saas'
  const [r, setR] = useState<ResumoAdmin | null>(null)
  const [erro, setErro] = useState(false)
  useEffect(() => { getSummary().then(setR).catch(() => setErro(true)) }, [])

  if (erro) return <StateMessage tone="error" icon={CloudOff} title="Não foi possível carregar o resumo" />
  if (!r) return <Skeleton className="h-72 rounded-xl" />
  const n = r.numeros
  const numeros: [string, string, string?][] = [
    ['Vendas em 30 dias', formatBRL(n.vendas_30_dias), plural(n.pedidos_30_dias, 'pedido')],
    ...(saas ? [
      ['Comissão em 30 dias', formatBRL(n.comissao_30_dias), `${formatBRL(n.comissao_total)} no total`],
      ['Assinaturas', formatBRL(n.receita_mensal), `por mês, ${plural(n.assinantes, 'assinante')}`],
      ['Fotógrafos', String(n.fotografos), `${n.fotografos_conectados} com conta para receber`],
    ] as [string, string, string][] : []),
    ['Clientes', String(n.clientes)],
    ['Álbuns', String(n.albuns), plural(n.fotos, 'foto')],
    ['Armazenamento', formatBytes(n.bytes)],
  ]
  const i = r.integracoes
  const itens: [boolean, string, string][] = [
    [i.pagamentos, 'Mercado Pago', i.pagamentos ? (i.simulador ? 'Usando o simulador, sem dinheiro real' : i.modo_teste ? 'Em modo de teste' : 'Recebendo pagamentos') : 'Preencha MP_ACCESS_TOKEN no .env'],
    ...(saas ? [[i.split, 'Divisão das vendas', i.split ? 'Fotógrafos podem conectar a conta deles' : 'Preencha MP_CLIENT_ID e MP_CLIENT_SECRET no .env. Sem isso, nenhum fotógrafo consegue vender'] as [boolean, string, string]] : []),
    [i.webhook, 'Assinatura dos avisos do Mercado Pago', i.webhook ? 'Avisos são conferidos' : 'Preencha MP_WEBHOOK_SECRET no .env'],
    [i.url_publica, 'Endereço público', i.url_publica ? 'O Mercado Pago consegue avisar o site' : 'API_URL precisa ser um endereço https público'],
    [i.email, 'E-mail', i.email ? 'Convites e senhas são enviados' : 'Preencha os dados de SMTP no .env'],
    [i.rosto, 'Busca por rosto', i.rosto ? 'Serviço ligado' : 'Serviço desligado'],
  ]
  return (
    <div className="space-y-8">
      <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {numeros.map(([titulo, valor, nota]) => (
          <div key={titulo} className="rounded-xl border bg-card p-4">
            <dt className="text-sm text-muted-foreground">{titulo}</dt>
            <dd className="mt-1 text-xl font-semibold tabular-nums">{valor}</dd>
            {nota && <dd className="mt-1 text-xs text-muted-foreground">{nota}</dd>}
          </div>
        ))}
      </dl>
      <section className="space-y-3">
        <h2 className="font-display text-xl">Configuração do servidor</h2>
        <ul className="divide-y rounded-xl border bg-card">
          {itens.map(([ok, nome, texto]) => (
            <li key={nome} className="flex items-start gap-3 px-4 py-3 text-sm">
              {ok
                ? <CheckCircle2 aria-label="Pronto" className="mt-0.5 h-4 w-4 shrink-0 text-success" />
                : <CircleAlert aria-label="Falta configurar" className="mt-0.5 h-4 w-4 shrink-0 text-warning" />}
              <span><span className="font-medium">{nome}</span><br /><span className="text-muted-foreground">{texto}</span></span>
            </li>
          ))}
        </ul>
        <dl className="space-y-1 text-xs text-muted-foreground">
          {saas && <div><dt className="inline">Endereço de redirecionamento para cadastrar no Mercado Pago: </dt><dd className="inline break-all font-mono text-foreground">{r.retorno_oauth}</dd></div>}
          <div><dt className="inline">Endereço dos avisos (webhook): </dt><dd className="inline break-all font-mono text-foreground">{r.webhook_url}</dd></div>
        </dl>
      </section>
    </div>
  )
}
