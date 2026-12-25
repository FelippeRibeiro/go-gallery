import { Link, Navigate, useSearchParams } from 'react-router-dom'
import Configuracao, { type SecaoConfig } from '@/components/admin/Configuracao'
import { Historico, Pedidos, Usuarios } from '@/components/admin/Listas'
import Resumo from '@/components/admin/Resumo'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import { useAuth } from '@/context/AuthContext'
import { cn } from '@/lib/utils'

const ABAS = [
  ['resumo', 'Resumo'], ['geral', 'Funcionamento'], ['aparencia', 'Aparência'], ['textos', 'Textos'],
  ['planos', 'Planos e taxas'], ['usuarios', 'Usuários'], ['pedidos', 'Pedidos'], ['historico', 'Histórico'],
] as const

export default function Admin() {
  const { user } = useAuth()
  const [params] = useSearchParams()
  const aba = ABAS.find(([id]) => id === params.get('aba'))?.[0] ?? 'resumo'
  // A API também recusa quem não é administrador.
  if (user?.tipo !== 'admin') return <Navigate to="/dashboard" replace />

  return (
    <Layout>
      <div className="mx-auto max-w-5xl space-y-6">
        <PageHeader title="Painel" description="Configure a plataforma e acompanhe as contas." />
        <nav aria-label="Seções do painel" className="flex gap-6 overflow-x-auto overflow-y-hidden border-b">
          {ABAS.map(([id, label]) => (
            <Link
              key={id}
              to={`/admin?aba=${id}`}
              aria-current={aba === id ? 'page' : undefined}
              className={cn('flex min-h-11 shrink-0 items-center border-b-2 text-sm', aba === id ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground')}
            >
              {label}
            </Link>
          ))}
        </nav>
        {aba === 'resumo' ? <Resumo />
          : aba === 'usuarios' ? <Usuarios />
          : aba === 'pedidos' ? <Pedidos />
          : aba === 'historico' ? <Historico />
          : <Configuracao key={aba} secao={aba as SecaoConfig} />}
      </div>
    </Layout>
  )
}
