import SkeletonImage from '@/components/SkeletonImage'
import { cn } from '@/lib/utils'

interface Props {
  nome: string
  src?: string | null
  /** Dimensões e tamanho do texto, ex.: "h-14 w-14 text-xl". */
  className?: string
}

/** Foto de perfil, ou a inicial do nome. Decorativo: o nome sempre aparece ao lado. */
export default function Avatar({ nome, src, className }: Props) {
  return (
    <div
      aria-hidden="true"
      className={cn(
        'flex h-14 w-14 shrink-0 items-center justify-center overflow-hidden rounded-full bg-secondary font-display text-xl text-muted-foreground',
        className
      )}
    >
      {src ? <SkeletonImage src={src} alt="" className="object-cover" /> : nome.trim().charAt(0).toUpperCase()}
    </div>
  )
}
