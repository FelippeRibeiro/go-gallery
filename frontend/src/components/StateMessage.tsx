import type { LucideIcon } from 'lucide-react'
import { cn } from '@/lib/utils'

interface Props {
  icon?: LucideIcon
  title: string
  description?: React.ReactNode
  /** Botões ou links com o próximo passo. */
  action?: React.ReactNode
  /** Erros são anunciados por leitores de tela assim que aparecem. */
  tone?: 'default' | 'error'
  className?: string
}

/** Estado vazio ou de erro de uma lista ou página. */
export default function StateMessage({ icon: Icon, title, description, action, tone = 'default', className }: Props) {
  return (
    <div
      role={tone === 'error' ? 'alert' : undefined}
      className={cn('flex flex-col items-center rounded-lg border border-dashed px-6 py-14 text-center', className)}
    >
      {Icon && (
        <Icon
          aria-hidden="true"
          strokeWidth={1.5}
          className={cn('mb-4 h-8 w-8', tone === 'error' ? 'text-destructive' : 'text-muted-foreground')}
        />
      )}
      <p className="font-display text-xl">{title}</p>
      {description && <p className="mt-2 max-w-md text-sm text-muted-foreground">{description}</p>}
      {action && <div className="mt-6 flex flex-wrap justify-center gap-2">{action}</div>}
    </div>
  )
}
