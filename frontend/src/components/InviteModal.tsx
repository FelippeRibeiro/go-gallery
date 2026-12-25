import { useState } from 'react'
import { Copy, Loader2, Mail } from 'lucide-react'
import { toast } from 'sonner'
import { inviteClient } from '@/api/albums'
import type { ConviteCriado } from '@/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { apiError } from '@/lib/format'

interface Props {
  albumId: number
  albumTitulo: string
  children?: React.ReactNode
}

export default function InviteModal({ albumId, albumTitulo, children }: Props) {
  const [open, setOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)
  // O link só vem na criação do convite; ao fechar, não dá para vê-lo de novo.
  const [criado, setCriado] = useState<ConviteCriado | null>(null)

  const mudarAberto = (aberto: boolean) => {
    setOpen(aberto)
    if (!aberto) {
      setCriado(null)
      setErro('')
      setEmail('')
    }
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    setLoading(true)
    try {
      setCriado(await inviteClient(albumId, email))
    } catch (err) {
      setErro(apiError(err, 'Não foi possível criar o convite.'))
    } finally {
      setLoading(false)
    }
  }

  const copiar = async () => {
    if (!criado) return
    try {
      await navigator.clipboard.writeText(criado.link)
      toast.success('Link copiado')
    } catch {
      toast.error('Não foi possível copiar. Selecione o link e copie manualmente.')
    }
  }

  return (
    <Dialog open={open} onOpenChange={mudarAberto}>
      <DialogTrigger asChild>
        {children ?? (
          <Button variant="outline">
            <Mail className="h-4 w-4" />
            Convidar cliente
          </Button>
        )}
      </DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{criado ? 'Convite criado' : 'Convidar cliente'}</DialogTitle>
          <DialogDescription>
            {criado
              ? criado.email_configurado
                ? `Estamos enviando o convite para ${criado.email}. Se preferir, mande o link você mesmo.`
                : `O envio de e-mails não está configurado. Copie o link e mande para ${criado.email}.`
              : <>O cliente recebe um link para acessar o álbum <strong>{albumTitulo}</strong>.</>}
          </DialogDescription>
        </DialogHeader>

        {criado ? (
          <div className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="invite-link">Link do convite</Label>
              <div className="flex gap-2">
                <Input id="invite-link" readOnly value={criado.link} onFocus={(e) => e.target.select()} />
                <Button type="button" variant="outline" onClick={copiar} className="shrink-0">
                  <Copy className="h-4 w-4" />
                  Copiar
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">
                O link vale por 7 dias e só aparece agora. Envie apenas para a pessoa convidada.
              </p>
            </div>
            <DialogFooter>
              <Button type="button" onClick={() => mudarAberto(false)}>Concluir</Button>
            </DialogFooter>
          </div>
        ) : (
          <form onSubmit={submit} className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="invite-email">E-mail do cliente</Label>
              <Input
                id="invite-email"
                type="email"
                required
                placeholder="cliente@email.com"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
              />
            </div>
            {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => mudarAberto(false)}>Cancelar</Button>
              <Button type="submit" disabled={loading}>
                {loading && <Loader2 className="animate-spin" />}
                Convidar
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}
