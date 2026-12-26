import { useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Camera, ImageDown, Loader2 } from 'lucide-react'
import { register } from '@/api/auth'
import { useAuth } from '@/context/AuthContext'
import { useConfig } from '@/context/ConfigContext'
import AuthLayout from '@/components/AuthLayout'
import PasswordInput from '@/components/PasswordInput'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { apiError } from '@/lib/format'
import { destinoSeguro } from '@/lib/redirect'
import { cn } from '@/lib/utils'
import type { TipoCadastro } from '@/types'

const tipos: { valor: TipoCadastro; titulo: string; texto: string; icone: React.ElementType }[] = [
  { valor: 'cliente', titulo: 'Quero comprar fotos', texto: 'Encontre e baixe suas fotos de eventos.', icone: ImageDown },
  { valor: 'fotografo', titulo: 'Sou fotógrafo', texto: 'Publique álbuns e venda suas fotos.', icone: Camera },
]

export default function Register() {
  const { config } = useConfig()
  const tiposAbertos = tipos.filter((t) => (t.valor === 'cliente' ? config.cadastro_clientes : config.cadastro_fotografos))
  const [searchParams] = useSearchParams()
  const redirect = destinoSeguro(searchParams.get('redirect'))
  // Quem chega de um álbum para comprar já vem com "cliente" marcado.
  const [tipo, setTipo] = useState<TipoCadastro | null>(
    tiposAbertos.length === 1 ? tiposAbertos[0].valor : redirect && config.cadastro_clientes ? 'cliente' : null
  )
  const [nome, setNome] = useState('')
  const [email, setEmail] = useState('')
  const [senha, setSenha] = useState('')
  const [codigo, setCodigo] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)
  const { loginWith } = useAuth()
  const navigate = useNavigate()

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!tipo) return
    setErro('')
    setLoading(true)
    try {
      const res = await register(nome, email, senha, tipo, codigo.trim() || undefined)
      loginWith(res.user)
      navigate(redirect ?? (tipo === 'cliente' ? '/discover' : '/dashboard'))
    } catch (err) {
      setErro(apiError(err, 'Não foi possível criar a conta. Tente de novo em instantes.'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <AuthLayout
      title="Criar conta"
      description={redirect ? 'Crie sua conta para continuar.' : undefined}
      footer={
        <>
          Já tem conta?{' '}
          <Link
            to={redirect ? `/login?redirect=${encodeURIComponent(redirect)}` : '/login'}
            className="rounded-sm text-primary underline-offset-4 hover:underline"
          >
            Entrar
          </Link>
        </>
      }
    >
      {tiposAbertos.length === 0 ? (
        <p className="text-sm">O cadastro está fechado no momento. Se você recebeu um convite por e-mail, abra o link dele para criar sua conta.</p>
      ) : (
      <form onSubmit={submit} className="space-y-5">
        {tiposAbertos.length > 1 && (
        <fieldset className="space-y-2">
          <legend className="mb-2 text-sm font-medium">Como você vai usar a sua conta?</legend>
          {tiposAbertos.map(({ valor, titulo, texto, icone: Icone }) => (
            <label
              key={valor}
              className={cn(
                'relative flex cursor-pointer items-start gap-3 rounded-md border p-3 transition-colors focus-within:ring-2 focus-within:ring-ring',
                tipo === valor ? 'border-primary bg-primary/10' : 'hover:bg-accent'
              )}
            >
              <input
                type="radio"
                name="tipo"
                required
                value={valor}
                checked={tipo === valor}
                onChange={() => setTipo(valor)}
                className="sr-only"
              />
              <Icone aria-hidden="true" className="mt-0.5 h-5 w-5 shrink-0 text-primary" />
              <span>
                <span className="block text-sm font-medium">{titulo}</span>
                <span className="block text-xs text-muted-foreground">{texto}</span>
              </span>
            </label>
          ))}
        </fieldset>
        )}
        <div className="space-y-2">
          <Label htmlFor="nome">Nome</Label>
          <Input id="nome" required maxLength={120} autoComplete="name" value={nome} onChange={(e) => setNome(e.target.value)} />
        </div>
        <div className="space-y-2">
          <Label htmlFor="email">E-mail</Label>
          <Input id="email" type="email" required autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} />
        </div>
        <div className="space-y-2">
          <Label htmlFor="senha">Senha</Label>
          <PasswordInput
            id="senha"
            required
            minLength={6}
            maxLength={72}
            autoComplete="new-password"
            aria-describedby="senha-dica"
            value={senha}
            onChange={(e) => setSenha(e.target.value)}
          />
          <p id="senha-dica" className="text-xs text-muted-foreground">Pelo menos 6 caracteres.</p>
        </div>
        {tipo === 'cliente' && (
          <div className="space-y-2">
            <Label htmlFor="codigo">Código do pedido (opcional)</Label>
            <Input
              id="codigo"
              autoCapitalize="characters"
              spellCheck={false}
              aria-describedby="codigo-dica"
              value={codigo}
              onChange={(e) => setCodigo(e.target.value)}
            />
            <p id="codigo-dica" className="text-xs text-muted-foreground">
              Se você já comprou sem conta com este e-mail, informe o código recebido por e-mail para vincular suas compras.
            </p>
          </div>
        )}
        {config.tem_termos && (
          <p className="text-xs text-muted-foreground">
            Ao criar a conta, você concorda com os{' '}
            <Link to="/terms" target="_blank" className="text-primary underline-offset-4 hover:underline">termos de uso</Link>.
          </p>
        )}
        {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
        <Button type="submit" className="w-full" disabled={loading}>
          {loading && <Loader2 className="animate-spin" />}
          {loading ? 'Criando…' : 'Criar conta'}
        </Button>
      </form>
      )}
    </AuthLayout>
  )
}
