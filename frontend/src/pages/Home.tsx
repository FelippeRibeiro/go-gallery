import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ArrowRight, Camera, ScanFace, Search } from 'lucide-react'
import { listPublicAlbums, listPublicPhotographers } from '@/api/albums'
import AlbumCard, { AlbumGridSkeleton, albumGridClass } from '@/components/AlbumCard'
import Avatar from '@/components/Avatar'
import PublicOrAppLayout from '@/components/PublicOrAppLayout'
import SkeletonImage from '@/components/SkeletonImage'
import { Button } from '@/components/ui/button'
import { useConfig } from '@/context/ConfigContext'
import { cn } from '@/lib/utils'
import type { Album, FotografoPublico } from '@/types'

const passos = [
  { n: '01', t: 'Encontre', d: 'Busque pelo nome do evento ou envie uma selfie — o reconhecimento facial acha você nas fotos.' },
  { n: '02', t: 'Escolha', d: 'Veja todas as fotos em que aparece e separe as que quiser levar para casa.' },
  { n: '03', t: 'Baixe', d: 'Finalize a compra e receba os arquivos originais em alta resolução, sem marca d’água.' },
]

export default function Home() {
  const { config } = useConfig()
  const navigate = useNavigate()
  const [busca, setBusca] = useState('')
  const [albums, setAlbums] = useState<Album[] | null>(null)
  const [fotografos, setFotografos] = useState<FotografoPublico[] | null>(null)

  useEffect(() => {
    listPublicAlbums().then(setAlbums).catch(() => setAlbums([]))
    listPublicPhotographers().then(setFotografos).catch(() => setFotografos([]))
  }, [])

  const nomes = new Map(fotografos?.map((f) => [f.ID, f.Nome]))
  const destaques = albums?.slice(0, 6)
  const capas = (albums ?? []).filter((a) => a.CapaUrl?.Valid).slice(0, 3)
  const topFotografos = config.modo === 'saas' ? fotografos?.slice(0, 4) : undefined

  const buscarAlbuns = (e: React.FormEvent) => {
    e.preventDefault()
    navigate(busca.trim() ? `/discover?q=${encodeURIComponent(busca.trim())}` : '/discover')
  }

  return (
    <PublicOrAppLayout>
      {/* ─── Hero: texto à esquerda, mosaico de capas à direita ───────────── */}
      <section className="grid items-center gap-10 py-4 md:py-8 lg:grid-cols-[1.05fr_0.95fr] lg:gap-14">
        <div>
          <h1 className="max-w-xl text-4xl leading-[1.06] sm:text-5xl lg:text-6xl">
            {config.titulo_inicio}
          </h1>
          {config.texto_inicio && (
            <p className="mt-5 max-w-lg text-lg leading-relaxed text-muted-foreground">{config.texto_inicio}</p>
          )}

          {config.busca_facial && (
            <div className="mt-8 max-w-md overflow-hidden rounded-2xl border bg-card shadow-sm">
              <div className="flex items-start gap-4 p-5">
                <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl bg-primary/15 text-primary ring-1 ring-primary/20">
                  <ScanFace aria-hidden="true" className="h-6 w-6" />
                </span>
                <div className="min-w-0">
                  <h2 className="text-lg font-bold">Está em algum evento?</h2>
                  <p className="mt-0.5 text-sm text-muted-foreground">
                    Envie uma selfie e encontramos você. Sem criar conta — a foto não é salva.
                  </p>
                </div>
              </div>
              <Button asChild size="lg" className="w-full rounded-none">
                <Link to="/find-me"><ScanFace aria-hidden="true" className="!size-5" /> Buscar pelo meu rosto</Link>
              </Button>
            </div>
          )}

          <form onSubmit={buscarAlbuns} className="mt-4 flex max-w-md items-center gap-2 rounded-xl border bg-card py-1.5 pl-4 pr-1.5 focus-within:ring-2 focus-within:ring-ring">
            <Search aria-hidden="true" className="h-5 w-5 shrink-0 text-muted-foreground" />
            <input
              value={busca}
              onChange={(e) => setBusca(e.target.value)}
              aria-label="Buscar evento, álbum ou fotógrafo"
              placeholder="Ou procure pelo nome do evento"
              className="min-w-0 flex-1 bg-transparent py-1.5 text-sm outline-none placeholder:text-muted-foreground"
            />
            <Button type="submit" variant="secondary" size="sm" className="shrink-0">Buscar</Button>
          </form>
        </div>

        {/* Mosaico de capas, com um brilho quente ao fundo */}
        <div className="relative hidden lg:block">
          <div aria-hidden="true" className="absolute -inset-8 -z-10 rounded-[3rem] bg-primary/20 blur-3xl" />
          {capas.length > 0 ? (
            <div className="grid grid-cols-2 gap-4 [grid-auto-rows:10rem]">
              {capas.map((a, i) => (
                <Link
                  key={a.ID}
                  to={`/albums/${a.ID}`}
                  className={cn(
                    'group relative overflow-hidden rounded-2xl ring-1 ring-border transition-transform duration-500 hover:-translate-y-1',
                    i === 0 && 'col-span-2 row-span-2'
                  )}
                >
                  <SkeletonImage
                    src={a.CapaUrl!.String}
                    alt={a.Titulo}
                    loading="eager"
                    className="object-cover transition-transform duration-700 group-hover:scale-105"
                  />
                  <span className="pointer-events-none absolute inset-0 bg-gradient-to-t from-black/70 via-black/0 to-black/0" />
                  <span className="absolute bottom-3 left-4 right-4 truncate text-sm font-semibold text-white/95">{a.Titulo}</span>
                </Link>
              ))}
            </div>
          ) : (
            <div className="flex aspect-[4/3] items-center justify-center rounded-3xl border border-dashed">
              <Camera aria-hidden="true" strokeWidth={1.25} className="h-14 w-14 text-muted-foreground/50" />
            </div>
          )}
        </div>
      </section>

      {/* ─── Passos ───────────────────────────────────────────────────────── */}
      <section aria-labelledby="titulo-passos" className="mt-8 rounded-3xl border bg-card px-6 py-12 md:px-10 md:py-14">
        <h2 id="titulo-passos" className="text-3xl md:text-4xl">Do evento ao download</h2>
        <p className="mt-2 text-muted-foreground">Três passos, sem complicação.</p>
        <ol className="mt-10 grid gap-8 sm:grid-cols-3 sm:gap-6">
          {passos.map((p) => (
            <li key={p.n} className="border-t-2 border-primary/40 pt-5">
              <p className="font-display text-4xl font-extrabold tabular-nums text-primary/80">{p.n}</p>
              <h3 className="mt-3 font-display text-xl font-bold">{p.t}</h3>
              <p className="mt-2 text-sm leading-relaxed text-muted-foreground">{p.d}</p>
            </li>
          ))}
        </ol>
      </section>

      {/* ─── Álbuns ───────────────────────────────────────────────────────── */}
      <section aria-labelledby="titulo-albuns" className="mt-16">
        <div className="mb-8 flex items-end justify-between gap-4">
          <div>
            <h2 id="titulo-albuns" className="text-3xl md:text-4xl">Álbuns</h2>
            <p className="mt-2 text-muted-foreground">Eventos e ensaios abertos ao público.</p>
          </div>
          <Button asChild variant="ghost" size="sm" className="shrink-0">
            <Link to="/discover">Ver todos <ArrowRight aria-hidden="true" /></Link>
          </Button>
        </div>
        {!destaques ? (
          <AlbumGridSkeleton count={6} />
        ) : destaques.length === 0 ? (
          <div className="rounded-2xl border border-dashed p-12 text-center text-muted-foreground">
            Ainda não há álbuns públicos. Se você recebeu um convite por e-mail, abra o link dele para ver o álbum do seu evento.
          </div>
        ) : (
          <div className={albumGridClass}>
            {destaques.map((a, i) => (
              <AlbumCard key={a.ID} album={a} fotografo={nomes.get(a.IDFotografo)} eager={i < 3} />
            ))}
          </div>
        )}
      </section>

      {/* ─── Fotógrafos (apenas no modo SaaS) ─────────────────────────────── */}
      {topFotografos && topFotografos.length > 0 && (
        <section aria-labelledby="titulo-fotografos" className="mt-16">
          <div className="mb-8 flex items-end justify-between gap-4">
            <h2 id="titulo-fotografos" className="text-3xl md:text-4xl">Fotógrafos</h2>
            <Button asChild variant="ghost" size="sm" className="shrink-0">
              <Link to="/discover?aba=fotografos">Ver todos <ArrowRight aria-hidden="true" /></Link>
            </Button>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            {topFotografos.map((f) => (
              <Link key={f.ID} to={`/p/${f.ID}`} className="group flex items-center gap-4 rounded-2xl border bg-card p-4 shadow-sm transition-colors hover:border-primary">
                <Avatar nome={f.Nome} src={f.FotoPerfil?.Valid ? f.FotoPerfil.String : null} />
                <div className="min-w-0">
                  <h3 className="truncate font-display text-lg font-bold group-hover:text-primary">{f.Nome}</h3>
                  <p className="text-sm text-muted-foreground">
                    {f.TotalAlbuns} {f.TotalAlbuns === 1 ? 'álbum público' : 'álbuns públicos'}
                  </p>
                </div>
              </Link>
            ))}
          </div>
        </section>
      )}
    </PublicOrAppLayout>
  )
}
