import { useEffect, useState } from 'react'
import { useParams, Link } from 'react-router-dom'
import { ArrowLeft, CloudOff, Images, UserX } from 'lucide-react'
import { getPublicPhotographer } from '@/api/albums'
import AlbumCard, { AlbumGridSkeleton, albumGridClass } from '@/components/AlbumCard'
import Avatar from '@/components/Avatar'
import PublicOrAppLayout from '@/components/PublicOrAppLayout'
import StateMessage from '@/components/StateMessage'
import type { FotografoPublicoResponse } from '@/types'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

export default function PublicPhotographer() {
  const { id } = useParams<{ id: string }>()
  const [data, setData] = useState<FotografoPublicoResponse | null>(null)
  const [erro, setErro] = useState<'inexistente' | 'falha' | null>(null)
  const [tentativa, setTentativa] = useState(0)

  useEffect(() => {
    let atual = true
    setData(null)
    setErro(null)
    getPublicPhotographer(Number(id))
      .then((d) => { if (atual) setData(d) })
      .catch((e) => {
        const status = e?.response?.status
        if (atual) setErro(status === 404 || status === 400 ? 'inexistente' : 'falha')
      })
    return () => { atual = false }
  }, [id, tentativa])

  const f = data?.fotografo
  const bio = f?.bio?.Valid ? f.bio.String : ''
  const total = data?.albums.length ?? 0

  return (
    <PublicOrAppLayout>
      <div className="mx-auto max-w-6xl">
        <Link
          to="/discover?aba=fotografos"
          className="mb-6 inline-flex min-h-10 items-center gap-2 rounded-sm text-sm text-muted-foreground transition-colors hover:text-foreground"
        >
          <ArrowLeft aria-hidden="true" className="h-4 w-4" />
          Fotógrafos
        </Link>

        {erro === 'inexistente' && (
          <StateMessage
            icon={UserX}
            title="Fotógrafo não encontrado"
            description="O endereço pode estar errado ou a conta não existe mais."
            action={<Button variant="outline" asChild><Link to="/discover">Ver álbuns públicos</Link></Button>}
          />
        )}
        {erro === 'falha' && (
          <StateMessage
            tone="error"
            icon={CloudOff}
            title="Não foi possível carregar o perfil"
            description="Verifique sua conexão e tente de novo."
            action={<Button variant="outline" onClick={() => setTentativa((t) => t + 1)}>Tentar de novo</Button>}
          />
        )}

        {!erro && !data && (
          <>
            <div className="mb-12 flex items-center gap-5">
              <Skeleton className="h-20 w-20 rounded-full" />
              <Skeleton className="h-9 w-56" />
            </div>
            <AlbumGridSkeleton count={3} />
          </>
        )}

        {f && data && (
          <>
            <header className="mb-12 flex flex-col gap-5 sm:flex-row sm:items-start">
              <Avatar
                nome={f.nome}
                src={f.foto_perfil?.Valid ? f.foto_perfil.String : null}
                className="h-20 w-20 text-3xl md:h-28 md:w-28 md:text-4xl"
              />
              <div className="min-w-0">
                <h1 className="break-words text-4xl leading-tight md:text-5xl">{f.nome}</h1>
                <p className="mt-2 text-sm text-muted-foreground">
                  {total} {total === 1 ? 'álbum público' : 'álbuns públicos'}
                </p>
                {bio && <p className="mt-4 max-w-prose whitespace-pre-line leading-relaxed">{bio}</p>}
              </div>
            </header>

            {total === 0 ? (
              <StateMessage icon={Images} title="Nenhum álbum público ainda" />
            ) : (
              <div className={albumGridClass}>
                {data.albums.map((a, i) => <AlbumCard key={a.ID} album={a} eager={i < 3} />)}
              </div>
            )}
          </>
        )}
      </div>
    </PublicOrAppLayout>
  )
}
