import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import AuthLayout from '@/components/AuthLayout'
import { useAuth } from '@/context/AuthContext'
import { me } from '@/api/auth'
import { orderAccess } from '@/api/orders'
import { Button } from '@/components/ui/button'
import { apiError } from '@/lib/format'

/** Destino do link mágico enviado por e-mail a quem comprou sem conta. */
export default function Acesso() {
  const { token = '' } = useParams()
  const [erro, setErro] = useState('')
  const { loginWith } = useAuth()
  const navigate = useNavigate()

  useEffect(() => {
    let cancelado = false
    setErro('')
    const abrir = async () => {
      const { pedido_id } = await orderAccess(token)
      // O cookie já foi criado; avisa o app, senão a rota do pedido pede login.
      const user = await me()
      if (cancelado) return
      loginWith(user)
      navigate(`/orders/${pedido_id}`, { replace: true })
    }
    abrir().catch((e) => {
      if (!cancelado) setErro(apiError(e, 'Não foi possível abrir o pedido. Tente de novo em instantes.'))
    })
    return () => { cancelado = true }
    // Só o token dispara a abertura: loginWith muda a cada render do contexto.
  }, [token])

  if (erro) {
    return (
      <AuthLayout title="Link indisponível">
        <p role="alert" className="text-sm text-destructive">{erro}</p>
        <p className="mt-2 text-sm text-muted-foreground">
          Você também pode acessar o pedido com o seu e-mail e o código recebido.
        </p>
        <Button asChild className="mt-5 w-full"><Link to="/consulta">Acessar com e-mail e código</Link></Button>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout title="Acessar meu pedido">
      <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 aria-hidden="true" className="h-4 w-4 animate-spin" /> Abrindo seu pedido...
      </p>
    </AuthLayout>
  )
}
