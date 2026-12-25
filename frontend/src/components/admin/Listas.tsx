import { useCallback, useEffect, useRef, useState } from 'react'
import { CloudOff, History, ShoppingBag, UserX } from 'lucide-react'
import { toast } from 'sonner'
import { listAudit, listOrders, listUsers, updateUser } from '@/api/admin'
import SearchInput from '@/components/SearchInput'
import StateMessage from '@/components/StateMessage'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { useConfig } from '@/context/ConfigContext'
import { apiError, formatBRL } from '@/lib/format'
import { STATUS_PEDIDO, formatData, plural } from '@/lib/pedidos'
import { formatBytes } from '@/lib/planos'
import type { UsuarioAdmin } from '@/types'

/** Lista paginada; muda de consulta sem misturar respostas atrasadas. */
function usePaginas<T>(buscar: (offset: number) => Promise<{ itens: T[]; total: number }>) {
  const [dados, setDados] = useState<{ itens: T[]; total: number } | null>(null)
  const [erro, setErro] = useState(false)
  const vez = useRef(0)
  const carregar = useCallback((offset = 0) => {
    const atual = ++vez.current
    setErro(false)
    buscar(offset)
      .then((r) => {
        if (atual !== vez.current) return
        setDados((d) => (offset && d ? { total: r.total, itens: [...d.itens, ...r.itens] } : r))
      })
      .catch(() => { if (atual === vez.current) setErro(true) })
  }, [buscar])
  useEffect(() => carregar(), [carregar])
  const mais = dados && dados.itens.length < dados.total && (
    <div className="text-center"><Button variant="outline" onClick={() => carregar(dados.itens.length)}>Carregar mais</Button></div>
  )
  return { dados, erro, carregar, mais }
}

const falha = <StateMessage tone="error" icon={CloudOff} title="Não foi possível carregar a lista" />
const TIPOS = [['', 'Todos'], ['fotografo', 'Fotógrafos'], ['cliente', 'Clientes'], ['admin', 'Administradores']] as const
const NOME_TIPO = { fotografo: 'Fotógrafo', cliente: 'Cliente', admin: 'Administrador' }

