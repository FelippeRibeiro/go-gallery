import { useRef, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { useAuth } from '@/context/AuthContext'
import Brand from '@/components/Brand'
import { useConfig } from '@/context/ConfigContext'
import PasswordInput from '@/components/PasswordInput'
import { destinoSeguro } from '@/lib/redirect'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Card, CardContent } from '@/components/ui/card'

function mensagemErro(e: unknown): string {
  const res = (e as { response?: { status: number } })?.response
  if (!res) return 'Não foi possível conectar. Verifique sua internet e tente de novo.'
  if (res.status === 429) return 'Muitas tentativas. Aguarde alguns minutos antes de tentar de novo.'
  if (res.status === 401) return 'E-mail ou senha incorretos.'
  return 'Não foi possível entrar agora. Tente de novo em instantes.'
}

export default function Login() {
  const { config } = useConfig()
  const [email, setEmail] = useState('')
  const [senha, setSenha] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)
  const senhaRef = useRef<HTMLInputElement>(null)
  const { login } = useAuth()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const redirect = destinoSeguro(searchParams.get('redirect'))

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    setLoading(true)
    try {
      await login(email, senha)
      navigate(redirect ?? '/dashboard')
    } catch (err) {
      setErro(mensagemErro(err))
      senhaRef.current?.focus()
    } finally {
      setLoading(false)
    }
  }

  const campoInvalido = erro ? { 'aria-invalid': true, 'aria-describedby': 'login-erro' } : {}

  return (
    <main className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-10">
      <div className="w-full max-w-sm">
        <Link to="/discover" aria-label={`${config.nome}, página inicial`} className="inline-block rounded-sm">
          <Brand />
        </Link>
        <h1 className="mt-8 text-3xl leading-tight">Entrar</h1>
        <p className="mt-2 whitespace-pre-line text-sm text-muted-foreground">
          {redirect ? 'Entre na sua conta para continuar.' : config.texto_login}
        </p>

        <Card className="mt-6">
          <CardContent className="p-5 sm:p-6">
            <form onSubmit={submit} className="space-y-5">
              <div className="space-y-2">
                <Label htmlFor="email">E-mail</Label>
                <Input
                  id="email"
                  type="email"
                  required
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  {...campoInvalido}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="senha">Senha</Label>
                <PasswordInput
                  id="senha"
                  ref={senhaRef}
                  required
                  autoComplete="current-password"
                  value={senha}
                  onChange={(e) => setSenha(e.target.value)}
                  {...campoInvalido}
                />
                <Link to="/forgot-password" className="inline-block rounded-sm py-1 text-sm text-primary underline-offset-4 hover:underline">
                  Esqueci minha senha
                </Link>
              </div>
              {erro && <p id="login-erro" role="alert" className="text-sm text-destructive">{erro}</p>}
              <Button type="submit" className="w-full" disabled={loading}>
                {loading && <Loader2 className="animate-spin" />}
                {loading ? 'Entrando…' : 'Entrar'}
              </Button>
            </form>
          </CardContent>
        </Card>

        {(config.cadastro_clientes || config.cadastro_fotografos) && (
        <p className="mt-6 text-sm text-muted-foreground">
          Não tem conta?{' '}
          <Link
            to={redirect ? `/register?redirect=${encodeURIComponent(redirect)}` : '/register'}
            className="rounded-sm text-primary underline-offset-4 hover:underline"
          >
            Cadastre-se
          </Link>
        </p>
        )}
      </div>
    </main>
  )
}
