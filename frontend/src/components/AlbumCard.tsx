import { Link } from 'react-router-dom'
import { Images, ScanFace } from 'lucide-react'
import SkeletonImage from '@/components/SkeletonImage'
import { Skeleton } from '@/components/ui/skeleton'
import { rotuloAcesso } from '@/lib/acesso'
import { formatEventDate } from '@/lib/dates'
import { formatBRL } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { Album } from '@/types'

interface Props {
  album: Album
  /** Nome do fotógrafo, quando conhecido. */
  fotografo?: string
  /** Mostra se o álbum é público ou privado (painel do fotógrafo). */
  showVisibility?: boolean
  /** Primeiras capas da página: carregam sem esperar a rolagem. */
  eager?: boolean
  /** Formato maior, com foto e texto lado a lado em telas largas. */
  featured?: boolean
}

export function albumPrice(album: Album): string {
  return album.Lote
    ? `${formatBRL(album.ValorAlbum)} o álbum`
    : `${formatBRL(album.ValorUnitarioFotografia)} por foto`
}

export default function AlbumCard({ album, fotografo, showVisibility, eager, featured }: Props) {
  const acesso = rotuloAcesso(album)
  const descricao = album.Descricao?.Valid ? album.Descricao.String : ''

  return (
    <Link
      to={`/albums/${album.ID}`}
      className={cn('group block rounded-lg', featured && 'md:grid md:grid-cols-[2fr_1fr] md:items-end md:gap-8')}
    >
      <div className="aspect-[3/2] overflow-hidden rounded-lg bg-secondary">
        {album.CapaUrl?.Valid ? (
          <SkeletonImage
            src={album.CapaUrl.String}
            alt=""
            loading={eager || featured ? 'eager' : 'lazy'}
            className="object-cover transition-transform duration-500 can-hover:group-hover:scale-[1.02]"
          />
        ) : (
          <div className="flex h-full w-full items-center justify-center">
            <Images aria-hidden="true" strokeWidth={1.25} className="h-10 w-10 text-muted-foreground/60" />
          </div>
        )}
      </div>

      <div className={cn('pt-3', featured && 'md:pb-1 md:pt-0')}>
        <h2
          className={cn(
            'font-display leading-snug underline-offset-4 decoration-primary group-hover:underline',
            featured ? 'line-clamp-3 text-2xl md:text-3xl' : 'line-clamp-2 text-lg'
          )}
        >
          {album.Titulo}
        </h2>
        <p className="mt-1 text-sm text-muted-foreground">
          {formatEventDate(album.DataEvento)}
          {fotografo && <> · {fotografo}</>}
        </p>
        {featured && descricao && <p className="mt-3 line-clamp-3 text-sm text-muted-foreground">{descricao}</p>}
        <div className={cn('flex items-center justify-between gap-3 text-sm', featured ? 'mt-3' : 'mt-1')}>
          <span>{albumPrice(album)}</span>
          {showVisibility && (
            <span className="flex items-center gap-1.5 text-muted-foreground">
              <acesso.Icone aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
              {acesso.texto}
            </span>
          )}
          {!showVisibility && album.PrivadoRosto && (
            <span className="flex items-center gap-1.5 text-muted-foreground">
              <ScanFace aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
              Fotos com selfie
            </span>
          )}
        </div>
      </div>
    </Link>
  )
}

export const albumGridClass = 'grid grid-cols-1 gap-x-6 gap-y-10 sm:grid-cols-2 lg:grid-cols-3'

export function AlbumGridSkeleton({ count = 6 }: { count?: number }) {
  return (
    <div role="status" className={albumGridClass}>
      <span className="sr-only">Carregando álbuns…</span>
      {Array.from({ length: count }).map((_, i) => (
        <div key={i}>
          <Skeleton className="aspect-[3/2] w-full" />
          <Skeleton className="mt-4 h-5 w-3/4" />
          <Skeleton className="mt-2 h-4 w-1/2" />
        </div>
      ))}
    </div>
  )
}
