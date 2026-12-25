import { Link } from 'react-router-dom'
import { ScanFace } from 'lucide-react'
import Brand from '@/components/Brand'
import { useConfig } from '@/context/ConfigContext'
import { useAuth } from '@/context/AuthContext'
import { Button } from '@/components/ui/button'

export default function PublicHeader() {
  const { config } = useConfig()
  const { isAuthenticated } = useAuth()
  const podeCadastrar = config.cadastro_clientes || config.cadastro_fotografos

  return (
    <header className="sticky top-0 z-30 border-b bg-background/80 backdrop-blur-md">
      <div className="mx-auto flex max-w-6xl items-center justify-between gap-3 px-4 py-3">
        <Link to="/" aria-label={`${config.nome}, página inicial`} className="min-w-0 rounded-sm">
          <Brand />
        </Link>

        <nav aria-label="Navegação" className="hidden items-center gap-1 md:flex">
          <Button variant="ghost" size="sm" asChild><Link to="/discover">Álbuns</Link></Button>
          {config.busca_facial && (
            <Button variant="ghost" size="sm" asChild><Link to="/find-me">Buscar por rosto</Link></Button>
          )}
          {config.modo === 'saas' && config.cadastro_fotografos && !isAuthenticated && (
            <Button variant="ghost" size="sm" asChild><Link to="/register?tipo=fotografo">Sou fotógrafo</Link></Button>
          )}
        </nav>

        <div className="flex shrink-0 items-center gap-2">
          {isAuthenticated ? (
            <Button variant="default" size="sm" asChild>
              <Link to="/dashboard">Meus álbuns</Link>
            </Button>
          ) : (
            <>
              <Button variant="ghost" size="sm" asChild>
                <Link to="/login">Entrar</Link>
              </Button>
              {config.busca_facial ? (
                <Button variant="default" size="sm" asChild>
                  <Link to="/find-me"><ScanFace aria-hidden="true" /> Minhas fotos</Link>
                </Button>
              ) : podeCadastrar ? (
                <Button variant="default" size="sm" asChild>
                  <Link to="/register">Criar conta</Link>
                </Button>
              ) : null}
            </>
          )}
        </div>
      </div>
    </header>
  )
}
