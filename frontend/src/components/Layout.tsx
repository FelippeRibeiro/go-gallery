import { useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import * as Drawer from '@radix-ui/react-dialog'
import { CreditCard, FolderOpen, Globe, LogOut, Menu, Package, PlusCircle, ScanFace, Settings, User as UserIcon, Wallet, X, type LucideIcon } from 'lucide-react'
import { useAuth } from '@/context/AuthContext'
import { useConfig } from '@/context/ConfigContext'
import Brand from '@/components/Brand'
import Footer from '@/components/Footer'
import SkipLink from '@/components/SkipLink'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { User } from '@/types'

interface NavItem {
  to: string
  icon: LucideIcon
  label: string
  /** Rotas em que o item fica ativo. */
  match: RegExp
}

function navItemsFor(tipo: User['tipo'] | undefined, saas: boolean, rosto: boolean): NavItem[] {
  return [
    ...(tipo === 'admin' ? [{ to: '/admin', icon: Settings, label: 'Painel', match: /^\/admin(\/|$)/ }] : []),
    { to: '/dashboard', icon: FolderOpen, label: 'Álbuns', match: /^\/(dashboard|albums\/(?!new(\/|$)))/ },
    ...(tipo !== 'cliente'
      ? [{ to: '/albums/new', icon: PlusCircle, label: 'Novo álbum', match: /^\/albums\/new(\/|$)/ }]
      : []),
    ...(tipo !== 'cliente'
      ? [{ to: '/sales', icon: Wallet, label: 'Financeiro', match: /^\/sales(\/|$)/ }]
      : []),
    ...(tipo === 'fotografo' && saas
      ? [{ to: '/plan', icon: CreditCard, label: 'Plano e recebimento', match: /^\/plan(\/|$)/ }]
      : []),
    { to: '/orders', icon: Package, label: 'Pedidos e pagamentos', match: /^\/orders(\/|$)/ },
    { to: '/discover', icon: Globe, label: 'Descobrir', match: /^\/(discover|p)(\/|$)/ },
    ...(rosto ? [{ to: '/find-me', icon: ScanFace, label: 'Buscar por rosto', match: /^\/find-me(\/|$)/ }] : []),
    { to: '/profile', icon: UserIcon, label: 'Meu perfil', match: /^\/profile(\/|$)/ },
  ]
}

function SidebarContent({ onNavigate }: { onNavigate?: () => void }) {
  const { user, logout } = useAuth()
  const { config } = useConfig()
  const { pathname } = useLocation()
  const navigate = useNavigate()

  const handleLogout = () => {
    logout()
    navigate('/login')
  }

  return (
    <div className="flex h-full flex-col">
      <div className="px-5 py-5">
        <Link to="/dashboard" onClick={onNavigate} aria-label={`${config.nome}, meus álbuns`} className="block rounded-sm">
          <Brand />
        </Link>
      </div>
      <nav aria-label="Principal" className="flex-1 space-y-0.5 overflow-y-auto px-3 py-2">
        {navItemsFor(user?.tipo, config.modo === 'saas', config.busca_facial).map(({ to, icon: Icon, label, match }) => {
          const active = match.test(pathname)
          return (
            <Link
              key={to}
              to={to}
              onClick={onNavigate}
              aria-current={active ? 'page' : undefined}
              className={cn(
                'flex min-h-10 items-center gap-3 rounded-md px-3 py-2 text-sm transition-colors',
                active
                  ? 'bg-accent font-medium text-foreground'
                  : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground'
              )}
            >
              <Icon aria-hidden="true" className={cn('h-4 w-4 shrink-0', active && 'text-primary')} />
              {label}
            </Link>
          )
        })}
      </nav>
      <div className="border-t p-3">
        <div className="px-3 py-2">
          <p className="truncate text-sm">{user?.nome}</p>
          <p className="truncate text-xs text-muted-foreground">{user?.email}</p>
        </div>
        <Button variant="ghost" className="w-full justify-start gap-3 px-3 font-normal text-muted-foreground" onClick={handleLogout}>
          <LogOut aria-hidden="true" />
          Sair
        </Button>
      </div>
    </div>
  )
}

export default function Layout({ children }: { children: React.ReactNode }) {
  const { config } = useConfig()
  const [mobileOpen, setMobileOpen] = useState(false)

  return (
    <div className="flex min-h-screen bg-background">
      <SkipLink />

      <aside className="sticky top-0 hidden h-screen w-60 shrink-0 border-r bg-card md:block">
        <SidebarContent />
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-30 flex items-center gap-2 border-b bg-card px-2 py-2 md:hidden">
          {/* O Radix cuida do foco, do Escape e da trava de rolagem. */}
          <Drawer.Root open={mobileOpen} onOpenChange={setMobileOpen}>
            <Drawer.Trigger asChild>
              <Button variant="ghost" size="icon" aria-label="Abrir menu">
                <Menu className="!size-5" />
              </Button>
            </Drawer.Trigger>
            <Drawer.Portal>
              <Drawer.Overlay className="fixed inset-0 z-50 bg-black/70 data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 md:hidden" />
              <Drawer.Content
                aria-describedby={undefined}
                // Sem isto o Radix foca o primeiro botão, que é "Sair"
                onOpenAutoFocus={(e) => { e.preventDefault(); (e.currentTarget as HTMLElement).focus() }}
                className="fixed inset-y-0 left-0 z-50 w-72 max-w-[85vw] border-r bg-card outline-none duration-200 data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:slide-out-to-left data-[state=open]:slide-in-from-left md:hidden"
              >
                <Drawer.Title className="sr-only">Menu</Drawer.Title>
                <SidebarContent onNavigate={() => setMobileOpen(false)} />
                <Drawer.Close asChild>
                  <Button variant="ghost" size="icon" aria-label="Fechar menu" className="absolute right-2 top-3">
                    <X className="!size-5" />
                  </Button>
                </Drawer.Close>
              </Drawer.Content>
            </Drawer.Portal>
          </Drawer.Root>
          <Link to="/dashboard" aria-label={`${config.nome}, meus álbuns`} className="min-w-0 rounded-sm">
            <Brand />
          </Link>
        </header>

        <main id="conteudo" tabIndex={-1} className="min-w-0 flex-1 px-4 py-6 outline-none md:px-10 md:py-10">
          {children}
        </main>
        <Footer />
      </div>
    </div>
  )
}
