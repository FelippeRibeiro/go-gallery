import { useCallback, useEffect, useRef, useState } from 'react'
import { useParams, Link, useNavigate, useLocation } from 'react-router-dom'
import {
  ArrowLeft, Calendar, Check, DollarSign, ImagePlus, Images,
  Loader2, Mail, Pencil, ShoppingCart, Users, X,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  DndContext,
  closestCenter,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  DragEndEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  rectSortingStrategy,
  sortableKeyboardCoordinates,
  useSortable,
  arrayMove,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import PublicOrAppLayout from '@/components/PublicOrAppLayout'
import PhotoGrid from '@/components/PhotoGrid'
import PhotoUpload from '@/components/PhotoUpload'
import InviteModal from '@/components/InviteModal'
import InvitesManager from '@/components/InvitesManager'
import Lightbox from '@/components/Lightbox'
import FaceGate from '@/components/FaceGate'
import SkeletonImage from '@/components/SkeletonImage'
import StateMessage from '@/components/StateMessage'
import { useAuth } from '@/context/AuthContext'
import { useAlbumSocket } from '@/hooks/useAlbumSocket'
import { formatEventDate } from '@/lib/dates'
import { apiError, formatBRL } from '@/lib/format'
import { getAlbum, getPublicAlbum, updateVisibility, deletePhoto, uploadCover, reorderPhotos } from '@/api/albums'
import { createOrder } from '@/api/orders'
import { unlockAlbumFaces } from '@/api/faces'
import { rotuloAcesso } from '@/lib/acesso'
import { selfieParaAlbum } from '@/lib/faceSession'
import { me, register } from '@/api/auth'
import type { Album, Foto, FotoPublica } from '@/types'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Label } from '@/components/ui/label'
import { Input } from '@/components/ui/input'
import {
  Dialog, DialogContent, DialogHeader, DialogFooter, DialogTitle, DialogDescription,
} from '@/components/ui/dialog'

function AlbumDetailSkeleton() {
  return (
    <div className="space-y-6">
      <div className="flex items-center gap-3">
        <Skeleton className="h-9 w-9 rounded-md" />
        <div className="space-y-2 flex-1">
          <Skeleton className="h-6 w-1/3" />
          <Skeleton className="h-4 w-1/4" />
        </div>
      </div>
      <Skeleton className="h-32 w-full rounded-xl" />
      <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 gap-3">
        {Array.from({ length: 10 }).map((_, i) => (
          <Skeleton key={i} className="aspect-square rounded-lg" />
        ))}
      </div>
    </div>
  )
}

// ─── Client view ──────────────────────────────────────────────────────────────

