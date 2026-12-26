import { useState } from 'react'
import { EyeOff, Globe, Images, Loader2, Mail, ScanFace, UserCheck, type LucideIcon } from 'lucide-react'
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
  titulo: '', descricao: '', data_evento: '', lote: false, publico: false, busca_facial: false, privado_rosto: false, exige_convite: false, valor_album: '', valor_unitario_fotografia: '', vida_util_dias: '',
}

type Fotos = 'todos' | 'convidados' | 'rosto' | 'convidados-rosto'

interface Opcao<T extends string> { valor: T; icone: LucideIcon; titulo: string; texto: string }

const eventos: Opcao<'sim' | 'nao'>[] = [
  { valor: 'sim', icone: Globe, titulo: 'Sim, todos podem saber do evento', texto: 'Nome, data, preço e capa ficam na lista de álbuns.' },
  { valor: 'nao', icone: EyeOff, titulo: 'Não, o evento fica oculto', texto: 'Ele não aparece na lista de álbuns.' },
]

const soAsSuas = 'Cada pessoa vê só as suas'
const fotosNoSite: Opcao<Fotos>[] = [
  { valor: 'todos', icone: Images, titulo: 'Qualquer pessoa', texto: 'Todos veem todas as fotos.' },
  { valor: 'rosto', icone: ScanFace, titulo: soAsSuas, texto: 'A pessoa envia uma selfie e vê só as fotos em que aparece.' },
]
const fotosOculto: Opcao<Fotos>[] = [
  { valor: 'convidados', icone: Mail, titulo: 'Só convidados', texto: 'Quem recebe o seu convite vê todas as fotos.' },
  { valor: 'rosto', icone: ScanFace, titulo: soAsSuas, texto: 'Sem convite: com uma selfie, a pessoa acha as próprias fotos pelo link ou pela busca do site.' },
  { valor: 'convidados-rosto', icone: UserCheck, titulo: 'Só convidados, e cada um vê só as suas', texto: 'Precisa de convite e de selfie. O mais protegido, bom para escolas e crianças.' },
]

/** Pergunta com uma resposta só, em cartões. */
function Escolha<T extends string>({ nome, titulo, opcoes, valor, onChange }: {
  nome: string; titulo: string; opcoes: Opcao<T>[]; valor: T; onChange: (v: T) => void
}) {
  return (
    <fieldset className="space-y-2">
      <legend className="mb-2 text-sm font-medium">{titulo}</legend>
      {opcoes.map((o) => (
        <label
          key={o.valor}
          className="flex cursor-pointer items-start gap-3 rounded-lg border p-4 transition-colors hover:border-primary/50 has-[:checked]:border-primary has-[:checked]:bg-primary/5"
        >
          <input
            type="radio"
            name={nome}
            value={o.valor}
            checked={valor === o.valor}
            onChange={() => onChange(o.valor)}
            className="mt-0.5 h-4 w-4 shrink-0 accent-primary"
          />
          <span className="min-w-0 flex-1 space-y-0.5">
            <span className="block text-sm font-medium">{o.titulo}</span>
            <span className="block text-xs text-muted-foreground">{o.texto}</span>
          </span>
          <o.icone aria-hidden="true" className="h-4 w-4 shrink-0 text-muted-foreground" />
        </label>
      ))}
    </fieldset>
  )
}

/** Formulário de criação e edição de álbum. */
export default function AlbumForm({ inicial = vazio, textoEnviar, onSubmit, onCancel, children }: Props) {
  const [form, setForm] = useState(inicial)
  const [erro, setErro] = useState('')
  const [loading, setLoading] = useState(false)

  const set = <K extends keyof CamposAlbum>(key: K, value: CamposAlbum[K]) =>
    setForm((f) => ({ ...f, [key]: value }))

  const fotos: Fotos = form.privado_rosto
    ? (form.exige_convite ? 'convidados-rosto' : 'rosto')
    : (form.publico ? 'todos' : 'convidados')
  const porRosto = form.privado_rosto

  // A busca por rosto acompanha a escolha; nos álbuns sem rosto ela pode ser mudada.
  const mudarFotos = (v: Fotos) => setForm((f) => ({
    ...f,
    privado_rosto: v === 'rosto' || v === 'convidados-rosto',
    exige_convite: v === 'convidados-rosto',
    busca_facial: v !== 'convidados',
  }))
  // Pôr no site um álbum de convidados não abre as fotos: passa a ser por rosto.
  const mudarEvento = (publico: boolean) => {
    if (publico === form.publico) return
    set('publico', publico)
    mudarFotos(publico || porRosto ? 'rosto' : 'convidados')
  }
  // Por rosto, cada pessoa só vê as próprias fotos: não há álbum completo à venda.
  const lote = form.lote && !porRosto

  const campoPreco = lote ? 'valor_album' : 'valor_unitario_fotografia'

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
        lote,
        busca_facial: dados.busca_facial || dados.privado_rosto,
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
          <CardTitle className="text-base">Privacidade</CardTitle>
          <CardDescription>Você e os fotógrafos do álbum sempre veem tudo</CardDescription>
        </CardHeader>
        <CardContent className="space-y-6">
          <Escolha
            nome="evento"
            titulo="O evento aparece no site?"
            opcoes={eventos}
            valor={form.publico ? 'sim' : 'nao'}
            onChange={(v) => mudarEvento(v === 'sim')}
          />
          <Escolha
            nome="fotos"
            titulo="Quem vê as fotos?"
            opcoes={form.publico ? fotosNoSite : fotosOculto}
            valor={fotos}
            onChange={mudarFotos}
          />
          {!porRosto && (
            <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
              <div className="space-y-0.5">
                <Label htmlFor="busca-facial" className="cursor-pointer text-sm font-medium">Permitir encontrar fotos pelo rosto</Label>
                <p className="text-xs text-muted-foreground">
                  {!form.busca_facial
                    ? 'Os rostos deste álbum não são analisados'
                    : form.publico
                      ? 'Qualquer pessoa pode achar as próprias fotos com uma selfie'
                      : 'Os convidados podem achar as próprias fotos com uma selfie'}
                </p>
              </div>
              <Switch id="busca-facial" checked={form.busca_facial} onCheckedChange={(v) => set('busca_facial', v)} />
            </div>
          )}
          {porRosto && !form.exige_convite && (
            <p className="text-xs text-muted-foreground">
              A capa fica visível para {form.publico ? 'todos' : 'quem tem o link'}. Evite uma imagem com alguém que precise ficar reservado.
            </p>
          )}
        </CardContent>

        <Separator />

        <CardHeader className="pt-4">
          <CardTitle className="text-base">Preço</CardTitle>
          <CardDescription>Como as fotos serão vendidas</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {porRosto ? (
            <p className="text-xs text-muted-foreground">Neste tipo de álbum, as fotos são vendidas uma a uma.</p>
          ) : (
            <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
              <div className="space-y-0.5">
                <Label htmlFor="lote" className="cursor-pointer text-sm font-medium">Vender só o álbum completo</Label>
                <p className="text-xs text-muted-foreground">
                  {form.lote ? 'Preço único para todas as fotos' : 'Cada foto é vendida separadamente'}
                </p>
              </div>
              <Switch id="lote" checked={form.lote} onCheckedChange={(v) => set('lote', v)} />
            </div>
          )}
          <div className="space-y-2">
            <Label htmlFor="preco">{lote ? 'Valor do álbum (R$)' : 'Valor por foto (R$)'}</Label>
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
