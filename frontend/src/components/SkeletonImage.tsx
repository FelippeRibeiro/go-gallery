import { useState } from 'react'
import { ImageOff } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'

interface Props extends React.ImgHTMLAttributes<HTMLImageElement> {
  /** Classes do contêiner, que dita o layout; por padrão preenche o pai. */
  wrapperClassName?: string
}

/**
 * Substituto de <img> que mostra um skeleton enquanto o arquivo carrega e um
 * ícone de fallback se o carregamento falhar. O skeleton é um overlay — as
 * classes passadas em className continuam valendo só para o <img>.
 */
export default function SkeletonImage({ wrapperClassName, className, alt, src, onLoad, onError, ...props }: Props) {
  // Guarda o src em vez de um booleano: se ele mudar, o estado recomeça sozinho.
  const [loadedSrc, setLoadedSrc] = useState<string>()
  const [failedSrc, setFailedSrc] = useState<string>()
  const loaded = !!src && loadedSrc === src
  const failed = !src || failedSrc === src

  return (
    <div className={cn('relative h-full w-full overflow-hidden', wrapperClassName)}>
      {!failed && (
        <img
          {...props}
          src={src}
          alt={alt}
          draggable={false}
          // imagens vindas do cache podem não disparar onLoad após o mount
          ref={(img) => { if (img?.complete && img.naturalWidth > 0) setLoadedSrc(src) }}
          onLoad={(e) => { setLoadedSrc(src); onLoad?.(e) }}
          onError={(e) => { setFailedSrc(src); onError?.(e) }}
          className={cn('h-full w-full', className)}
        />
      )}
      {!loaded && !failed && <Skeleton className="absolute inset-0 rounded-none" />}
      {failed && (
        <div
          className="absolute inset-0 flex items-center justify-center bg-secondary"
          {...(alt ? { role: 'img', 'aria-label': `${alt} (imagem indisponível)` } : { 'aria-hidden': true })}
        >
          <ImageOff aria-hidden="true" strokeWidth={1.5} className="h-6 w-6 text-muted-foreground" />
        </div>
      )}
    </div>
  )
}
