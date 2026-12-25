import { useEffect, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { CloudOff, Images, ScanFace, SearchX, Users } from 'lucide-react'
import { listPublicAlbums, listPublicPhotographers } from '@/api/albums'
import AlbumCard, { AlbumGridSkeleton, albumGridClass } from '@/components/AlbumCard'
import Avatar from '@/components/Avatar'
import PublicOrAppLayout from '@/components/PublicOrAppLayout'
import { useConfig } from '@/context/ConfigContext'
import SearchInput from '@/components/SearchInput'
import StateMessage from '@/components/StateMessage'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { contemBusca } from '@/lib/search'
import { cn } from '@/lib/utils'
import type { Album, FotografoPublico } from '@/types'

const abas = [
  { id: 'albuns', label: 'Álbuns' },
  { id: 'fotografos', label: 'Fotógrafos' },
] as const

type Aba = (typeof abas)[number]['id']

function PhotographerCard({ fotografo }: { fotografo: FotografoPublico }) {
  const n = fotografo.TotalAlbuns
  return (
    <Link to={`/p/${fotografo.ID}`} className="group flex items-start gap-4 rounded-lg border bg-card p-4 transition-colors hover:border-input">
      <Avatar nome={fotografo.Nome} src={fotografo.FotoPerfil?.Valid ? fotografo.FotoPerfil.String : null} />
      <div className="min-w-0 flex-1">
        <h2 className="truncate font-display text-lg leading-snug decoration-primary underline-offset-4 group-hover:underline">{fotografo.Nome}</h2>
        <p className="text-sm text-muted-foreground">{n} {n === 1 ? 'álbum público' : 'álbuns públicos'}</p>
        {fotografo.Bio?.Valid && fotografo.Bio.String && (
          <p className="mt-2 line-clamp-2 text-sm text-muted-foreground">{fotografo.Bio.String}</p>
        )}
      </div>
    </Link>
  )
}

export default function Discover() {
  const { config } = useConfig()
  const [params, setParams] = useSearchParams()
  const aba: Aba = params.get('aba') === 'fotografos' ? 'fotografos' : 'albuns'
  const busca = params.get('q') ?? ''

  // null = carregando
  const [albums, setAlbums] = useState<Album[] | null>(null)
  const [fotografos, setFotografos] = useState<FotografoPublico[] | null>(null)
  const [erro, setErro] = useState({ albuns: false, fotografos: false })
  const [tentativa, setTentativa] = useState(0)
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([])

  // As duas listas vêm juntas: o nome do fotógrafo aparece nos cartões de álbum.
  useEffect(() => {
    setAlbums(null)
    setFotografos(null)
    setErro({ albuns: false, fotografos: false })
    listPublicAlbums().then(setAlbums).catch(() => setErro((e) => ({ ...e, albuns: true })))
    listPublicPhotographers().then(setFotografos).catch(() => setErro((e) => ({ ...e, fotografos: true })))
  }, [tentativa])

  const setParam = (chave: string, valor: string) =>
    setParams((p) => {
      if (valor) p.set(chave, valor)
      else p.delete(chave)
      return p
    }, { replace: true })

  const nomes = new Map(fotografos?.map((f) => [f.ID, f.Nome]))
  const albumsVisiveis = albums?.filter((a) =>
    contemBusca(busca, a.Titulo, a.Descricao?.Valid ? a.Descricao.String : '', nomes.get(a.IDFotografo))
  )
  const fotografosVisiveis = fotografos?.filter((f) =>
    contemBusca(busca, f.Nome, f.Bio?.Valid ? f.Bio.String : '')
  )
  const contagem: Record<Aba, number | undefined> = {
    albuns: albumsVisiveis?.length,
    fotografos: fotografosVisiveis?.length,
  }

  // O álbum mais recente com capa abre a página quando há volume para isso.
  const destaque = !busca && albumsVisiveis && albumsVisiveis.length > 3
    ? albumsVisiveis.find((a) => a.CapaUrl?.Valid)
    : undefined
  const grade = destaque ? albumsVisiveis?.filter((a) => a !== destaque) : albumsVisiveis

  const onTabKey = (e: React.KeyboardEvent, i: number) => {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return
    e.preventDefault()
    const outra = (i + 1) % abas.length
    setParam('aba', abas[outra].id === 'albuns' ? '' : abas[outra].id)
    tabRefs.current[outra]?.focus()
  }

  const semResultado = (
    <StateMessage
      icon={SearchX}
      title={`Nada encontrado para “${busca}”`}
      description="Confira a grafia ou busque por outra palavra. Álbuns privados só aparecem para quem recebeu o convite do fotógrafo."
      action={<Button variant="outline" onClick={() => setParam('q', '')}>Limpar busca</Button>}
    />
  )
  const falha = (
    <StateMessage
      tone="error"
      icon={CloudOff}
      title="Não foi possível carregar a lista"
      description="Verifique sua conexão e tente de novo."
      action={<Button variant="outline" onClick={() => setTentativa((t) => t + 1)}>Tentar de novo</Button>}
    />
  )

  const painelAlbuns = () => {
    if (erro.albuns) return falha
    if (!albums || !grade) return <AlbumGridSkeleton />
    if (albums.length === 0) {
      return (
        <StateMessage
          icon={Images}
          title="Ainda não há álbuns públicos"
          description="Se você recebeu um convite por e-mail, abra o link dele para ver o álbum do seu evento."
        />
      )
    }
    if (grade.length === 0) return semResultado
    return (
      <>
        {destaque && (
          <div className="mb-12">
            <AlbumCard album={destaque} fotografo={nomes.get(destaque.IDFotografo)} featured />
          </div>
        )}
        <div className={albumGridClass}>
          {grade.map((a, i) => (
            <AlbumCard key={a.ID} album={a} fotografo={nomes.get(a.IDFotografo)} eager={!destaque && i < 3} />
          ))}
        </div>
      </>
    )
  }

  const painelFotografos = () => {
    if (erro.fotografos) return falha
    if (!fotografos || !fotografosVisiveis) {
      return (
        <div role="status" className="grid gap-4 sm:grid-cols-2">
          <span className="sr-only">Carregando fotógrafos…</span>
          {Array.from({ length: 4 }).map((_, i) => <Skeleton key={i} className="h-24 rounded-lg" />)}
        </div>
      )
    }
    if (fotografos.length === 0) return <StateMessage icon={Users} title="Nenhum fotógrafo com álbuns públicos" />
    if (fotografosVisiveis.length === 0) return semResultado
    return (
      <div className="grid gap-4 sm:grid-cols-2">
        {fotografosVisiveis.map((f) => <PhotographerCard key={f.ID} fotografo={f} />)}
      </div>
    )
  }

  return (
    <PublicOrAppLayout>
      <div className="mx-auto max-w-6xl">
        <h1 className="max-w-2xl text-4xl leading-[1.1] md:text-5xl">{config.titulo_inicio}</h1>
        {config.texto_inicio && <p className="mt-4 max-w-xl whitespace-pre-line text-muted-foreground">{config.texto_inicio}</p>}
        <SearchInput
          className="mt-6 max-w-xl"
          label="Buscar álbuns e fotógrafos"
          placeholder="Nome do evento ou do fotógrafo"
          value={busca}
          onChange={(v) => setParam('q', v)}
        />
        {config.busca_facial && (
        <Button variant="outline" asChild className="mt-3">
          <Link to="/find-me"><ScanFace /> Buscar pelo meu rosto</Link>
        </Button>
        )}

        <div role="tablist" aria-label="O que mostrar" className={cn('mt-8 flex gap-6 border-b', config.modo === 'unico' && 'hidden')}>
          {abas.map(({ id, label }, i) => (
            <button
              key={id}
              ref={(el) => { tabRefs.current[i] = el }}
              type="button"
              role="tab"
              id={`aba-${id}`}
              aria-selected={aba === id}
              aria-controls="painel"
              tabIndex={aba === id ? 0 : -1}
              onClick={() => setParam('aba', id === 'albuns' ? '' : id)}
              onKeyDown={(e) => onTabKey(e, i)}
              className={cn(
                '-mb-px min-h-11 border-b-2 text-sm transition-colors',
                aba === id ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'
              )}
            >
              {label}
              {contagem[id] !== undefined && <span className="ml-2 tabular-nums text-muted-foreground">{contagem[id]}</span>}
            </button>
          ))}
        </div>

        <div role="tabpanel" id="painel" aria-labelledby={`aba-${aba}`} className="pt-8">
          {aba === 'albuns' ? painelAlbuns() : painelFotografos()}
        </div>
      </div>
    </PublicOrAppLayout>
  )
}
