import { forwardRef, useState } from 'react'
import { Eye, EyeOff } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

const PasswordInput = forwardRef<HTMLInputElement, Omit<React.ComponentPropsWithoutRef<typeof Input>, 'type'>>(
  ({ className, ...props }, ref) => {
    const [visivel, setVisivel] = useState(false)
    const Icon = visivel ? EyeOff : Eye

    return (
      <div className="relative">
        <Input ref={ref} type={visivel ? 'text' : 'password'} className={cn('pr-11', className)} {...props} />
        <button
          type="button"
          aria-label={visivel ? 'Ocultar senha' : 'Mostrar senha'}
          onClick={() => setVisivel((v) => !v)}
          className="absolute right-0 top-0 flex h-10 w-10 items-center justify-center rounded-md text-muted-foreground transition-colors hover:text-foreground"
        >
          <Icon className="h-4 w-4" />
        </button>
      </div>
    )
  }
)
PasswordInput.displayName = 'PasswordInput'

export default PasswordInput
