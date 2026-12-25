import { useEffect, useRef, useState } from 'react'
import { CloudOff, Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import { deleteLogo, getConfig, updateConfig, uploadLogo, type RespostaConfig } from '@/api/admin'
import StateMessage from '@/components/StateMessage'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useConfig } from '@/context/ConfigContext'
import { apiError } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { ConfigAdmin, Plano } from '@/types'

export type SecaoConfig = 'geral' | 'aparencia' | 'textos' | 'planos'

/** Campos enviados por seção: salvar uma não mexe nas outras. */
const CAMPOS: Record<SecaoConfig, (keyof ConfigAdmin)[]> = {
  geral: ['modo', 'cadastro_clientes', 'cadastro_fotografos', 'busca_facial'],
  aparencia: ['nome', 'cor_destaque', 'cor_fundo'],
  textos: ['descricao', 'email_contato', 'titulo_inicio', 'texto_inicio', 'texto_login', 'rodape', 'termos', 'privacidade'],
  planos: ['gratis', 'premium', 'premium_preco'],
}

const MODOS = [
  { valor: 'saas', titulo: 'SaaS, com vários fotógrafos', texto: 'Cada fotógrafo cria a conta dele e recebe na própria conta do Mercado Pago. Você fica com a comissão e a mensalidade.' },
  { valor: 'unico', titulo: 'Produto de uma pessoa só', texto: 'Todas as vendas caem na sua conta. Sem planos, limites ou comissão, e o cadastro público cria apenas clientes.' },
] as const

/** Campo de número com vírgula; guarda o valor multiplicado por fator (ex.: centavos). */
function Numero({ id, label, dica, valor, fator, onChange }: { id: string; label: string; dica?: string; valor: number; fator: number; onChange: (n: number) => void }) {
  const casas = fator === 1 ? 0 : 2
  const [texto, setTexto] = useState(() => (valor / fator).toLocaleString('pt-BR', { minimumFractionDigits: casas, useGrouping: false }))
  const invalido = !/^\d+(,\d{1,2})?$/.test(texto) || (casas === 0 && texto.includes(','))
  return (
    <div className="space-y-2">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        inputMode="decimal"
        required
        value={texto}
        aria-invalid={invalido}
        ref={(el) => el?.setCustomValidity(invalido ? 'Digite um número, como 10 ou 2,50' : '')}
        onChange={(e) => {
          const t = e.target.value.replace('.', ',')
          setTexto(t)
          const n = Number(t.replace(',', '.'))
          if (Number.isFinite(n)) onChange(Math.round(n * fator))
        }}
      />
      {dica && <p className="text-xs text-muted-foreground">{dica}</p>}
    </div>
  )
}

function CamposPlano({ id, titulo, plano, onChange }: { id: string; titulo: string; plano: Plano; onChange: (p: Plano) => void }) {
  return (
    <fieldset className="space-y-4 rounded-xl border bg-card p-5">
      <legend className="px-1 font-display text-lg">{titulo}</legend>
      <div className="grid gap-4 sm:grid-cols-2">
        <Numero id={`${id}-albuns`} label="Álbuns" dica="0 = sem limite" valor={plano.max_albuns} fator={1} onChange={(n) => onChange({ ...plano, max_albuns: n })} />
        <Numero id={`${id}-espaco`} label="Armazenamento (GB)" dica="0 = sem limite" valor={plano.armazenamento_mb} fator={1024} onChange={(n) => onChange({ ...plano, armazenamento_mb: n })} />
        <Numero id={`${id}-fixa`} label="Taxa fixa por venda (R$)" valor={plano.taxa_fixa} fator={100} onChange={(n) => onChange({ ...plano, taxa_fixa: n })} />
        <Numero id={`${id}-perc`} label="Taxa percentual (%)" dica="Somada à fixa" valor={plano.taxa_percentual} fator={100} onChange={(n) => onChange({ ...plano, taxa_percentual: n })} />
      </div>
    </fieldset>
  )
}

