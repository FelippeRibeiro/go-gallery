import { useRef, useState } from 'react'
import { Camera, Loader2, ScanFace, SearchX, Upload } from 'lucide-react'
import { toast } from 'sonner'
import { unlockAlbumFaces, type UnlockRosto } from '@/api/faces'
import { apiError } from '@/lib/format'
import type { Album } from '@/types'
import { Button } from '@/components/ui/button'
import SkeletonImage from '@/components/SkeletonImage'
import CameraCapture from '@/components/CameraCapture'

/**
 * Portão de um álbum liberado por rosto: a pessoa envia uma selfie (arquivo ou
 * câmera) e, se for reconhecida nas fotos, o álbum devolve só as fotos em que ela
 * aparece e o token que autoriza comprá-las.
 */
export default function FaceGate({ album, onUnlocked }: { album: Album; onUnlocked: (dados: UnlockRosto) => void }) {
  const [arquivo, setArquivo] = useState<File | null>(null)
  const [preview, setPreview] = useState('')
  const [autorizo, setAutorizo] = useState(false)
  const [buscando, setBuscando] = useState(false)
  const [naoAchou, setNaoAchou] = useState(false)
  const [camera, setCamera] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)

  const escolher = (f: File) => {
    setArquivo(f)
    setNaoAchou(false)
    setPreview((anterior) => {
      if (anterior) URL.revokeObjectURL(anterior)
      return URL.createObjectURL(f)
    })
  }

  const buscar = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!arquivo || !autorizo) return
    setBuscando(true)
    setNaoAchou(false)
    try {
      const r = await unlockAlbumFaces(album.ID, arquivo)
      if (!r.encontrou || r.fotos.length === 0) {
        setNaoAchou(true)
        return
      }
      onUnlocked(r)
    } catch (err) {
      toast.error(apiError(err, 'Não foi possível fazer o reconhecimento. Tente de novo em instantes.'))
    } finally {
      setBuscando(false)
    }
  }

  return (
    <div className="mx-auto max-w-md space-y-6 py-8">
      {album.CapaUrl?.Valid && (
        <div className="h-40 w-full overflow-hidden rounded-xl">
          <SkeletonImage src={album.CapaUrl.String} alt="Capa" className="object-cover" />
        </div>
      )}

      <div className="space-y-2 text-center">
        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-primary/10 text-primary">
          <ScanFace className="h-6 w-6" aria-hidden="true" />
        </div>
        <h1 className="font-display text-2xl font-extrabold tracking-tight">{album.Titulo}</h1>
        <p className="text-sm text-muted-foreground">
          Este álbum é liberado por reconhecimento facial. Envie uma selfie para ver as fotos em que você aparece — só você consegue vê-las.
        </p>
      </div>

      <form onSubmit={buscar} className="space-y-4">
        <input
          ref={inputRef}
          type="file"
          accept="image/jpeg,image/png,image/webp"
          className="hidden"
          onChange={(e) => { const f = e.target.files?.[0]; if (f) escolher(f) }}
        />

        {preview ? (
          <div className="mx-auto h-44 w-44 overflow-hidden rounded-xl border">
            <img src={preview} alt="Sua selfie" className="h-full w-full object-cover" />
          </div>
        ) : (
          <button
            type="button"
            onClick={() => inputRef.current?.click()}
            className="flex w-full flex-col items-center justify-center gap-2 rounded-xl border-2 border-dashed border-border p-8 text-muted-foreground transition-colors hover:border-primary/50 hover:text-foreground"
          >
            <Upload className="h-6 w-6" aria-hidden="true" />
            <span className="text-sm">Escolher uma foto</span>
          </button>
        )}

        <div className="flex flex-wrap justify-center gap-2">
          <Button type="button" variant="outline" disabled={buscando} onClick={() => setCamera(true)}>
            <Camera /> Usar câmera
          </Button>
          {arquivo && (
            <Button type="button" variant="outline" disabled={buscando} onClick={() => inputRef.current?.click()}>
              <Upload /> Enviar outra
            </Button>
          )}
        </div>

        <label className="flex items-start gap-2 text-xs text-muted-foreground">
          <input
            type="checkbox"
            checked={autorizo}
            onChange={(e) => setAutorizo(e.target.checked)}
            className="mt-0.5 h-4 w-4 shrink-0 rounded border-border"
          />
          <span>Autorizo o uso desta foto apenas para o reconhecimento. Ela não é armazenada.</span>
        </label>

        {naoAchou && (
          <div className="flex items-center gap-2 rounded-lg bg-muted p-4 text-sm text-muted-foreground">
            <SearchX className="h-5 w-5 shrink-0" aria-hidden="true" />
            Não encontramos você neste álbum. Tente outra foto, de frente e bem iluminada.
          </div>
        )}

        <Button type="submit" size="lg" className="w-full" disabled={!arquivo || !autorizo || buscando}>
          {buscando ? <Loader2 className="animate-spin" /> : <ScanFace />}
          {buscando ? 'Reconhecendo…' : 'Ver minhas fotos'}
        </Button>
      </form>

      <CameraCapture open={camera} onClose={() => setCamera(false)} onCapture={escolher} />
    </div>
  )
}
