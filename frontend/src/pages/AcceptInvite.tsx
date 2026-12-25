import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { acceptInvite, getInvite } from '@/api/auth'
import { useAuth } from '@/context/AuthContext'
import AuthLayout from '@/components/AuthLayout'
import PasswordInput from '@/components/PasswordInput'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { apiError } from '@/lib/format'
import type { ConviteInfo } from '@/types'

export default function AcceptInvite() {
  const [searchParams] = useSearchParams()
  const token = searchParams.get('token') ?? ''
  const navigate = useNavigate()
  const { loginWith } = useAuth()

  const [convite, setConvite] = useState<ConviteInfo | null>(null)
  const [erroConvite, setErroConvite] = useState('')
  const [nome, setNome] = useState('')
  const [senha, setSenha] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)

  useEffect(() => {
    if (!token) {
      setErroConvite('O link está incompleto. Abra de novo o link que você recebeu.')
      return
    }
    let cancelado = false
    getInvite(token)
      .then((c) => { if (!cancelado) setConvite(c) })
      .catch((e) => { if (!cancelado) setErroConvite(apiError(e, 'Não foi possível abrir o convite. Tente de novo em instantes.')) })
    return () => { cancelado = true }
  }, [token])

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!convite) return
    setErro('')
    setLoading(true)
    try {
      const dados = convite.ja_autenticado ? {} : convite.conta_existente ? { senha } : { nome, senha }
      const res = await acceptInvite(token, dados)
      loginWith(res.user)
      navigate(`/albums/${res.album_id}`, { replace: true })
    } catch (err) {
      setErro(apiError(err, 'Não foi possível aceitar o convite. Tente de novo em instantes.'))
    } finally {
      setLoading(false)
    }
  }

  if (erroConvite) {
    return (
      <AuthLayout title="Convite indisponível">
        <p role="alert" className="text-sm">{erroConvite}</p>
        <p className="mt-2 text-sm text-muted-foreground">
          Se você já aceitou este convite, entre na sua conta. Senão, peça um novo ao fotógrafo.
        </p>
        <Button asChild className="mt-5 w-full"><Link to="/login">Entrar</Link></Button>
      </AuthLayout>
    )
  }

  if (!convite) {
    return (
      <AuthLayout title="Convite">
        <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 aria-hidden="true" className="h-4 w-4 animate-spin" /> Abrindo o convite…
        </p>
      </AuthLayout>
    )
  }

  const instrucao = convite.ja_autenticado
    ? 'Você já está na sua conta. É só aceitar.'
    : convite.conta_existente
      ? 'Este e-mail já tem conta. Informe a senha para aceitar.'
      : 'Crie sua conta para ver as fotos.'

  return (
    <AuthLayout
      title={convite.album_titulo}
      description={`Você foi convidado para este álbum. ${instrucao}`}
    >
      <form onSubmit={submit} className="space-y-5">
        <div className="space-y-2">
          <Label htmlFor="email">E-mail</Label>
          <Input id="email" type="email" autoComplete="username" readOnly value={convite.email} />
        </div>
        {!convite.conta_existente && (
          <div className="space-y-2">
            <Label htmlFor="nome">Nome</Label>
            <Input id="nome" required maxLength={120} autoComplete="name" value={nome} onChange={(e) => setNome(e.target.value)} />
          </div>
        )}
        {!convite.ja_autenticado && (
          <div className="space-y-2">
            <Label htmlFor="senha">Senha</Label>
            <PasswordInput
              id="senha"
              required
              minLength={convite.conta_existente ? undefined : 6}
              maxLength={convite.conta_existente ? undefined : 72}
              autoComplete={convite.conta_existente ? 'current-password' : 'new-password'}
              value={senha}
              onChange={(e) => setSenha(e.target.value)}
            />
            {convite.conta_existente ? (
              <Link to="/forgot-password" className="inline-block rounded-sm py-1 text-sm text-primary underline-offset-4 hover:underline">
                Esqueci minha senha
              </Link>
            ) : (
              <p className="text-xs text-muted-foreground">Pelo menos 6 caracteres.</p>
            )}
          </div>
        )}
        {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
        <Button type="submit" className="w-full" disabled={loading}>
          {loading && <Loader2 className="animate-spin" />}
          {convite.conta_existente ? 'Aceitar e ver álbum' : 'Criar conta e ver álbum'}
        </Button>
      </form>
    </AuthLayout>
  )
}
