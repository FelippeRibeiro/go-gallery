import { useEffect, useRef, useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { ChevronLeft, ChevronRight, ImageOff, Loader2, X, ZoomIn, ZoomOut } from 'lucide-react'
import { cn } from '@/lib/utils'

export interface LightboxPhoto {
  id: number
  url: string
  /** Descrição da foto; sem ela, usa "Foto X de Y". */
  alt?: string
}

interface Props {
  photos: LightboxPhoto[]
  initialIndex: number
  onClose: () => void
}

interface Transform { scale: number; x: number; y: number }

const MAX_SCALE = 6
const RESET: Transform = { scale: 1, x: 0, y: 0 }

/** Muda a escala mantendo fixo o ponto (cx, cy), medido a partir do centro. */
function zoomAt(t: Transform, scale: number, cx = 0, cy = 0): Transform {
  const next = Math.max(1, Math.min(MAX_SCALE, scale))
  if (next === 1) return RESET
  const k = next / t.scale
  return { scale: next, x: cx - k * (cx - t.x), y: cy - k * (cy - t.y) }
}

const controlClass =
  'flex h-11 w-11 items-center justify-center rounded-full bg-black/60 text-white transition-colors hover:bg-black/90 aria-disabled:cursor-default aria-disabled:opacity-30'

export default function Lightbox({ photos, initialIndex, onClose }: Props) {
  const [index, setIndex] = useState(initialIndex)
  const [transform, setTransform] = useState<Transform>(RESET)
  const [dragging, setDragging] = useState(false)
  // id da última foto carregada — comparar com a atual evita resetar via effect
  const [loadedId, setLoadedId] = useState<number | null>(null)
  const [failedId, setFailedId] = useState<number | null>(null)
  // Quem tinha o foco ao abrir, para devolvê-lo ao fechar
  const [opener] = useState(() => document.activeElement as HTMLElement | null)
  // Em estado, e não em ref: o portal só monta a área depois do primeiro effect
  const [area, setArea] = useState<HTMLDivElement | null>(null)

  const dragRef = useRef<{ sx: number; sy: number; ox: number; oy: number } | null>(null)
  const touchRef = useRef({ pinchDist: 0, startX: 0, startY: 0, multi: false })

  const { scale } = transform
  const total = photos.length
  const photo = photos[index]
  const canPrev = index > 0
  const canNext = index < total - 1

  const goTo = (i: number) => {
    if (i < 0 || i >= total) return
    setIndex(i)
    setTransform(RESET)
  }
  const zoomBy = (delta: number) => setTransform((t) => zoomAt(t, t.scale + delta))

  // Posição do ponteiro em relação ao centro da área
  const fromCenter = (x: number, y: number): [number, number] => {
    const r = area?.getBoundingClientRect()
    return r ? [x - r.left - r.width / 2, y - r.top - r.height / 2] : [0, 0]
  }

  useEffect(() => {
    const handle = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return
      if (e.key === 'ArrowLeft') goTo(index - 1)
      else if (e.key === 'ArrowRight') goTo(index + 1)
      else if (e.key === 'Home') goTo(0)
      else if (e.key === 'End') goTo(total - 1)
      else if (e.key === '+' || e.key === '=') zoomBy(0.5)
      else if (e.key === '-') zoomBy(-0.5)
      else return
      e.preventDefault()
    }
    window.addEventListener('keydown', handle)
    return () => window.removeEventListener('keydown', handle)
  }, [index, total])

  // Deixa as fotos vizinhas no cache para a troca ser imediata
  const prevUrl = photos[index - 1]?.url
  const nextUrl = photos[index + 1]?.url
  useEffect(() => {
    for (const url of [nextUrl, prevUrl]) if (url) new Image().src = url
  }, [prevUrl, nextUrl])

  // onWheel do React é passivo e não permite preventDefault
  useEffect(() => {
    if (!area) return
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      const [cx, cy] = fromCenter(e.clientX, e.clientY)
      setTransform((t) => zoomAt(t, t.scale * (e.deltaY < 0 ? 1.12 : 0.89), cx, cy))
    }
    area.addEventListener('wheel', onWheel, { passive: false })
    return () => area.removeEventListener('wheel', onWheel)
  }, [area])

  // ── Arrastar a foto ampliada ─────────────────────────────────────────────────
  const startDrag = (x: number, y: number) => {
    dragRef.current = { sx: x, sy: y, ox: transform.x, oy: transform.y }
    setDragging(true)
  }
  const moveDrag = (x: number, y: number) => {
    const d = dragRef.current
    if (d) setTransform((t) => ({ ...t, x: d.ox + x - d.sx, y: d.oy + y - d.sy }))
  }
  const stopDrag = () => { dragRef.current = null; setDragging(false) }

  // ── Toque: deslizar troca de foto, pinça amplia ──────────────────────────────
  const pinch = (touches: React.TouchList) => ({
    dist: Math.hypot(touches[0].clientX - touches[1].clientX, touches[0].clientY - touches[1].clientY),
    center: fromCenter((touches[0].clientX + touches[1].clientX) / 2, (touches[0].clientY + touches[1].clientY) / 2),
  })

  const onTouchStart = (e: React.TouchEvent) => {
    const t = touchRef.current
    if (e.touches.length === 1) {
      const { clientX, clientY } = e.touches[0]
      Object.assign(t, { startX: clientX, startY: clientY, multi: false })
      if (scale > 1) startDrag(clientX, clientY)
    } else if (e.touches.length === 2) {
      stopDrag()
      t.multi = true
      t.pinchDist = pinch(e.touches).dist
    }
  }

  const onTouchMove = (e: React.TouchEvent) => {
    const t = touchRef.current
    if (e.touches.length === 1) {
      moveDrag(e.touches[0].clientX, e.touches[0].clientY)
    } else if (e.touches.length === 2 && t.pinchDist > 0) {
      const { dist, center } = pinch(e.touches)
      const factor = dist / t.pinchDist
      t.pinchDist = dist
      setTransform((prev) => zoomAt(prev, prev.scale * factor, ...center))
    }
  }

  const onTouchEnd = (e: React.TouchEvent) => {
    const t = touchRef.current
    stopDrag()
    if (e.touches.length > 0 || t.multi || scale > 1) return
    const dx = e.changedTouches[0].clientX - t.startX
    const dy = e.changedTouches[0].clientY - t.startY
    if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy)) goTo(index + (dx < 0 ? 1 : -1))
  }

  if (!photo) return null

  return (
    <Dialog.Root open onOpenChange={(open) => { if (!open) onClose() }}>
      <Dialog.Portal>
        <Dialog.Content
          aria-describedby={undefined}
          onOpenAutoFocus={(e) => { e.preventDefault(); (e.currentTarget as HTMLElement).focus() }}
          onCloseAutoFocus={(e) => { e.preventDefault(); opener?.focus() }}
          className="fixed inset-0 z-[60] select-none bg-black outline-none"
        >
          <Dialog.Title className="sr-only">Visualizador de fotos</Dialog.Title>

          <div
            ref={setArea}
            className="absolute inset-0 flex touch-none items-center justify-center overflow-hidden"
            style={{ cursor: scale > 1 ? (dragging ? 'grabbing' : 'grab') : 'zoom-in' }}
            onMouseDown={(e) => { if (scale > 1) { e.preventDefault(); startDrag(e.clientX, e.clientY) } }}
            onMouseMove={(e) => moveDrag(e.clientX, e.clientY)}
            onMouseUp={stopDrag}
            onMouseLeave={stopDrag}
            onDoubleClick={(e) => {
              const [cx, cy] = fromCenter(e.clientX, e.clientY)
              setTransform((t) => (t.scale > 1 ? RESET : zoomAt(t, 2.5, cx, cy)))
            }}
            onTouchStart={onTouchStart}
            onTouchMove={onTouchMove}
            onTouchEnd={onTouchEnd}
            onTouchCancel={stopDrag}
          >
            {failedId === photo.id ? (
              <div role="alert" className="flex flex-col items-center gap-3 text-sm text-white/80">
                <ImageOff aria-hidden="true" strokeWidth={1.5} className="h-8 w-8" />
                Não foi possível carregar esta foto.
              </div>
            ) : (
              <>
                {loadedId !== photo.id && (
                  <Loader2 aria-hidden="true" className="pointer-events-none absolute left-1/2 top-1/2 -ml-4 -mt-4 h-8 w-8 animate-spin text-white/60" />
                )}
                <img
                  key={photo.id}
                  src={photo.url}
                  alt={photo.alt || `Foto ${index + 1} de ${total}`}
                  ref={(img) => { if (img?.complete && img.naturalWidth > 0) setLoadedId(photo.id) }}
                  onLoad={() => setLoadedId(photo.id)}
                  onError={() => setFailedId(photo.id)}
                  className="pointer-events-none max-h-full max-w-full object-contain"
                  style={{
                    transform: `translate(${transform.x}px, ${transform.y}px) scale(${scale})`,
                    transition: dragging ? 'none' : 'transform 0.08s ease-out',
                  }}
                  draggable={false}
                />
              </>
            )}
          </div>

          <Dialog.Close aria-label="Fechar" className={cn(controlClass, 'absolute right-3 top-3')}>
            <X className="h-5 w-5" />
          </Dialog.Close>

          {/* Desativados em vez de removidos nas pontas: assim não perdem o foco */}
          {total > 1 && (
            <>
              <button
                type="button"
                aria-label="Foto anterior"
                aria-disabled={!canPrev}
                onClick={() => goTo(index - 1)}
                className={cn(controlClass, 'absolute left-3 top-1/2 -translate-y-1/2')}
              >
                <ChevronLeft className="h-6 w-6" />
              </button>
              <button
                type="button"
                aria-label="Próxima foto"
                aria-disabled={!canNext}
                onClick={() => goTo(index + 1)}
                className={cn(controlClass, 'absolute right-3 top-1/2 -translate-y-1/2')}
              >
                <ChevronRight className="h-6 w-6" />
              </button>
            </>
          )}

          <div className="absolute bottom-4 left-1/2 flex -translate-x-1/2 items-center whitespace-nowrap rounded-full bg-black/70 px-1 text-xs tabular-nums text-white">
            {total > 1 && (
              <span aria-live="polite" className="border-r border-white/20 px-4">
                <span className="sr-only">Foto </span>{index + 1} de {total}
              </span>
            )}
            <button type="button" aria-label="Reduzir" aria-disabled={scale <= 1} onClick={() => zoomBy(-0.5)} className={cn(controlClass, 'bg-transparent')}>
              <ZoomOut className="h-4 w-4" />
            </button>
            <button type="button" aria-label={`Ampliação ${Math.round(scale * 100)}%, voltar a 100%`} onClick={() => setTransform(RESET)} className="h-11 min-w-12 rounded-full text-center">
              {Math.round(scale * 100)}%
            </button>
            <button type="button" aria-label="Ampliar" aria-disabled={scale >= MAX_SCALE} onClick={() => zoomBy(0.5)} className={cn(controlClass, 'bg-transparent')}>
              <ZoomIn className="h-4 w-4" />
            </button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
