import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import { changePassword } from '@/api/profile'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import PasswordInput from '@/components/PasswordInput'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { apiError } from '@/lib/format'

export default function ChangePassword() {
  const navigate = useNavigate()
  const [atual, setAtual] = useState('')
  const [nova, setNova] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    setLoading(true)
    try {
      await changePassword(atual, nova)
      toast.success('Senha alterada')
      navigate('/profile')
    } catch (err) {
      setErro(apiError(err, 'Não foi possível alterar a senha. Tente de novo em instantes.'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <Layout>
      <div className="mx-auto max-w-md space-y-6">
        <PageHeader title="Alterar senha" />
        <form onSubmit={submit} className="space-y-5">
          <div className="space-y-2">
            <Label htmlFor="senha-atual">Senha atual</Label>
            <PasswordInput id="senha-atual" required autoComplete="current-password" value={atual} onChange={(e) => setAtual(e.target.value)} />
          </div>
          <div className="space-y-2">
            <Label htmlFor="senha-nova">Nova senha</Label>
            <PasswordInput
              id="senha-nova"
              required
              minLength={6}
              maxLength={72}
              autoComplete="new-password"
              value={nova}
              onChange={(e) => setNova(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">Pelo menos 6 caracteres.</p>
          </div>
          {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" onClick={() => navigate('/profile')}>Cancelar</Button>
            <Button type="submit" disabled={loading}>
              {loading && <Loader2 className="animate-spin" />}
              Salvar
            </Button>
          </div>
        </form>
      </div>
    </Layout>
  )
}
