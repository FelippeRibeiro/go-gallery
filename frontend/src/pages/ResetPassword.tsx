import { useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import { resetPassword } from '@/api/auth'
import AuthLayout from '@/components/AuthLayout'
import PasswordInput from '@/components/PasswordInput'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { apiError } from '@/lib/format'

export default function ResetPassword() {
  const [searchParams] = useSearchParams()
  const token = searchParams.get('token') ?? ''
  const navigate = useNavigate()
  const [senha, setSenha] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    setLoading(true)
    try {
      await resetPassword(token, senha)
      toast.success('Senha alterada. Entre com a nova senha.')
      navigate('/login', { replace: true })
    } catch (err) {
      setErro(apiError(err, 'Não foi possível alterar a senha. Tente de novo em instantes.'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <AuthLayout
      title="Criar nova senha"
      footer={<Link to="/forgot-password" className="rounded-sm text-primary underline-offset-4 hover:underline">Pedir um novo link</Link>}
    >
      {!token ? (
        <p role="alert" className="text-sm">O link está incompleto. Abra de novo o link que você recebeu por e-mail.</p>
      ) : (
        <form onSubmit={submit} className="space-y-5">
          <div className="space-y-2">
            <Label htmlFor="senha">Nova senha</Label>
            <PasswordInput
              id="senha"
              required
              minLength={6}
              maxLength={72}
              autoComplete="new-password"
              value={senha}
              onChange={(e) => setSenha(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">Pelo menos 6 caracteres.</p>
          </div>
          {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
          <Button type="submit" className="w-full" disabled={loading}>
            {loading && <Loader2 className="animate-spin" />}
            {loading ? 'Salvando…' : 'Salvar nova senha'}
          </Button>
        </form>
      )}
    </AuthLayout>
  )
}
