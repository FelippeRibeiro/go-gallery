import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { forgotPassword } from '@/api/auth'
import AuthLayout from '@/components/AuthLayout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { apiError } from '@/lib/format'

export default function ForgotPassword() {
  const [email, setEmail] = useState('')
  const [mensagem, setMensagem] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    setLoading(true)
    try {
      setMensagem((await forgotPassword(email)).mensagem)
    } catch (err) {
      setErro(apiError(err, 'Não foi possível enviar o pedido. Tente de novo em instantes.'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <AuthLayout
      title="Esqueci minha senha"
      description="Informe o e-mail da sua conta para receber um link e criar uma nova senha."
      footer={<Link to="/login" className="rounded-sm text-primary underline-offset-4 hover:underline">Voltar para o login</Link>}
    >
      {mensagem ? (
        <div role="status" className="space-y-2 text-sm">
          <p>{mensagem}</p>
          <p className="text-muted-foreground">O link vale por 30 minutos. Confira também a caixa de spam.</p>
        </div>
      ) : (
        <form onSubmit={submit} className="space-y-5">
          <div className="space-y-2">
            <Label htmlFor="email">E-mail</Label>
            <Input id="email" type="email" required autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} />
          </div>
          {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
          <Button type="submit" className="w-full" disabled={loading}>
            {loading && <Loader2 className="animate-spin" />}
            {loading ? 'Enviando…' : 'Enviar link'}
          </Button>
        </form>
      )}
    </AuthLayout>
  )
}
