import { useRef, useState } from 'react'
import { Images, Loader2, Trash2 } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { Button } from '@/components/ui/button'
import Lightbox from '@/components/Lightbox'
import SkeletonImage from '@/components/SkeletonImage'
import StateMessage from '@/components/StateMessage'
import type { Foto } from '@/types'

interface Props {
  fotos: Foto[]
  loading?: boolean
  onDelete?: (foto: Foto) => Promise<void>
}

const gridClass = 'grid grid-cols-2 gap-2 sm:grid-cols-3 sm:gap-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6'

function PhotoItem({
  foto,
  alt,
  onDelete,
  onOpen,
}: {
  foto: Foto
  alt: string
  onDelete?: (foto: Foto) => Promise<void>
  onOpen: () => void
}) {
  const [confirming, setConfirming] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const deleteRef = useRef<HTMLButtonElement>(null)

  const cancel = () => {
    setConfirming(false)
    deleteRef.current?.focus()
  }

  const handleDelete = async () => {
    if (!onDelete) return
    setDeleting(true)
    try {
      await onDelete(foto)
    } finally {
      setDeleting(false)
      setConfirming(false)
    }
  }

  return (
    <div className="group relative aspect-square overflow-hidden rounded-lg bg-secondary">
      <button
        type="button"
        onClick={onOpen}
        aria-label={`Ampliar: ${alt}`}
        className="block h-full w-full cursor-zoom-in focus-visible:outline-offset-[-2px]"
      >
        <SkeletonImage src={foto.UrlBaixa} alt="" className="object-cover" loading="lazy" />
      </button>

      {onDelete && (
        <button
          ref={deleteRef}
          type="button"
          aria-label={`Excluir: ${alt}`}
          onClick={() => setConfirming(true)}
          className="absolute bottom-1.5 right-1.5 flex h-9 w-9 items-center justify-center rounded-md bg-black/70 text-white transition-opacity hover:bg-black can-hover:opacity-0 can-hover:focus-visible:opacity-100 can-hover:group-hover:opacity-100"
        >
          <Trash2 className="h-4 w-4" />
        </button>
      )}

      {confirming && (
        <div
          role="group"
          aria-label={`Excluir: ${alt}`}
          onKeyDown={(e) => { if (e.key === 'Escape' && !deleting) cancel() }}
          className="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/85 p-2"
        >
          <p className="text-sm text-white">Excluir esta foto?</p>
          <Button size="sm" variant="destructive" className="w-24" disabled={deleting} onClick={handleDelete}>
            {deleting && <Loader2 className="animate-spin" />}
            Excluir
          </Button>
          <Button size="sm" variant="secondary" className="w-24" autoFocus disabled={deleting} onClick={cancel}>
            Cancelar
          </Button>
        </div>
      )}
    </div>
  )
}

export default function PhotoGrid({ fotos, loading, onDelete }: Props) {
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null)

  if (loading) {
    return (
      <div role="status" className={gridClass}>
        <span className="sr-only">Carregando fotos…</span>
        {Array.from({ length: 12 }).map((_, i) => (
          <Skeleton key={i} className="aspect-square rounded-lg" />
        ))}
      </div>
    )
  }

  if (fotos.length === 0) {
    return <StateMessage icon={Images} title="Nenhuma foto neste álbum ainda" />
  }

  const lightboxPhotos = fotos.map((f, i) => ({
    id: f.ID,
    url: f.UrlBaixa,
    alt: (f.Descricao?.Valid && f.Descricao.String) || `Foto ${i + 1} de ${fotos.length}`,
  }))

  return (
    <>
      <div className={gridClass}>
        {fotos.map((foto, i) => (
          <PhotoItem
            key={foto.ID}
            foto={foto}
            alt={lightboxPhotos[i].alt}
            onDelete={onDelete}
            onOpen={() => setLightboxIndex(i)}
          />
        ))}
      </div>

      {lightboxIndex !== null && (
        <Lightbox
          photos={lightboxPhotos}
          initialIndex={lightboxIndex}
          onClose={() => setLightboxIndex(null)}
        />
      )}
    </>
  )
}