function ClientAlbumView({ album, fotos: allFotos, compradas, comprado, vendaDisponivel, authenticated, tokenRosto }: { album: Album; vendaDisponivel: boolean; fotos: FotoPublica[]; compradas: number[]; comprado: boolean; authenticated: boolean; tokenRosto?: string | null }) {
  const navigate = useNavigate()
  const { loginWith, login } = useAuth()
  // A busca por rosto manda as fotos já marcadas pelo estado da navegação, e não
  // pela URL: assim os ids não vão para links copiados nem para logs.
  const location = useLocation()
  const [selected, setSelected] = useState<Set<number>>(() => {
    if (!vendaDisponivel || album.Lote) return new Set()
    const pedidas = new Set((location.state as { selecionar?: number[] } | null)?.selecionar ?? [])
    return new Set(allFotos.filter((f) => pedidas.has(f.id) && !compradas.includes(f.id)).map((f) => f.id))
  })
  const [selectMode, setSelectMode] = useState(selected.size > 0)
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null)
  const [ordering, setOrdering] = useState(false)
  // Comprar exige conta: ao finalizar sem estar logado, abre um popup de cadastro
  // (nome, e-mail, senha) ou login, e a compra segue com a seleção preservada.
  const [authOpen, setAuthOpen] = useState(false)
  const [authModo, setAuthModo] = useState<'criar' | 'entrar'>('criar')
  const [authNome, setAuthNome] = useState('')
  const [authEmail, setAuthEmail] = useState('')
  const [authSenha, setAuthSenha] = useState('')
  const [authErr, setAuthErr] = useState('')
  const [authLoading, setAuthLoading] = useState(false)

  // Fotos já compradas continuam visíveis na lista, mas não podem ser
  // selecionadas novamente para uma nova compra.
  const compradasSet = new Set(compradas)
  const fotos = allFotos
  const lightboxPhotos = fotos.map(f => ({ id: f.id, url: f.url_baixa }))

  // Uma foto selecionada pode ser removida pelo fotógrafo enquanto a página está aberta.
  useEffect(() => {
    setSelected((prev) => {
      const next = new Set(allFotos.filter((f) => prev.has(f.id)).map((f) => f.id))
      return next.size === prev.size ? prev : next
    })
  }, [allFotos])

  const toggle = (id: number) =>
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  const handlePhotoClick = (foto: FotoPublica, index: number) => {
    if (!selectMode) {
      setLightboxIndex(index)
      return
    }
    if (compradasSet.has(foto.id)) {
      toast.info('Esta foto já foi comprada')
      return
    }
    toggle(foto.id)
  }

  const unitPrice = Number(album.ValorUnitarioFotografia) || 0
  const total = album.Lote
    ? Number(album.ValorAlbum)
    : selected.size * unitPrice

  // Fotos que ainda podem ser selecionadas (as já compradas ficam de fora).
  const selecionaveis = fotos.filter((f) => !compradasSet.has(f.id)).map((f) => f.id)
  const todasSelecionadas = selecionaveis.length > 0 && selecionaveis.every((id) => selected.has(id))
  const selecionarTodas = () => { setSelectMode(true); setSelected(new Set(selecionaveis)) }
  const limparSelecao = () => setSelected(new Set())

  const finalizar = async () => {
    setOrdering(true)
    try {
      const fotoIds = album.Lote ? [] : Array.from(selected)
      const result = await createOrder(album.ID, fotoIds, tokenRosto ?? undefined)
      toast.success(result.status === 'pago'
        ? 'Tudo certo! Suas fotos já estão liberadas.'
        : 'Pedido criado! Escolha a forma de pagamento.')
      // A escolha do método (PIX ou cartão) acontece na tela do pedido.
      navigate(`/orders/${result.pedido_id}`)
    } catch (e) {
      toast.error(apiError(e, 'Erro ao criar pedido'))
    } finally {
      setOrdering(false)
    }
  }

  // Sem conta: abre o popup de cadastro/login. Logado: segue direto.
  const handleFinalize = () => {
    if (!authenticated) {
      setAuthErr('')
      setAuthOpen(true)
      return
    }
    finalizar()
  }

  const concluirAuth = async () => {
    setAuthErr('')
    const email = authEmail.trim()
    if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) { setAuthErr('Informe um e-mail válido'); return }
    if (!authSenha) { setAuthErr('Informe sua senha'); return }
    if (authModo === 'criar' && authNome.trim() === '') { setAuthErr('Informe seu nome'); return }
    setAuthLoading(true)
    try {
      if (authModo === 'criar') {
        await register(authNome.trim(), email, authSenha, 'cliente')
        loginWith(await me())
      } else {
        await login(email, authSenha)
      }
      setAuthOpen(false)
      await finalizar()
    } catch (e) {
      setAuthErr(apiError(e, authModo === 'criar' ? 'Não foi possível criar a conta.' : 'E-mail ou senha incorretos.'))
    } finally {
      setAuthLoading(false)
    }
  }

  return (
    <div className="space-y-6 max-w-6xl mx-auto pb-24">
      {/* Cover */}
      {album.CapaUrl?.Valid && (
        <div className="w-full h-48 sm:h-64 rounded-xl overflow-hidden">
          <SkeletonImage src={album.CapaUrl.String} alt="Capa" className="object-cover" />
        </div>
      )}

      {/* Header */}
      <div className="flex items-start gap-3">
        <Button variant="ghost" size="icon" asChild className="shrink-0 mt-0.5">
          <Link to={authenticated ? '/dashboard' : '/discover'}><ArrowLeft className="h-4 w-4" /></Link>
        </Button>
        <div className="min-w-0">
          <h1 className="text-2xl font-bold truncate">{album.Titulo}</h1>
          {album.Descricao?.Valid && (
            <p className="text-sm text-muted-foreground mt-1">{album.Descricao.String}</p>
          )}
          <div className="flex flex-wrap gap-4 text-xs text-muted-foreground mt-2">
            <span className="flex items-center gap-1">
              <Calendar className="h-3.5 w-3.5" />
              {formatEventDate(album.DataEvento)}
            </span>
            <span className="flex items-center gap-1">
              <Images className="h-3.5 w-3.5" />
              {fotos.length} foto{fotos.length !== 1 ? 's' : ''}
            </span>
            <span className="flex items-center gap-1">
              <DollarSign className="h-3.5 w-3.5" />
              {album.Lote
                ? `${formatBRL(album.ValorAlbum)} (álbum completo)`
                : `${formatBRL(unitPrice)} por foto`}
            </span>
          </div>
        </div>
      </div>

      <Separator />

      {album.ExpiraEm?.Valid && (
        <p className="rounded-lg border border-warning/40 bg-warning/10 p-3 text-sm flex items-center gap-2">
          <Calendar className="h-4 w-4 shrink-0" />
          Baixe suas fotos até {new Date(album.ExpiraEm.Time).toLocaleDateString('pt-BR')} — depois o álbum expira.
        </p>
      )}

      {!vendaDisponivel && !comprado && fotos.length > 0 && (
        <p className="rounded-lg border border-warning/40 bg-warning/10 p-4 text-sm">
          As vendas deste álbum estão pausadas. Você pode ver as fotos e voltar mais tarde para comprar.
        </p>
      )}

      {/* Visitante deslogado: seleciona e finaliza; a conta é criada na hora */}
      {!authenticated && vendaDisponivel && fotos.length > 0 && (
        <p className="text-sm text-muted-foreground">
          Selecione as fotos e finalize — você cria sua conta na hora, é rápido.
        </p>
      )}

      {/* Venda completa (lote) já comprada: novas fotos entram automaticamente
          no pedido pago — nada de marcação "comprada" nem recompra. */}
      {authenticated && album.Lote && comprado && (
        <div className="flex items-center justify-between gap-4 rounded-lg border border-success/40 bg-success/10 p-4">
          <div>
            <p className="text-sm font-medium">Você já comprou este álbum</p>
            <p className="text-xs text-muted-foreground">
              Todas as fotos — inclusive as adicionadas depois da compra — ficam disponíveis para download no seu pedido.
            </p>
          </div>
          <Button size="sm" variant="outline" asChild className="shrink-0">
            <Link to="/orders">Meus pedidos</Link>
          </Button>
        </div>
      )}

      {/* Compra de álbum completo (lote) — somente autenticado */}
      {vendaDisponivel && fotos.length > 0 && album.Lote && !comprado && (
        <div className="flex items-center justify-between rounded-lg border border-border p-4">
          <div>
            <p className="text-sm font-medium">Álbum completo</p>
            <p className="text-xs text-muted-foreground">
              {fotos.length} foto{fotos.length !== 1 ? 's' : ''} por {formatBRL(album.ValorAlbum)}
            </p>
          </div>
          <Button size="sm" onClick={handleFinalize} disabled={ordering}>
            {ordering && <Loader2 className="h-4 w-4 animate-spin mr-2" />}
            <ShoppingCart className="h-4 w-4 mr-1" />
            Comprar álbum
          </Button>
        </div>
      )}

      {/* Select mode toggle (compra por foto) */}
      {vendaDisponivel && fotos.length > 0 && !album.Lote && (
        <div className="flex items-center justify-between">
          <p className="text-sm text-muted-foreground">
            {selectMode ? 'Clique nas fotos para selecionar' : 'Ative a seleção para escolher fotos'}
          </p>
          <div className="flex items-center gap-2">
            {selecionaveis.length > 0 && (
              <Button variant="outline" size="sm" onClick={todasSelecionadas ? limparSelecao : selecionarTodas}>
                {todasSelecionadas ? 'Limpar seleção' : 'Selecionar todas'}
              </Button>
            )}
            <Label htmlFor="select-mode" className="text-sm cursor-pointer">
              Modo seleção
            </Label>
            <Switch id="select-mode" checked={selectMode} onCheckedChange={setSelectMode} />
          </div>
        </div>
      )}

      {/* Photos */}
      {fotos.length === 0 ? (
        <div className="flex flex-col items-center justify-center h-48 rounded-lg border border-dashed border-border text-muted-foreground gap-2">
          <Images className="h-8 w-8 opacity-40" />
          <p className="text-sm">Nenhuma foto neste álbum ainda.</p>
        </div>
      ) : (
        <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 gap-3">
          {fotos.map((foto, i) => {
            const comprada = compradasSet.has(foto.id)
            return (
            <button
              type="button"
              key={foto.id}
              onClick={() => handlePhotoClick(foto, i)}
              aria-pressed={selectMode && !comprada ? selected.has(foto.id) : undefined}
              aria-label={`${selectMode ? 'Selecionar' : 'Ampliar'}: foto ${i + 1} de ${fotos.length}${comprada ? ' (comprada)' : ''}`}
              className={`relative block aspect-square rounded-lg overflow-hidden bg-muted group ${
                selectMode ? (comprada ? 'cursor-not-allowed' : 'cursor-pointer') : 'cursor-zoom-in'
              }`}
            >
              <SkeletonImage
                src={foto.url_baixa}
                alt=""
                className={`object-cover transition-transform duration-300 ${comprada ? 'opacity-60' : 'group-hover:scale-105'}`}
                loading="lazy"
              />
              {/* Marca de foto já comprada */}
              {comprada && (
                <div className="absolute top-2 left-2 rounded-full bg-success px-2 py-0.5 text-xs font-medium text-success-foreground">
                  Comprada
                </div>
              )}
              {/* Selection overlay (não disponível para fotos já compradas) */}
              {selectMode && !comprada && (
                <div className={`absolute inset-0 transition-colors ${selected.has(foto.id) ? 'bg-primary/40' : 'bg-transparent group-hover:bg-white/10'}`}>
                  {selected.has(foto.id) && (
                    <div className="absolute right-2 top-2 flex h-5 w-5 items-center justify-center rounded-full bg-primary text-primary-foreground">
                      <Check className="h-3.5 w-3.5" />
                    </div>
                  )}
                </div>
              )}
            </button>
            )
          })}
        </div>
      )}

      {/* Lightbox */}
      {lightboxIndex !== null && (
        <Lightbox
          photos={lightboxPhotos}
          initialIndex={lightboxIndex}
          onClose={() => setLightboxIndex(null)}
        />
      )}

      {/* Sticky selection bar */}
      {selectMode && selected.size > 0 && (
        <div className="fixed bottom-0 left-0 right-0 bg-card/95 backdrop-blur border-t border-border p-4 flex items-center justify-between gap-4 z-50">
          <div className="flex items-center gap-3">
            <ShoppingCart className="h-5 w-5 text-primary shrink-0" />
            <div>
              <p className="text-sm font-semibold">
                {selected.size} foto{selected.size !== 1 ? 's' : ''} selecionada{selected.size !== 1 ? 's' : ''}
              </p>
              <p className="text-xs text-muted-foreground">{formatBRL(total)}</p>
            </div>
          </div>
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={() => { setSelected(new Set()); setSelectMode(false) }}>
              <X className="h-4 w-4" />
              Limpar
            </Button>
            <Button size="sm" onClick={handleFinalize} disabled={ordering}>
              {ordering && <Loader2 className="h-4 w-4 animate-spin mr-2" />}
              Finalizar seleção
            </Button>
          </div>
        </div>
      )}

      {/* Sem conta: cadastro mínimo (nome, e-mail, senha) ou login; a compra segue */}
      <Dialog open={authOpen} onOpenChange={setAuthOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{authModo === 'criar' ? 'Criar conta para comprar' : 'Entrar para comprar'}</DialogTitle>
            <DialogDescription>
              {authModo === 'criar'
                ? 'Leva menos de um minuto. Depois da compra, suas fotos ficam no seu pedido.'
                : 'Entre na sua conta para concluir a compra.'}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            {authModo === 'criar' && (
              <div className="space-y-1.5">
                <Label htmlFor="auth-nome">Nome</Label>
                <Input id="auth-nome" value={authNome} onChange={(e) => setAuthNome(e.target.value)} placeholder="Seu nome" autoFocus />
              </div>
            )}
            <div className="space-y-1.5">
              <Label htmlFor="auth-email">E-mail</Label>
              <Input id="auth-email" type="email" value={authEmail} onChange={(e) => setAuthEmail(e.target.value)} placeholder="voce@exemplo.com" autoFocus={authModo === 'entrar'} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="auth-senha">Senha</Label>
              <Input id="auth-senha" type="password" value={authSenha} onChange={(e) => setAuthSenha(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') concluirAuth() }} placeholder="Sua senha" />
            </div>
            {authErr && <p role="alert" className="text-sm text-destructive">{authErr}</p>}
            <button type="button" className="text-sm text-primary hover:underline" onClick={() => { setAuthErr(''); setAuthModo(authModo === 'criar' ? 'entrar' : 'criar') }}>
              {authModo === 'criar' ? 'Já tenho conta — entrar' : 'Não tenho conta — criar'}
            </button>
          </div>
          <DialogFooter>
            <Button onClick={concluirAuth} disabled={authLoading} className="w-full">
              {authLoading && <Loader2 className="h-4 w-4 animate-spin mr-2" />}
              {authModo === 'criar' ? 'Criar conta e continuar' : 'Entrar e continuar'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

// ─── Sortable photo item (for drag-and-drop reorder) ─────────────────────────

function SortablePhotoItem({ foto }: { foto: Foto }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id: foto.ID })
  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : 1,
  }
  return (
    <div
      ref={setNodeRef}
      style={style}
      {...attributes}
      {...listeners}
      className="relative aspect-square rounded-lg overflow-hidden bg-muted cursor-grab active:cursor-grabbing"
    >
      <SkeletonImage src={foto.UrlBaixa} alt="" className="object-cover pointer-events-none" loading="lazy" />
    </div>
  )
}

// ─── Photographer view ────────────────────────────────────────────────────────

function PhotographerAlbumView({ album: initialAlbum, fotos, setFotos }: { album: Album; fotos: Foto[]; setFotos: React.Dispatch<React.SetStateAction<Foto[]>> }) {
  const { user } = useAuth()
  const albumId = initialAlbum.ID
  const coverInputRef = useRef<HTMLInputElement>(null)
  const [showParticipants, setShowParticipants] = useState(false)

  const [album, setAlbum] = useState(initialAlbum)
  const [visibilityLoading, setVisibilityLoading] = useState(false)
  const [coverUploading, setCoverUploading] = useState(false)
  const [reorderMode, setReorderMode] = useState(false)
  // Ordem ao entrar no modo de reordenação, para o "Cancelar" desfazer a mudança.
  const ordemAnterior = useRef<number[]>([])
  const [savingOrder, setSavingOrder] = useState(false)

  const isOwner = album.IDFotografo === user?.id

  const sensors = useSensors(
    useSensor(PointerSensor),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates })
  )

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event
    if (!over || active.id === over.id) return
    setFotos((prev) => {
      const oldIndex = prev.findIndex((f) => f.ID === active.id)
      const newIndex = prev.findIndex((f) => f.ID === over.id)
      return arrayMove(prev, oldIndex, newIndex)
    })
  }

  const cancelarOrdem = () => {
    const posicao = new Map(ordemAnterior.current.map((id, i) => [id, i]))
    setFotos((prev) => [...prev].sort((a, b) => (posicao.get(a.ID) ?? Infinity) - (posicao.get(b.ID) ?? Infinity) || a.ID - b.ID))
    setReorderMode(false)
  }

  const handleSaveOrder = async () => {
    setSavingOrder(true)
    try {
      await reorderPhotos(albumId, fotos.map((f) => f.ID))
      setReorderMode(false)
      toast.success('Ordem salva!')
    } catch (e) {
      toast.error(apiError(e, 'Erro ao salvar ordem'))
    } finally {
      setSavingOrder(false)
    }
  }

  const acesso = rotuloAcesso(album)

  const handleVisibilityToggle = async (publico: boolean) => {
    setVisibilityLoading(true)
    try {
      const updated = await updateVisibility(albumId, publico)
      setAlbum(updated)
      toast.success(publico ? 'Álbum tornado público' : 'Álbum tornado privado')
    } catch (e) {
      toast.error(apiError(e, 'Erro ao alterar visibilidade'))
    } finally {
      setVisibilityLoading(false)
    }
  }

  const handleDeletePhoto = async (foto: Foto) => {
    try {
      await deletePhoto(albumId, foto.ID)
      setFotos((prev) => prev.filter((f) => f.ID !== foto.ID))
      toast.success('Foto removida')
    } catch (e) {
      toast.error(apiError(e, 'Erro ao remover foto'))
    }
  }

  const handleCoverChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    setCoverUploading(true)
    try {
      const updated = await uploadCover(albumId, file)
      setAlbum(updated)
      toast.success('Capa atualizada!')
    } catch (e) {
      toast.error(apiError(e, 'Erro ao enviar capa'))
    } finally {
      setCoverUploading(false)
      if (coverInputRef.current) coverInputRef.current.value = ''
    }
  }

  return (
    <div className="space-y-6 max-w-6xl mx-auto">
      {/* Cover */}
      {album.CapaUrl?.Valid && (
        <div className="relative w-full h-48 sm:h-64 rounded-xl overflow-hidden group">
          <SkeletonImage src={album.CapaUrl.String} alt="Capa do álbum" className="object-cover" />
          {isOwner && (
            <div className="absolute inset-0 bg-black/40 opacity-0 transition-opacity focus-within:opacity-100 group-hover:opacity-100 touch:opacity-100 flex items-center justify-center">
              <Button variant="secondary" size="sm" disabled={coverUploading} onClick={() => coverInputRef.current?.click()}>
                <ImagePlus className="h-4 w-4" />
                Trocar capa
              </Button>
            </div>
          )}
        </div>
      )}

      {/* Header */}
      <div className="flex flex-col sm:flex-row sm:items-start gap-4">
        <div className="flex items-start gap-3 flex-1 min-w-0">
          <Button variant="ghost" size="icon" asChild className="shrink-0 mt-0.5">
            <Link to="/dashboard"><ArrowLeft className="h-4 w-4" /></Link>
          </Button>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2 mb-1">
              <h1 className="text-2xl font-bold truncate">{album.Titulo}</h1>
              <Badge variant={album.Lote ? 'default' : 'secondary'}>
                {album.Lote ? 'Álbum completo' : 'Por foto'}
              </Badge>
              <Badge variant="outline" className="gap-1">
                <acesso.Icone className="h-3 w-3" /> {acesso.texto}
              </Badge>
            </div>
            {album.Descricao?.Valid && (
              <p className="text-sm text-muted-foreground mb-2">{album.Descricao.String}</p>
            )}
            <div className="flex flex-wrap gap-4 text-xs text-muted-foreground">
              <span className="flex items-center gap-1">
                <Calendar className="h-3.5 w-3.5" />
                {formatEventDate(album.DataEvento)}
              </span>
              <span className="flex items-center gap-1">
                <Images className="h-3.5 w-3.5" />
                {fotos.length} foto{fotos.length !== 1 ? 's' : ''}
              </span>
              <span className="flex items-center gap-1">
                <DollarSign className="h-3.5 w-3.5" />
                {album.Lote ? `${formatBRL(album.ValorAlbum)} (álbum completo)` : `${formatBRL(album.ValorUnitarioFotografia)} por foto`}
              </span>
            </div>
          </div>
        </div>

        {/* Owner-only controls */}
        {isOwner && (
          <div className="flex flex-wrap gap-2 shrink-0">
            {!album.PrivadoRosto && (
              <div className="flex items-center gap-2 rounded-lg border px-3 py-2">
                <Label htmlFor="visibility" className="text-sm cursor-pointer select-none">
                  {album.Publico ? 'Público' : 'Privado'}
                </Label>
                <Switch id="visibility" checked={album.Publico} disabled={visibilityLoading} onCheckedChange={handleVisibilityToggle} />
              </div>
            )}

            <Button variant="outline" size="sm" asChild>
              <Link to={`/albums/${albumId}/edit`}>
                <Pencil className="h-4 w-4" />
                Editar
              </Link>
            </Button>

            <Button variant="outline" size="sm" onClick={() => setShowParticipants(true)}>
              <Users className="h-4 w-4" />
              Participantes
            </Button>

            {!album.Publico && (
              <InviteModal albumId={albumId} albumTitulo={album.Titulo}>
                <Button variant="outline" size="sm">
                  <Mail className="h-4 w-4" />
                  Convidar cliente
                </Button>
              </InviteModal>
            )}
          </div>
        )}
      </div>

      {isOwner && (
        <InvitesManager albumId={albumId} open={showParticipants} onOpenChange={setShowParticipants} />
      )}

      <Separator />

      {/* Cover upload (owner, no cover yet) */}
      {isOwner && !album.CapaUrl?.Valid && (
        <>
          <div className="space-y-2">
            <h2 className="text-sm font-medium text-muted-foreground uppercase tracking-wider">Imagem de capa</h2>
            <button
              type="button"
              disabled={coverUploading}
              onClick={() => coverInputRef.current?.click()}
              className="w-full h-28 rounded-xl border-2 border-dashed border-border hover:border-primary/50 transition-colors flex flex-col items-center justify-center gap-2 text-muted-foreground hover:text-foreground disabled:opacity-50 cursor-pointer"
            >
              <ImagePlus className="h-6 w-6" />
              <span className="text-sm">{coverUploading ? 'Enviando…' : 'Adicionar capa do álbum'}</span>
            </button>
          </div>
          <Separator />
        </>
      )}

      <input ref={coverInputRef} type="file" accept="image/jpeg,image/png,image/webp" className="hidden" onChange={handleCoverChange} />

      {/* Upload photos (owner + collaborators) */}
      <div className="space-y-2">
        <h2 className="text-sm font-medium text-muted-foreground uppercase tracking-wider">Adicionar fotos</h2>
        <PhotoUpload albumId={albumId} onUploaded={(foto) => setFotos((prev) => [...prev.filter((f) => f.ID !== foto.ID), foto])} />
      </div>

      <Separator />

      {/* Gallery */}
      <div className="space-y-3">
        {/* Reorder toggle */}
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-medium text-muted-foreground uppercase tracking-wider">
            Galeria · {fotos.length} foto{fotos.length !== 1 ? 's' : ''}
          </h2>
          {fotos.length > 1 && (
            <div className="flex gap-2">
              {reorderMode ? (
                <>
                  <Button size="sm" variant="ghost" onClick={cancelarOrdem} disabled={savingOrder}>Cancelar</Button>
                  <Button size="sm" onClick={handleSaveOrder} disabled={savingOrder}>
                    {savingOrder ? <Loader2 className="h-3.5 w-3.5 animate-spin mr-1" /> : null}
                    Salvar ordem
                  </Button>
                </>
              ) : (
                <Button size="sm" variant="ghost" onClick={() => { ordemAnterior.current = fotos.map((f) => f.ID); setReorderMode(true) }}>Reordenar</Button>
              )}
            </div>
          )}
        </div>

        {reorderMode ? (
          <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
            <SortableContext items={fotos.map((f) => f.ID)} strategy={rectSortingStrategy}>
              <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 gap-3">
                {fotos.map((foto) => <SortablePhotoItem key={foto.ID} foto={foto} />)}
              </div>
            </SortableContext>
          </DndContext>
        ) : (
          <PhotoGrid fotos={fotos} onDelete={handleDeletePhoto} />
        )}

      </div>
    </div>
  )
}

