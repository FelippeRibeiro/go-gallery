import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import AuthLayout from '@/components/AuthLayout'
import { useAuth } from '@/context/AuthContext'
import { me } from '@/api/auth'
import { orderLookup } from '@/api/orders'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { apiError } from '@/lib/format'

/** Reacesso de quem comprou sem conta: e-mail + código do pedido. */
export default function Consulta() {
  const [email, setEmail] = useState('')
  const [codigo, setCodigo] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)
  const { loginWith } = useAuth()
  const navigate = useNavigate()

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    setLoading(true)
    try {
      const { pedido_id } = await orderLookup(email.trim(), codigo.trim())
      // O cookie já foi criado; avisa o app, senão a rota do pedido pede login.
      loginWith(await me())
      navigate(`/orders/${pedido_id}`)
    } catch (err) {
      setErro(apiError(err, 'Não foi possível acessar o pedido. Tente de novo em instantes.'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <AuthLayout
      title="Acessar meu pedido"
      description="Informe o e-mail usado na compra e o código que enviamos para ele."
    >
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
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="codigo">Código</Label>
          <Input
            id="codigo"
            required
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            value={codigo}
            onChange={(e) => setCodigo(e.target.value)}
          />
        </div>
        {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
        <Button type="submit" className="w-full" disabled={loading}>
          {loading && <Loader2 className="animate-spin" />}
          {loading ? 'Acessando…' : 'Acessar pedido'}
        </Button>
      </form>
    </AuthLayout>
  )
}
