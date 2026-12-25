import { useConfig } from '@/context/ConfigContext'
import { cn } from '@/lib/utils'

/** Marca: o logotipo enviado no painel ou uma cópia fotográfica com o nome. */
export default function Brand({ className }: { className?: string }) {
  const { config } = useConfig()
  if (config.logo_url) {
    return <img src={config.logo_url} alt={config.nome} className={cn('h-8 w-auto max-w-[180px] object-contain object-left', className)} />
  }
  return (
    <span className={cn('inline-flex min-w-0 items-center gap-2.5', className)}>
      <svg viewBox="0 0 20 24" className="h-6 w-5 shrink-0" aria-hidden="true">
        <path className="fill-foreground" d="M0 0h20v24H0z" />
        <path className="fill-primary" d="M2.5 2.5h15v14h-15z" />
      </svg>
      <span className="truncate font-display text-xl leading-tight">{config.nome}</span>
    </span>
  )
}