// ─── Main (route-level) ───────────────────────────────────────────────────────

type ViewMode = 'manage' | 'view'

/** Evento ao vivo traz só o preview; o restante não é usado na galeria. */
function fotoDoEvento(foto: FotoPublica, albumId: number): Foto {
  return {
    ID: foto.id, UrlAlta: '', UrlBaixa: foto.url_baixa, Descricao: { String: '', Valid: false },
    IDFotografo: 0, IDAlbum: albumId, ValorUnitario: '0.00', Ativo: true, CriadoEm: foto.criado_em, Ordem: 0,
  }
}

export default function AlbumDetail() {
  const { id } = useParams<{ id: string }>()
  const albumId = Number(id)
  const { isAuthenticated, user } = useAuth()

  const [album, setAlbum] = useState<Album | null>(null)
  const [fotosGestao, setFotosGestao] = useState<Foto[]>([])
  const [fotosPublicas, setFotosPublicas] = useState<FotoPublica[]>([])
  const [compradas, setCompradas] = useState<number[]>([])
  const [comprado, setComprado] = useState(false)
  const [vendaDisponivel, setVendaDisponivel] = useState(true)
  const [bloqueadoRosto, setBloqueadoRosto] = useState(false)
  const [tokenRosto, setTokenRosto] = useState<string | null>(null)
  // Destrava sozinho com a selfie já enviada na busca por rosto, sem pedir de novo.
  const [tentandoRosto, setTentandoRosto] = useState(false)
  const [mode, setMode] = useState<ViewMode>('view')
  const [loading, setLoading] = useState(true)
  const [erro, setErro] = useState<'ausente' | 'falha' | null>(null)
  // Descarta respostas de carregamentos que já foram substituídos por outro.
  const pedidoAtual = useRef(0)

  const load = useCallback(async (silencioso = false) => {
    const pedido = ++pedidoAtual.current
    const vigente = () => pedido === pedidoAtual.current
    if (!silencioso) setLoading(true)
    if (!silencioso) { setTokenRosto(null); setBloqueadoRosto(false) }

    const naoEncontrado = (e: unknown) =>
      [400, 403, 404].includes((e as { response?: { status: number } })?.response?.status ?? 0)

    try {
      // Usuário autenticado: tenta acesso por vínculo (dono/colaborador/cliente)
      // ou como visitante de álbum público — o backend retorna o "papel".
      if (isAuthenticated) {
        const res = await getAlbum(albumId)
        if (!vigente()) return
        const gestao = res.papel === 'dono' || res.papel === 'colaborador'
        setAlbum(res.album)
        if (gestao) setFotosGestao(res.fotos)
        else setFotosPublicas(res.fotos as unknown as FotoPublica[])
        setCompradas(res.compradas ?? [])
        setComprado(res.comprado ?? false)
        setVendaDisponivel(res.venda_disponivel ?? true)
        setBloqueadoRosto(res.bloqueado_rosto ?? false)
        setMode(gestao ? 'manage' : 'view')
      } else {
        const res = await getPublicAlbum(albumId)
        if (!vigente()) return
        setAlbum(res.album)
        setFotosPublicas(res.fotos)
        setCompradas([])
        setComprado(false)
        setVendaDisponivel(res.venda_disponivel ?? true)
        setBloqueadoRosto(res.bloqueado_rosto ?? false)
        setMode('view')
      }
      setErro(null)
    } catch (e) {
      if (!vigente()) return
      if (naoEncontrado(e)) setErro('ausente')
      else if (!silencioso) setErro('falha')
    } finally {
      if (vigente()) setLoading(false)
    }
  }, [albumId, isAuthenticated])

  useEffect(() => {
    load()
    return () => { pedidoAtual.current++ }
  }, [load])

  // Veio da busca por rosto: reaproveita a selfie já enviada para destravar o
  // álbum, sem pedir o reconhecimento de novo. Se falhar, cai no FaceGate.
  // tentandoRosto fica fora das dependências: incluí-lo cancelaria a própria busca.
  const precisaRosto = !loading && !erro && bloqueadoRosto
  const usuarioId = user?.id ?? 0
  useEffect(() => {
    const selfie = precisaRosto ? selfieParaAlbum(usuarioId, albumId) : null
    if (!selfie) return
    let vivo = true
    setTentandoRosto(true)
    unlockAlbumFaces(albumId, selfie)
      .then((dados) => {
        if (!vivo || !dados.encontrou || dados.fotos.length === 0) return
        setFotosPublicas(dados.fotos)
        setTokenRosto(dados.token ?? '')
        setCompradas(dados.compradas ?? [])
        setComprado(dados.comprado ?? false)
        setVendaDisponivel(dados.venda_disponivel ?? true)
      })
      .catch(() => { /* cai no FaceGate manual */ })
      .finally(() => { if (vivo) setTentandoRosto(false) })
    return () => { vivo = false; setTentandoRosto(false) }
  }, [precisaRosto, albumId, usuarioId])

  // Em álbum liberado por rosto, o cliente só deve ver as fotos em que foi
  // reconhecido — nada de receber fotos novas por push.
  useAlbumSocket(albumId, isAuthenticated && !loading && !erro && !(bloqueadoRosto && mode === 'view'), {
    onNewPhoto: (foto) => {
      setFotosGestao((prev) => (prev.some((f) => f.ID === foto.id) ? prev : [...prev, fotoDoEvento(foto, albumId)]))
      setFotosPublicas((prev) => (prev.some((f) => f.id === foto.id) ? prev : [...prev, foto]))
    },
    onPhotoRemoved: (fotoId) => {
      setFotosGestao((prev) => prev.filter((f) => f.ID !== fotoId))
      setFotosPublicas((prev) => prev.filter((f) => f.id !== fotoId))
    },
    onReconnect: () => load(true),
  })

  if (loading) return <PublicOrAppLayout><AlbumDetailSkeleton /></PublicOrAppLayout>

  if (tentandoRosto) return (
    <PublicOrAppLayout>
      <div role="status" className="mx-auto max-w-md space-y-4 py-16 text-center">
        <Loader2 className="mx-auto h-6 w-6 animate-spin text-primary" aria-hidden="true" />
        <p className="text-sm text-muted-foreground">Abrindo suas fotos neste álbum…</p>
      </div>
    </PublicOrAppLayout>
  )

  if (erro || !album) return (
    <PublicOrAppLayout>
      <StateMessage
        tone={erro === 'falha' ? 'error' : 'default'}
        title={erro === 'falha' ? 'Não foi possível carregar o álbum' : 'Álbum não encontrado'}
        description={erro === 'falha'
          ? 'Verifique sua conexão e tente de novo.'
          : 'Ele pode ter sido removido ou estar disponível só para convidados.'}
        action={
          <>
            {erro === 'falha' && <Button onClick={() => load()}>Tentar de novo</Button>}
            {!isAuthenticated && erro !== 'falha' && (
              <Button asChild>
                <Link to={`/login?redirect=${encodeURIComponent(`/albums/${albumId}`)}`}>Entrar</Link>
              </Button>
            )}
            <Button asChild variant="outline">
              <Link to={isAuthenticated ? '/dashboard' : '/discover'}>Voltar</Link>
            </Button>
          </>
        }
      />
    </PublicOrAppLayout>
  )

  return (
    <PublicOrAppLayout>
      {mode === 'manage' ? (
        <PhotographerAlbumView key={album.ID} album={album} fotos={fotosGestao} setFotos={setFotosGestao} />
      ) : bloqueadoRosto && !tokenRosto ? (
        <FaceGate
          key={album.ID}
          album={album}
          onUnlocked={(dados) => {
            setFotosPublicas(dados.fotos)
            setTokenRosto(dados.token ?? '')
            setCompradas(dados.compradas ?? [])
            setComprado(dados.comprado ?? false)
            setVendaDisponivel(dados.venda_disponivel ?? true)
          }}
        />
      ) : (
        <ClientAlbumView key={album.ID} album={album} fotos={fotosPublicas} compradas={compradas} comprado={comprado} vendaDisponivel={vendaDisponivel} authenticated={isAuthenticated} tokenRosto={tokenRosto} />
      )}
    </PublicOrAppLayout>
  )
}