export function Usuarios() {
  const { config } = useConfig()
  const saas = config.modo === 'saas'
  const [busca, setBusca] = useState('')
  const [termo, setTermo] = useState('')
  const [tipo, setTipo] = useState('')
  const [aberto, setAberto] = useState<UsuarioAdmin | null>(null)
  const [salvando, setSalvando] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setTermo(busca), 300)
    return () => clearTimeout(t)
  }, [busca])
  const buscar = useCallback((o: number) => listUsers(termo, tipo, o).then((r) => ({ itens: r.usuarios, total: r.total })), [termo, tipo])
  const { dados, erro, carregar, mais } = usePaginas(buscar)

  const alterar = async (u: UsuarioAdmin, mudanca: Parameters<typeof updateUser>[1]) => {
    setSalvando(true)
    try {
      const { aviso } = await updateUser(u.id, mudanca)
      if (aviso) toast.warning(aviso, { duration: 15000 })
      else toast.success('Conta atualizada')
      setAberto(null)
      carregar()
    } catch (e) {
      toast.error(apiError(e, 'Não foi possível alterar a conta.'))
    } finally {
      setSalvando(false)
    }
  }
  const cortesia = !!aberto?.cortesia_ate && new Date(aberto.cortesia_ate) > new Date()

  return (
    <div className="space-y-4">
      <SearchInput className="max-w-sm" label="Buscar usuários" placeholder="Nome ou e-mail" value={busca} onChange={setBusca} />
      <div className="flex flex-wrap gap-2" role="group" aria-label="Tipo de conta">
        {TIPOS.map(([v, l]) => <Button key={v} size="sm" variant={tipo === v ? 'default' : 'outline'} aria-pressed={tipo === v} onClick={() => setTipo(v)}>{l}</Button>)}
      </div>
      {erro ? falha : !dados ? <Skeleton className="h-64 rounded-xl" /> : dados.itens.length === 0 ? <StateMessage icon={UserX} title="Nenhuma conta encontrada" /> : (
        <>
          <ul className="divide-y rounded-xl border bg-card">
            {dados.itens.map((u) => (
              <li key={u.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                <div className="min-w-0 flex-1 basis-48">
                  <p className="truncate font-medium">{u.nome}</p>
                  <p className="truncate text-sm text-muted-foreground">{u.email}</p>
                  <p className="text-xs text-muted-foreground">
                    {NOME_TIPO[u.tipo]} · desde {formatData(u.criado_em)}
                    {u.tipo !== 'cliente' && ` · ${plural(u.albuns, 'álbum', 'álbuns')} · ${formatBytes(u.bytes)}`}
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {!u.ativo && <Badge variant="destructive">Bloqueada</Badge>}
                  {saas && (u.assinante || (u.cortesia_ate && new Date(u.cortesia_ate) > new Date())) && <Badge>Premium</Badge>}
                  {saas && u.tipo === 'fotografo' && !u.conectado && <Badge variant="warning">Sem conta para receber</Badge>}
                  {u.tipo !== 'admin' && <Button size="sm" variant="outline" onClick={() => setAberto(u)}>Gerenciar<span className="sr-only"> {u.nome}</span></Button>}
                </div>
              </li>
            ))}
          </ul>
          {mais}
        </>
      )}
      <Dialog open={!!aberto} onOpenChange={(o) => !o && setAberto(null)}>
        <DialogContent className="sm:max-w-md">
          {aberto && (
            <>
              <DialogHeader>
                <DialogTitle className="break-words">{aberto.nome}</DialogTitle>
                <DialogDescription className="break-all">{aberto.email}</DialogDescription>
              </DialogHeader>
              <div className="space-y-4 text-sm">
                {saas && aberto.tipo === 'fotografo' && (
                  <div className="space-y-2">
                    <p>{cortesia ? `Premium de cortesia até ${formatData(aberto.cortesia_ate)}.` : 'Dar premium sem cobrança por:'}</p>
                    <div className="flex flex-wrap gap-2">
                      {[1, 6, 12].map((m) => <Button key={m} size="sm" variant="outline" disabled={salvando} onClick={() => alterar(aberto, { cortesia_meses: m })}>{plural(m, 'mês', 'meses')}</Button>)}
                      {cortesia && <Button size="sm" variant="ghost" disabled={salvando} onClick={() => alterar(aberto, { cortesia_meses: 0 })}>Retirar</Button>}
                    </div>
                  </div>
                )}
                <div className="space-y-2">
                  <p>Tipo de conta: {NOME_TIPO[aberto.tipo].toLowerCase()}.</p>
                  <Button size="sm" variant="outline" disabled={salvando} onClick={() => alterar(aberto, { tipo: aberto.tipo === 'cliente' ? 'fotografo' : 'cliente' })}>
                    Transformar em {aberto.tipo === 'cliente' ? 'fotógrafo' : 'cliente'}
                  </Button>
                </div>
                <p className="text-muted-foreground">
                  {aberto.ativo
                    ? 'Bloquear encerra o acesso na hora, tira os álbuns públicos do ar e cancela a assinatura.'
                    : 'Desbloquear devolve o acesso e os álbuns. Uma assinatura cancelada não volta sozinha.'}
                </p>
              </div>
              <DialogFooter>
                <Button variant={aberto.ativo ? 'destructive' : 'default'} disabled={salvando} onClick={() => alterar(aberto, { ativo: !aberto.ativo })}>
                  {aberto.ativo ? 'Bloquear conta' : 'Desbloquear conta'}
                </Button>
              </DialogFooter>
            </>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}

export function Pedidos() {
  const buscar = useCallback((o: number) => listOrders(o).then((r) => ({ itens: r.pedidos, total: r.total })), [])
  const { dados, erro, mais } = usePaginas(buscar)
  if (erro) return falha
  if (!dados) return <Skeleton className="h-64 rounded-xl" />
  if (dados.itens.length === 0) return <StateMessage icon={ShoppingBag} title="Nenhum pedido ainda" />
  return (
    <div className="space-y-4">
      <ul className="divide-y rounded-xl border bg-card">
        {dados.itens.map((p) => (
          <li key={p.id} className="flex items-center gap-4 px-4 py-3">
            <div className="min-w-0 flex-1">
              <p className="truncate font-medium">{p.album}</p>
              <p className="truncate text-sm text-muted-foreground">{p.cliente} comprou de {p.fotografo}</p>
              <p className="text-xs text-muted-foreground">#{p.id} · {formatData(p.criado_em, true)}</p>
            </div>
            <div className="flex shrink-0 flex-col items-end gap-1">
              <span className="font-semibold tabular-nums">{formatBRL(p.total)}</span>
              {Number(p.comissao) > 0 && <span className="text-xs tabular-nums text-muted-foreground">comissão {formatBRL(p.comissao)}</span>}
              <Badge variant={STATUS_PEDIDO[p.status].variant}>{STATUS_PEDIDO[p.status].label}</Badge>
            </div>
          </li>
        ))}
      </ul>
      {mais}
    </div>
  )
}

export function Historico() {
  const [lista, setLista] = useState<Awaited<ReturnType<typeof listAudit>> | null>(null)
  const [erro, setErro] = useState(false)
  useEffect(() => { listAudit().then(setLista).catch(() => setErro(true)) }, [])
  if (erro) return falha
  if (!lista) return <Skeleton className="h-64 rounded-xl" />
  if (lista.length === 0) return <StateMessage icon={History} title="Nenhuma alteração registrada" />
  return (
    <ul className="divide-y rounded-xl border bg-card text-sm">
      {lista.map((x, i) => (
        <li key={i} className="px-4 py-3">
          <p className="break-words"><span className="capitalize">{x.acao}</span>: {x.detalhe}</p>
          <p className="text-xs text-muted-foreground">{x.admin} · {formatData(x.criado_em, true)}</p>
        </li>
      ))}
    </ul>
  )
}
