import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Camera, Loader2, ScanFace, SearchX, Upload } from 'lucide-react'
import { searchFaces, type AlbumEncontrado, type ResultadoRosto } from '@/api/faces'
import { buscaRostoGuardada, guardarBuscaRosto } from '@/lib/faceSession'
import { albumPrice } from '@/components/AlbumCard'
import CameraCapture from '@/components/CameraCapture'
import PublicOrAppLayout from '@/components/PublicOrAppLayout'
import Lightbox from '@/components/Lightbox'
import PageHeader from '@/components/PageHeader'
import SkeletonImage from '@/components/SkeletonImage'
import StateMessage from '@/components/StateMessage'
import { Button } from '@/components/ui/button'
import { useAuth } from '@/context/AuthContext'
import { formatEventDate } from '@/lib/dates'
import { apiError } from '@/lib/format'

// Fotos que chegam já marcadas no álbum; as duvidosas só entram se não houver outras.
function fotosMarcadas({ album, fotos }: AlbumEncontrado) {
  if (album.Lote) return []
  const certas = fotos.filter((f) => f.provavel)
  return (certas.length ? certas : fotos).map((f) => f.id)
}

export default function FindMe() {
  const { user } = useAuth()
  // Visitante sem conta usa a chave 0. Ao voltar de um álbum, restaura a busca e
  // a foto de referência de quem a fez.
  const conta = user?.id ?? 0
  const guardado = buscaRostoGuardada(conta)
  const [arquivo, setArquivo] = useState<File | null>(guardado?.arquivo ?? null)
  const [previa, setPrevia] = useState('')
  const [autorizo, setAutorizo] = useState(!!guardado)
  const [buscando, setBuscando] = useState(false)
  const [erro, setErro] = useState('')
  const [resultado, setResultado] = useState<ResultadoRosto | null>(guardado?.resultado ?? null)
  const [aberta, setAberta] = useState<{ album: number; indice: number } | null>(null)
  const [camera, setCamera] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!arquivo) { setPrevia(''); return }
    const url = URL.createObjectURL(arquivo)
    setPrevia(url)
    return () => URL.revokeObjectURL(url)
  }, [arquivo])

  const buscar = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!arquivo) return
    setErro('')
    setResultado(null)
    setBuscando(true)
    try {
      const r = await searchFaces(arquivo)
      guardarBuscaRosto({ usuario: conta, resultado: r, arquivo })
      setResultado(r)
    } catch (err) {
      setErro(apiError(err, 'Não foi possível fazer a busca. Tente de novo em instantes.'))
    } finally {
      setBuscando(false)
    }
  }

  const total = resultado?.albuns.reduce((n, a) => n + a.fotos.length, 0) ?? 0
  const grupoAberto = aberta && resultado?.albuns.find((a) => a.album.ID === aberta.album)

  return (
    <PublicOrAppLayout>
      <div className="mx-auto max-w-6xl space-y-10">
        <PageHeader
          title="Buscar por rosto"
          description={total > 0 ? undefined : 'Envie uma foto sua e veja em quais fotos você aparece, nos álbuns públicos e nos que você tem acesso.'}
        />

        {/* Com fotos encontradas, o formulário sai da tela; sem nenhuma, fica para tentar de novo. */}
        {total === 0 && (
          <form onSubmit={buscar} className="flex max-w-2xl flex-col gap-5 rounded-lg border bg-card p-5 sm:flex-row">
            <input
              ref={inputRef}
              type="file"
              accept="image/jpeg,image/png,image/webp"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) { setArquivo(f); setErro('') }
                e.target.value = ''
              }}
            />
            <button
              type="button"
              onClick={() => inputRef.current?.click()}
              aria-label={arquivo ? 'Trocar a foto' : 'Escolher uma foto sua'}
              className="flex h-40 w-40 shrink-0 flex-col items-center justify-center gap-2 self-center overflow-hidden rounded-lg border border-dashed text-sm text-muted-foreground transition-colors hover:border-primary hover:text-foreground"
            >
              {previa
                ? <img src={previa} alt="Foto escolhida para a busca" className="h-full w-full object-cover" />
                : <><ScanFace aria-hidden="true" strokeWidth={1.5} className="h-8 w-8" />Escolher foto</>}
            </button>
            <div className="flex min-w-0 flex-1 flex-col gap-4">
              <p className="text-sm text-muted-foreground">
                Use uma foto de frente, com boa luz e em que só você apareça.
              </p>
              <label className="flex cursor-pointer items-start gap-3 text-sm">
                <input
                  type="checkbox"
                  checked={autorizo}
                  onChange={(e) => setAutorizo(e.target.checked)}
                  className="mt-0.5 h-4 w-4 shrink-0 accent-primary"
                />
                <span>
                  Esta foto é minha e autorizo comparar o meu rosto com as fotos do site.
                  <span className="mt-1 block text-xs text-muted-foreground">
                    A comparação é feita no nosso servidor. A sua foto não é guardada.
                  </span>
                </span>
              </label>
              <div className="flex flex-wrap gap-2">
                <Button type="submit" disabled={!arquivo || !autorizo || buscando}>
                  {buscando ? <Loader2 className="animate-spin" /> : <ScanFace />}
                  {buscando ? 'Buscando…' : 'Buscar minhas fotos'}
                </Button>
                <Button type="button" variant="outline" disabled={buscando} onClick={() => setCamera(true)}>
                  <Camera /> Usar câmera
                </Button>
                {arquivo && (
                  <Button type="button" variant="outline" disabled={buscando} onClick={() => inputRef.current?.click()}>
                    <Upload /> Enviar outra
                  </Button>
                )}
              </div>
              {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
            </div>
          </form>
        )}

        <div aria-live="polite" className="space-y-10">
          {resultado && resultado.pendentes > 0 && (
            <p className="text-sm text-muted-foreground">
              {resultado.pendentes === 1 ? '1 foto ainda está sendo analisada' : `${resultado.pendentes} fotos ainda estão sendo analisadas`}.
              {' '}Busque de novo em alguns minutos para incluí-las.
            </p>
          )}
          {resultado && total === 0 && (
            <StateMessage
              icon={SearchX}
              title="Não encontramos fotos suas"
              description="Tente outra foto, sem óculos escuros ou boné. Se o álbum do evento é privado, abra primeiro o convite do fotógrafo."
              action={<Button variant="outline" asChild><Link to="/discover">Ver álbuns públicos</Link></Button>}
            />
          )}
          {resultado && total > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h2 className="font-display text-2xl">
                {total === 1 ? '1 foto encontrada' : `${total} fotos encontradas`}
                {resultado.albuns.length > 1 && ` em ${resultado.albuns.length} álbuns`}
              </h2>
              <Button type="button" variant="outline" size="sm" onClick={() => setResultado(null)}>
                <ScanFace /> Nova busca
              </Button>
            </div>
          )}
          {resultado?.albuns.map((grupo) => (
            <section key={grupo.album.ID} aria-label={grupo.album.Titulo} className="space-y-4">
              <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
                <div className="min-w-0">
                  <h3 className="truncate font-display text-lg">{grupo.album.Titulo}</h3>
                  <p className="text-sm text-muted-foreground">
                    {formatEventDate(grupo.album.DataEvento)} · {albumPrice(grupo.album)}
                  </p>
                </div>
                <Button variant="outline" asChild className="shrink-0 self-start sm:self-auto">
                  <Link to={`/albums/${grupo.album.ID}`} state={{ selecionar: fotosMarcadas(grupo) }}>{grupo.album.Lote ? 'Abrir álbum' : 'Escolher no álbum'}</Link>
                </Button>
              </div>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
                {grupo.fotos.map((f, i) => (
                  <button
                    key={f.id}
                    type="button"
                    onClick={() => setAberta({ album: grupo.album.ID, indice: i })}
                    aria-label={`Ampliar foto ${i + 1} de ${grupo.fotos.length}${f.provavel ? '' : ' (talvez seja você)'}`}
                    className="relative block aspect-square cursor-zoom-in overflow-hidden rounded-lg bg-muted"
                  >
                    <SkeletonImage src={f.url_baixa} alt="" className="object-cover" loading="lazy" />
                    {!f.provavel && (
                      <span className="absolute left-2 top-2 rounded-full bg-background/90 px-2 py-0.5 text-xs">Talvez seja você</span>
                    )}
                  </button>
                ))}
              </div>
            </section>
          ))}
        </div>

        {aberta && grupoAberto && (
          <Lightbox
            photos={grupoAberto.fotos.map((f) => ({ id: f.id, url: f.url_baixa }))}
            initialIndex={aberta.indice}
            onClose={() => setAberta(null)}
          />
        )}

        <CameraCapture
          open={camera}
          onClose={() => setCamera(false)}
          onCapture={(f) => { setArquivo(f); setErro(''); setResultado(null) }}
        />
      </div>
    </PublicOrAppLayout>
  )
}