export default function Configuracao({ secao }: { secao: SecaoConfig }) {
  const { config: publica, aplicar } = useConfig()
  const [c, setC] = useState<ConfigAdmin | null>(null)
  const [erro, setErro] = useState(false)
  const [salvando, setSalvando] = useState(false)
  const [erroSalvar, setErroSalvar] = useState('')
  const arquivo = useRef<HTMLInputElement>(null)

  useEffect(() => { getConfig().then((r) => setC(r.config)).catch(() => setErro(true)) }, [])

  if (erro) return <StateMessage tone="error" icon={CloudOff} title="Não foi possível carregar a configuração" />
  if (!c) return <Skeleton className="h-72 rounded-xl" />

  const mudar = (p: Partial<ConfigAdmin>) => setC({ ...c, ...p })
  const enviar = async (acao: () => Promise<RespostaConfig>, ok: string) => {
    setSalvando(true)
    setErroSalvar('')
    try {
      const r = await acao()
      // Mantém o que está sendo editado; só o logotipo e a seção salva mudam.
      setC((atual) => ({ ...r.config, ...atual, logo: r.config.logo }))
      aplicar(r.publica)
      toast.success(ok)
    } catch (e) {
      setErroSalvar(apiError(e, 'Não foi possível salvar. Tente de novo.'))
    } finally {
      setSalvando(false)
    }
  }
  const salvar = (e: React.FormEvent) => {
    e.preventDefault()
    enviar(() => updateConfig(Object.fromEntries(CAMPOS[secao].map((k) => [k, c[k]])) as Partial<ConfigAdmin>), 'Alterações salvas')
  }

  const texto = (k: 'nome' | 'email_contato' | 'titulo_inicio', label: string, max: number, extra: React.ComponentProps<typeof Input> = {}) => (
    <div className="space-y-2">
      <Label htmlFor={k}>{label}</Label>
      <Input id={k} maxLength={max} value={c[k]} onChange={(e) => mudar({ [k]: e.target.value })} {...extra} />
    </div>
  )
  const longo = (k: 'descricao' | 'texto_inicio' | 'texto_login' | 'rodape' | 'termos' | 'privacidade', label: string, max: number, linhas: number, dica?: string) => (
    <div className="space-y-2">
      <Label htmlFor={k}>{label}</Label>
      <Textarea id={k} maxLength={max} rows={linhas} className="resize-y" value={c[k]} onChange={(e) => mudar({ [k]: k === 'descricao' ? e.target.value.replace(/\n/g, ' ') : e.target.value })} />
      {dica && <p className="text-xs text-muted-foreground">{dica}</p>}
    </div>
  )
  const chave = (k: 'cadastro_clientes' | 'cadastro_fotografos' | 'busca_facial', label: string, dica: string) => (
    <div className="flex items-center justify-between gap-4 p-4">
      <div>
        <Label htmlFor={k}>{label}</Label>
        <p className="mt-1 text-xs text-muted-foreground">{dica}</p>
      </div>
      <Switch id={k} checked={c[k]} onCheckedChange={(v) => mudar({ [k]: v })} />
    </div>
  )
  const cor = (k: 'cor_destaque' | 'cor_fundo', label: string, dica: string) => (
    <div className="space-y-2">
      <Label htmlFor={k}>{label}</Label>
      <div className="flex gap-2">
        <input type="color" aria-label={`${label}: escolher`} value={/^#[0-9a-f]{6}$/i.test(c[k]) ? c[k] : '#000000'} onChange={(e) => mudar({ [k]: e.target.value })} className="h-10 w-14 cursor-pointer rounded-md border border-input bg-transparent p-1" />
        <Input id={k} value={c[k]} pattern="#[0-9a-fA-F]{6}" title="Use o formato #RRGGBB" required maxLength={7} className="font-mono" onChange={(e) => mudar({ [k]: e.target.value })} />
      </div>
      <p className="text-xs text-muted-foreground">{dica}</p>
    </div>
  )

  return (
    <form onSubmit={salvar} className="max-w-2xl space-y-6">
      {secao === 'geral' && (
        <>
          <fieldset className="space-y-3">
            <legend className="mb-3 font-display text-xl">Como a plataforma funciona</legend>
            {MODOS.map((m) => (
              <label key={m.valor} className={cn('flex cursor-pointer gap-3 rounded-xl border p-4 focus-within:ring-2 focus-within:ring-ring', c.modo === m.valor ? 'border-primary bg-primary/10' : 'hover:bg-accent')}>
                <input type="radio" name="modo" value={m.valor} checked={c.modo === m.valor} onChange={() => mudar({ modo: m.valor })} className="mt-1 accent-primary" />
                <span>
                  <span className="block text-sm font-medium">{m.titulo}</span>
                  <span className="mt-1 block text-sm text-muted-foreground">{m.texto}</span>
                </span>
              </label>
            ))}
          </fieldset>
          <div className="divide-y rounded-xl border bg-card">
            {chave('cadastro_clientes', 'Cadastro de clientes', 'Desligado, só entra quem receber convite.')}
            {c.modo === 'saas' && chave('cadastro_fotografos', 'Cadastro de fotógrafos', 'Desligado, só você transforma uma conta em fotógrafo.')}
            {chave('busca_facial', 'Busca por rosto', 'Desligada, a busca some do site e fotos novas não são analisadas.')}
          </div>
        </>
      )}

      {secao === 'aparencia' && (
        <>
          {texto('nome', 'Nome', 40, { required: true })}
          <div className="space-y-2">
            <p className="text-sm font-medium">Logotipo</p>
            <div className="flex flex-wrap items-center gap-3">
              {publica.logo_url
                ? <img src={publica.logo_url} alt="Logotipo atual" className="h-12 max-w-[200px] rounded-md border object-contain p-1" />
                : <p className="text-sm text-muted-foreground">Sem logotipo: aparece o nome.</p>}
              <Button type="button" variant="outline" size="sm" disabled={salvando} onClick={() => arquivo.current?.click()}>Enviar imagem</Button>
              {publica.logo_url && <Button type="button" variant="ghost" size="sm" disabled={salvando} onClick={() => enviar(deleteLogo, 'Logotipo removido')}>Remover</Button>}
            </div>
            <input ref={arquivo} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" onChange={(e) => {
              const f = e.target.files?.[0]
              e.target.value = ''
              if (f) enviar(() => uploadLogo(f), 'Logotipo atualizado')
            }} />
            <p className="text-xs text-muted-foreground">PNG com fundo transparente fica melhor. É salvo assim que você envia.</p>
          </div>
          <div className="grid gap-6 sm:grid-cols-2">
            {cor('cor_destaque', 'Cor de destaque', 'Botões, links e seleção.')}
            {cor('cor_fundo', 'Cor de fundo', 'Bem escura ou bem clara. O restante das cores acompanha.')}
          </div>
        </>
      )}

      {secao === 'textos' && (
        <>
          {texto('titulo_inicio', 'Título da página inicial', 120, { required: true })}
          {longo('texto_inicio', 'Texto da página inicial', 500, 3)}
          {longo('texto_login', 'Texto da tela de entrada', 500, 2)}
          {longo('descricao', 'Descrição', 300, 2, 'Aparece no Google e na prévia de links.')}
          {texto('email_contato', 'E-mail de contato', 254, { type: 'email' })}
          {longo('rodape', 'Rodapé', 500, 2)}
          {longo('termos', 'Termos de uso', 40000, 8, 'Em branco, o link não aparece no site.')}
          {longo('privacidade', 'Política de privacidade', 40000, 8, 'Em branco, o link não aparece no site.')}
        </>
      )}

      {secao === 'planos' && (
        <>
          {c.modo === 'unico' && <p className="rounded-lg border border-warning/40 bg-warning/10 p-4 text-sm">Os planos só valem no modo SaaS. Hoje a plataforma está no modo de uma pessoa só.</p>}
          <CamposPlano id="gratis" titulo="Gratuito" plano={c.gratis} onChange={(gratis) => mudar({ gratis })} />
          <CamposPlano id="premium" titulo="Premium" plano={c.premium} onChange={(premium) => mudar({ premium })} />
          <div className="max-w-xs">
            <Numero id="preco" label="Mensalidade do premium (R$)" dica="0 = não vender o premium" valor={c.premium_preco} fator={100} onChange={(premium_preco) => mudar({ premium_preco })} />
          </div>
          <p className="text-sm text-muted-foreground">
            A comissão nunca passa da metade da venda. Novas taxas valem para os pedidos que ainda não foram para o pagamento,
            e quem já assina continua pagando a mensalidade antiga.
          </p>
        </>
      )}

      {erroSalvar && <p role="alert" className="text-sm text-destructive">{erroSalvar}</p>}
      <Button type="submit" disabled={salvando}>{salvando && <Loader2 className="animate-spin" />}Salvar alterações</Button>
    </form>
  )
}
