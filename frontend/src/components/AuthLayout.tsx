import { Link } from 'react-router-dom'
import Brand from '@/components/Brand'
import { useConfig } from '@/context/ConfigContext'
import { Card, CardContent } from '@/components/ui/card'

interface Props {
  title: string
  description?: React.ReactNode
  children: React.ReactNode
  footer?: React.ReactNode
}

/** Moldura das páginas de conta sem sessão: cadastro, convite e senha. */
export default function AuthLayout({ title, description, children, footer }: Props) {
  const { config } = useConfig()
  return (
    <main className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-10">
      <div className="w-full max-w-sm">
        <Link to="/discover" aria-label={`${config.nome}, página inicial`} className="inline-block rounded-sm">
          <Brand />
        </Link>
        <h1 className="mt-8 break-words text-3xl leading-tight">{title}</h1>
        {description && <p className="mt-2 text-sm text-muted-foreground">{description}</p>}
        <Card className="mt-6">
          <CardContent className="p-5 sm:p-6">{children}</CardContent>
        </Card>
        {footer && <p className="mt-6 text-sm text-muted-foreground">{footer}</p>}
      </div>
    </main>
  )
}
