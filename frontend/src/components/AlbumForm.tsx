import { useState } from 'react'
import { Loader2 } from 'lucide-react'
import type { DadosAlbum } from '@/api/albums'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Separator } from '@/components/ui/separator'
import { apiError } from '@/lib/format'

// No formulário os dias são texto, para o campo poder ficar vazio.
type CamposAlbum = Omit<DadosAlbum, 'vida_util_dias'> & { vida_util_dias?: string }

interface Props {
  inicial?: CamposAlbum
  textoEnviar: string
  onSubmit: (dados: DadosAlbum) => Promise<void>
  onCancel: () => void
  /** Conteúdo extra no fim da seção de preço. */
  children?: React.ReactNode
}

const vazio: CamposAlbum = {
  titulo: '', descricao: '', data_evento: '', lote: false, busca_facial: true, privado_rosto: false, valor_album: '', valor_unitario_fotografia: '', vida_util_dias: '',
}

/** Formulário de criação e edição de álbum. */
export default function AlbumForm({ inicial = vazio, textoEnviar, onSubmit, onCancel, children }: Props) {
  const [form, setForm] = useState(inicial)
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)

  const set = <K extends keyof CamposAlbum>(key: K, value: CamposAlbum[K]) =>
    setForm((f) => ({ ...f, [key]: value }))

  const campoPreco = form.lote ? 'valor_album' : 'valor_unitario_fotografia'

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    // Preço zero libera os originais na hora: confirma para não ser um esquecimento.
    const preco = Number(String(form[campoPreco] ?? '').replace(',', '.'))
    if (preco === 0 && !window.confirm(
      'O preço está em R$ 0,00. Os clientes vão poder baixar as fotos originais de graça. Continuar?'
    )) return
    setLoading(true)
    try {
      // Vazio ou sem mudança não é enviado: reenviar os dias restantes adiaria a expiração.
      const { vida_util_dias: dias, ...dados } = form
      await onSubmit({
        ...dados,
        vida_util_dias: dias && dias !== inicial.vida_util_dias ? Number(dias) : undefined,
      })
    } catch (err) {
      setErro(apiError(err, 'Não foi possível salvar o álbum. Tente de novo em instantes.'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <form onSubmit={submit}>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Informações</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="titulo">Título</Label>
            <Input
              id="titulo"
              required
              maxLength={120}
              placeholder="Ex.: Casamento João e Maria"
              value={form.titulo}
              onChange={(e) => set('titulo', e.target.value)}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="descricao">Descrição (opcional)</Label>
            <Textarea
              id="descricao"
              rows={3}
              maxLength={2000}
              value={form.descricao}
              onChange={(e) => set('descricao', e.target.value)}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="data">Data do evento</Label>
            <Input
              id="data"
              type="date"
              required
              value={form.data_evento}
              onChange={(e) => set('data_evento', e.target.value)}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="vida-util">Vida útil (dias) (opcional)</Label>
            <Input
              id="vida-util"
              type="number"
              inputMode="numeric"
              min={0}
              max={3650}
              step={1}
              aria-describedby="vida-util-dica"
              value={form.vida_util_dias ?? ''}
              onChange={(e) => set('vida_util_dias', e.target.value)}
            />
            <p id="vida-util-dica" className="text-xs text-muted-foreground">
              Ao expirar, o álbum é apagado, e quem comprou tem 15 dias de carência. Use 0 para não expirar.
            </p>
          </div>
        </CardContent>

        <Separator />

        <CardHeader className="pt-4">
          <CardTitle className="text-base">Preço</CardTitle>
          <CardDescription>Como as fotos serão vendidas</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
            <div className="space-y-0.5">
              <Label htmlFor="lote" className="cursor-pointer text-sm font-medium">Vender só o álbum completo</Label>
              <p className="text-xs text-muted-foreground">
                {form.lote ? 'Preço único para todas as fotos' : 'Cada foto é vendida separadamente'}
              </p>
            </div>
            <Switch id="lote" checked={form.lote} onCheckedChange={(v) => set('lote', v)} />
          </div>
          <div className="space-y-2">
            <Label htmlFor="preco">{form.lote ? 'Valor do álbum (R$)' : 'Valor por foto (R$)'}</Label>
            <Input
              id="preco"
              inputMode="decimal"
              pattern="\s*[0-9]{1,8}([.,][0-9]{1,2})?\s*"
              title="Um valor como 10 ou 10,50"
              placeholder="0,00"
              value={form[campoPreco]}
              onChange={(e) => set(campoPreco, e.target.value)}
            />
          </div>
          {children}
          <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
            <div className="space-y-0.5">
              <Label htmlFor="busca-facial" className="cursor-pointer text-sm font-medium">Busca por rosto</Label>
              <p className="text-xs text-muted-foreground">
                {form.privado_rosto
                  ? 'Necessária para liberar um álbum privado por rosto'
                  : form.busca_facial
                    ? 'Quem pode ver o álbum consegue achar as próprias fotos com uma selfie'
                    : 'Os rostos deste álbum não são analisados'}
              </p>
            </div>
            <Switch
              id="busca-facial"
              checked={form.busca_facial}
              disabled={form.privado_rosto}
              onCheckedChange={(v) => set('busca_facial', v)}
            />
          </div>
          <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
            <div className="space-y-0.5">
              <Label htmlFor="privado-rosto" className="cursor-pointer text-sm font-medium">Privado por rosto</Label>
              <p className="text-xs text-muted-foreground">
                {form.privado_rosto
                  ? 'As fotos só aparecem para quem é reconhecido nelas por uma selfie'
                  : 'Qualquer pessoa com acesso ao álbum vê todas as fotos'}
              </p>
            </div>
            <Switch
              id="privado-rosto"
              checked={form.privado_rosto}
              onCheckedChange={(v) =>
                setForm((f) => ({ ...f, privado_rosto: v, busca_facial: v ? true : f.busca_facial }))
              }
            />
          </div>
        </CardContent>

        <Separator />

        <CardContent className="space-y-4 pt-4">
          {erro && <p role="alert" className="text-sm text-destructive">{erro}</p>}
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            <Button type="button" variant="outline" onClick={onCancel}>Cancelar</Button>
            <Button type="submit" disabled={loading}>
              {loading && <Loader2 className="animate-spin" />}
              {textoEnviar}
            </Button>
          </div>
        </CardContent>
      </Card>
    </form>
  )
}
