import { useEffect, useRef, useState } from 'react'
import { Camera, Loader2 } from 'lucide-react'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'

/**
 * Câmera embutida para a busca por rosto: mostra o vídeo com um contorno oval
 * para a pessoa centralizar o rosto (mais acerto no reconhecimento) e devolve a
 * foto capturada como um File JPEG. A imagem fica só no navegador até a busca.
 */
export default function CameraCapture({
  open,
  onClose,
  onCapture,
}: {
  open: boolean
  onClose: () => void
  onCapture: (file: File) => void
}) {
  const videoRef = useRef<HTMLVideoElement>(null)
  const streamRef = useRef<MediaStream | null>(null)
  const [erro, setErro] = useState('')
  const [pronto, setPronto] = useState(false)

  useEffect(() => {
    if (!open) return
    let cancelado = false
    setErro('')
    setPronto(false)

    if (!navigator.mediaDevices?.getUserMedia) {
      setErro('Este navegador não dá acesso à câmera. Envie uma foto do seu dispositivo.')
      return
    }
    navigator.mediaDevices
      .getUserMedia({ video: { facingMode: 'user', width: { ideal: 1280 }, height: { ideal: 1280 } }, audio: false })
      .then((stream) => {
        if (cancelado) {
          stream.getTracks().forEach((t) => t.stop())
          return
        }
        streamRef.current = stream
        if (videoRef.current) {
          videoRef.current.srcObject = stream
          videoRef.current.onloadedmetadata = () => setPronto(true)
        }
      })
      .catch((e: unknown) => {
        const nome = e instanceof DOMException ? e.name : ''
        setErro(
          nome === 'NotAllowedError'
            ? 'Permissão da câmera negada. Libere o acesso à câmera no navegador e tente de novo.'
            : 'Não foi possível abrir a câmera. Verifique se há uma câmera disponível ou envie uma foto.'
        )
      })

    return () => {
      cancelado = true
      streamRef.current?.getTracks().forEach((t) => t.stop())
      streamRef.current = null
    }
  }, [open])

  const capturar = () => {
    const v = videoRef.current
    if (!v || !v.videoWidth) return
    const canvas = document.createElement('canvas')
    canvas.width = v.videoWidth
    canvas.height = v.videoHeight
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.drawImage(v, 0, 0, canvas.width, canvas.height)
    canvas.toBlob(
      (blob) => {
        if (!blob) return
        onCapture(new File([blob], `selfie-${Date.now()}.jpg`, { type: 'image/jpeg' }))
        onClose()
      },
      'image/jpeg',
      0.92
    )
  }

  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) onClose() }}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>Tirar uma selfie</DialogTitle>
          <DialogDescription>Centralize o rosto no contorno, com boa luz e olhando para a câmera.</DialogDescription>
        </DialogHeader>

        {erro ? (
          <p role="alert" className="rounded-lg bg-destructive/10 p-4 text-sm text-destructive">{erro}</p>
        ) : (
          <div className="relative mx-auto aspect-[3/4] w-full overflow-hidden rounded-xl bg-black">
            {/* O espelhamento deixa a selfie natural; a captura usa o mesmo quadro. */}
            <video ref={videoRef} autoPlay playsInline muted className="h-full w-full object-cover [transform:scaleX(-1)]" />
            <div aria-hidden="true" className="pointer-events-none absolute inset-0 flex items-center justify-center">
              <div className="h-[72%] w-[58%] rounded-[50%] border-2 border-white/85 shadow-[0_0_0_9999px_rgba(0,0,0,0.45)]" />
            </div>
            {!pronto && (
              <div className="absolute inset-0 flex items-center justify-center">
                <Loader2 aria-hidden="true" className="h-6 w-6 animate-spin text-white" />
              </div>
            )}
          </div>
        )}

        <Button onClick={capturar} disabled={!pronto || !!erro} size="lg">
          <Camera aria-hidden="true" /> Capturar
        </Button>
      </DialogContent>
    </Dialog>
  )
}
