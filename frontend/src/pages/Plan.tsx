import { useCallback, useEffect, useState } from 'react'
import { Navigate, useSearchParams } from 'react-router-dom'
import { CheckCircle2, CloudOff, Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import { cancelSubscription, connectMP, disconnectMP, getPlan, subscribe } from '@/api/plan'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import StateMessage from '@/components/StateMessage'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { useAuth } from '@/context/AuthContext'
import { useConfig } from '@/context/ConfigContext'
import { apiError, formatBRL } from '@/lib/format'
import { preAbrirAba, concluirAba, cancelarAba } from '@/lib/redirect'
import { formatData } from '@/lib/pedidos'
import { formatArmazenamento, formatBytes, formatTaxa } from '@/lib/planos'
import type { Plano, PlanoInfo } from '@/types'

const CONEXAO: Record<string, [ok: boolean, texto: string]> = {
  ok: [true, 'Conta do Mercado Pago conectada'],
  cancelada: [false, 'A conexão foi cancelada'],
  vencida: [false, 'O pedido de conexão venceu. Tente conectar de novo.'],
  erro: [false, 'Não foi possível conectar a conta. Tente de novo.'],
}

function Confirmar({ botao, titulo, texto, acao, onConfirm }: { botao: string; titulo: string; texto: string; acao: string; onConfirm: () => Promise<void> }) {
  const [aberto, setAberto] = useState(false)
  const [indo, setIndo] = useState(false)
  return (
    <Dialog open={aberto} onOpenChange={setAberto}>
      <DialogTrigger asChild><Button variant="outline" size="sm">{botao}</Button></DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{titulo}</DialogTitle>
          <DialogDescription>{texto}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => setAberto(false)} disabled={indo}>Voltar</Button>
          <Button
            variant="destructive"
            disabled={indo}
            onClick={async () => { setIndo(true); await onConfirm(); setIndo(false); setAberto(false) }}
          >
            {indo && <Loader2 className="animate-spin" />}{acao}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function Uso({ titulo, usado, limite, proporcao }: { titulo: string; usado: string; limite: string; proporcao: number | null }) {
  return (
    <div>
      <div className="flex justify-between gap-3 text-sm">
        <span>{titulo}</span>
        <span className="tabular-nums text-muted-foreground">{usado} de {limite}</span>
      </div>
      {proporcao !== null && (
        <div className="mt-2 h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label={titulo} aria-valuenow={Math.round(proporcao * 100)} aria-valuemin={0} aria-valuemax={100}>
          <div className={`h-full ${proporcao >= 0.9 ? 'bg-warning' : 'bg-primary'}`} style={{ width: `${Math.min(100, proporcao * 100)}%` }} />
        </div>
      )}
    </div>
  )
}

function CartaoPlano({ nome, preco, plano, atual, children }: { nome: string; preco: string; plano: Plano; atual: boolean; children?: React.ReactNode }) {
  return (
    <div className={`flex flex-col gap-4 rounded-xl border bg-card p-5 ${atual ? 'border-primary' : ''}`}>
      <div className="flex items-start justify-between gap-3">
        <h3 className="font-display text-xl">{nome}</h3>
        {atual && <Badge>Seu plano</Badge>}
      </div>
      <p className="text-2xl font-semibold tabular-nums">{preco}</p>
      <dl className="space-y-2 text-sm">
        {([
          ['Álbuns', plano.max_albuns === 0 ? 'Sem limite' : String(plano.max_albuns)],
          ['Armazenamento', formatArmazenamento(plano.armazenamento_mb)],
          ['Comissão por venda', formatTaxa(plano)],
        ] as const).map(([k, v]) => (
          <div key={k} className="flex justify-between gap-4">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="text-right font-medium">{v}</dd>
          </div>
        ))}
      </dl>
      {children}
    </div>
  )
}

export default function Plan() {
  const { user } = useAuth()
  const { config } = useConfig()
  const [params, setParams] = useSearchParams()
  const [info, setInfo] = useState<PlanoInfo | null>(null)
  const [erro, setErro] = useState(false)
  const [email, setEmail] = useState(user?.email ?? '')
  const [indo, setIndo] = useState<'conta' | 'assinatura' | null>(null)
  const permitido = config.modo === 'saas' && user?.tipo === 'fotografo'

  const carregar = useCallback(() => {
    if (!permitido) return Promise.resolve()
    setErro(false)
    return getPlan().then(setInfo).catch(() => setErro(true))
  }, [permitido])
  useEffect(() => { carregar() }, [carregar])

  const conexao = params.get('conexao')
  useEffect(() => {
    const r = conexao ? CONEXAO[conexao] : undefined
    if (!r) return
    if (r[0]) toast.success(r[1], { id: 'conexao' })
    else toast.error(r[1], { id: 'conexao' })
    setParams({}, { replace: true })
  }, [conexao, setParams])

  if (!permitido) return <Navigate to="/dashboard" replace />

  // Abre o Mercado Pago em nova aba, para a pessoa voltar facilmente ao site.
  const sair = async (tipo: 'conta' | 'assinatura', endereco: () => Promise<string>) => {
    setIndo(tipo)
    const aba = preAbrirAba()
    try {
      concluirAba(aba, await endereco())
    } catch (e) {
      cancelarAba(aba)
      toast.error(apiError(e, 'Não foi possível abrir o Mercado Pago. Tente de novo.'))
    } finally {
      setIndo(null)
    }
  }
  const agir = async (acao: () => Promise<unknown>, ok: string) => {
    try {
      await acao()
      toast.success(ok)
      await carregar()
    } catch (e) {
      toast.error(apiError(e, 'Não foi possível concluir. Tente de novo.'))
    }
  }

  const a = info?.assinatura
  const ativa = a?.status === 'authorized' || a?.status === 'paused'
  const conectar = (texto: string) => (
    <Button disabled={!info?.conexao_permitida || indo !== null} onClick={() => sair('conta', async () => (await connectMP()).url)}>
      {indo === 'conta' && <Loader2 className="animate-spin" />}{texto}
    </Button>
  )

  return (
    <Layout>
      <div className="mx-auto max-w-4xl space-y-8">
        <PageHeader title="Plano e recebimento" description="Onde suas vendas caem, seus limites e sua assinatura." />

        {erro && (
          <StateMessage tone="error" icon={CloudOff} title="Não foi possível carregar o plano" action={<Button variant="outline" onClick={carregar}>Tentar de novo</Button>} />
        )}
        {!erro && !info && <><Skeleton className="h-40 rounded-xl" /><Skeleton className="h-64 rounded-xl" /></>}

        {!erro && info && (
          <>
            <section className="space-y-4 rounded-xl border bg-card p-5">
              <h2 className="font-display text-xl">Conta que recebe suas vendas</h2>
              {info.conta && !info.conta.erro ? (
                <>
                  <p className="flex items-start gap-2 text-sm">
                    <CheckCircle2 aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-success" />
                    <span>
                      Conta {info.conta.mp_user_id} do Mercado Pago, conectada em {formatData(info.conta.conectada_em)}.
                      Cada venda cai direto nela, já com a comissão descontada.
                    </span>
                  </p>
                  <div className="flex flex-wrap gap-2">
                    <Confirmar
                      botao="Desconectar"
                      titulo="Desconectar a conta?"
                      texto="Suas vendas ficam pausadas até você conectar uma conta de novo. O que já foi vendido não muda."
                      acao="Desconectar"
                      onConfirm={() => agir(disconnectMP, 'Conta desconectada')}
                    />
                  </div>
                </>
              ) : (
                <>
                  <p className="text-sm text-muted-foreground">
                    {info.conta
                      ? 'O Mercado Pago recusou a conexão atual. Suas vendas estão pausadas até você conectar de novo.'
                      : 'Conecte sua conta do Mercado Pago para começar a vender. O dinheiro de cada venda vai direto para ela.'}
                  </p>
                  {conectar(info.conta ? 'Reconectar conta' : 'Conectar Mercado Pago')}
                  {!info.conexao_permitida && (
                    <p className="text-sm text-warning">A plataforma ainda não ativou essa conexão. Fale com o suporte.</p>
                  )}
                </>
              )}
            </section>

            <section className="space-y-4 rounded-xl border bg-card p-5">
              <h2 className="font-display text-xl">Seu uso</h2>
              <Uso
                titulo="Álbuns"
                usado={String(info.uso.albuns)}
                limite={info.plano.max_albuns === 0 ? 'sem limite' : String(info.plano.max_albuns)}
                proporcao={info.plano.max_albuns === 0 ? null : info.uso.albuns / info.plano.max_albuns}
              />
              <Uso
                titulo="Armazenamento"
                usado={formatBytes(info.uso.bytes)}
                limite={formatArmazenamento(info.plano.armazenamento_mb).toLowerCase().replace(/ ([kmgt])b$/, (_, u) => ` ${u.toUpperCase()}B`)}
                proporcao={info.plano.armazenamento_mb === 0 ? null : info.uso.bytes / (info.plano.armazenamento_mb * 1024 * 1024)}
              />
              <p className="text-xs text-muted-foreground">
                As fotos de um álbum excluído ainda ocupam espaço por 7 dias. As que alguém comprou ficam guardadas.
              </p>
            </section>

            <section className="space-y-4">
              <h2 className="font-display text-xl">Planos</h2>
              <div className="grid gap-4 md:grid-cols-2">
                <CartaoPlano nome="Gratuito" preco="R$ 0" plano={info.gratis} atual={!info.premium} />
                <CartaoPlano nome="Premium" preco={`${formatBRL(info.premium_preco)} por mês`} plano={info.plano_premium} atual={info.premium}>
                  {ativa ? (
                    <div className="space-y-3 text-sm">
                      <p className="text-muted-foreground">
                        Assinatura de {formatBRL(a.valor)} por mês
                        {a.status === 'paused' ? ', pausada no Mercado Pago.' : a.proxima_cobranca ? `, próxima cobrança em ${formatData(a.proxima_cobranca)}.` : '.'}
                      </p>
                      <Confirmar
                        botao="Cancelar assinatura"
                        titulo="Cancelar a assinatura?"
                        texto="Não haverá novas cobranças, e o premium vale até o fim do mês já pago. Depois disso, seus álbuns continuam no ar, com a comissão do plano gratuito, mas você não cria outros acima do limite."
                        acao="Cancelar assinatura"
                        onConfirm={() => agir(cancelSubscription, 'Assinatura cancelada')}
                      />
                    </div>
                  ) : (
                    <>
                      {info.premium && a?.paga_ate && (
                        <p className="text-sm text-muted-foreground">Assinatura cancelada. O premium vale até {formatData(a.paga_ate)}.</p>
                      )}
                      {info.premium_a_venda ? (
                        <form
                          className="mt-auto space-y-3"
                          onSubmit={(e) => { e.preventDefault(); sair('assinatura', async () => (await subscribe(email)).init_point) }}
                        >
                          <div className="space-y-2">
                            <Label htmlFor="mp-email">E-mail da sua conta no Mercado Pago</Label>
                            <Input id="mp-email" type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
                          </div>
                          <Button type="submit" className="w-full" disabled={indo !== null}>
                            {indo === 'assinatura' && <Loader2 className="animate-spin" />}Assinar premium
                          </Button>
                          {a?.status === 'pending' && a.link && (
                            <p className="text-xs text-muted-foreground">
                              Você começou uma assinatura e não concluiu.{' '}
                              <a href={a.link} className="text-primary underline-offset-4 hover:underline">Continuar no Mercado Pago</a>
                            </p>
                          )}
                        </form>
                      ) : (
                        !info.premium && <p className="text-sm text-muted-foreground">O plano premium não está à venda no momento.</p>
                      )}
                    </>
                  )}
                </CartaoPlano>
              </div>
              <p className="text-xs text-muted-foreground">
                A comissão nunca passa da metade do valor da venda. A tarifa do Mercado Pago é cobrada à parte, por ele.
              </p>
            </section>
          </>
        )}
      </div>
    </Layout>
  )
}
