import { useEffect, useRef, useState } from 'react'
import { CloudOff, Copy, Loader2, Upload } from 'lucide-react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'
import Layout from '@/components/Layout'
import Avatar from '@/components/Avatar'
import PageHeader from '@/components/PageHeader'
import StateMessage from '@/components/StateMessage'
import { getProfile, updateProfile, uploadProfilePhoto } from '@/api/profile'
import { apiError } from '@/lib/format'
import type { Perfil } from '@/types'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Skeleton } from '@/components/ui/skeleton'

const BIO_MAX = 500
const FOTO_MAX_MB = 10
const TIPOS_FOTO = ['image/jpeg', 'image/png', 'image/webp']

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="grid gap-4 border-t py-8 md:grid-cols-[12rem_1fr] md:gap-8">
      <h2 className="font-display text-lg">{title}</h2>
      <div className="min-w-0">{children}</div>
    </section>
  )
}

function BioForm({ inicial }: { inicial: string }) {
  const [salva, setSalva] = useState(inicial)
  const [bio, setBio] = useState(inicial)
  const [salvando, setSalvando] = useState(false)
  const [erro, setErro] = useState('')
  const alterada = bio !== salva

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErro('')
    setSalvando(true)
    try {
      await updateProfile(bio)
      setSalva(bio)
      toast.success('Bio salva')
    } catch (err) {
      setErro(apiError(err, 'Não foi possível salvar a bio. Tente de novo.'))
    } finally {
      setSalvando(false)
    }
  }

  return (
    <form onSubmit={submit} className="space-y-3">
      <Label htmlFor="bio">Bio</Label>
      <Textarea
        id="bio"
        value={bio}
        onChange={(e) => setBio(e.target.value)}
        placeholder="Que tipo de evento você fotografa e em que região?"
        rows={5}
        maxLength={BIO_MAX}
        aria-describedby={erro ? 'bio-ajuda bio-erro' : 'bio-ajuda'}
        aria-invalid={!!erro || undefined}
      />
      {erro && <p id="bio-erro" role="alert" className="text-sm text-destructive">{erro}</p>}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p id="bio-ajuda" className="text-sm tabular-nums text-muted-foreground">{bio.length} de {BIO_MAX} caracteres</p>
        <div className="flex gap-2">
          {alterada && (
            <Button type="button" variant="ghost" disabled={salvando} onClick={() => { setBio(salva); setErro('') }}>
              Descartar
            </Button>
          )}
          <Button type="submit" disabled={!alterada || salvando}>
            {salvando && <Loader2 className="animate-spin" />}
            Salvar bio
          </Button>
        </div>
      </div>
    </form>
  )
}

export default function Profile() {
  const [perfil, setPerfil] = useState<Perfil | null>(null)
  const [erro, setErro] = useState(false)
  const [tentativa, setTentativa] = useState(0)
  const [enviandoFoto, setEnviandoFoto] = useState(false)
  const [erroFoto, setErroFoto] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    setErro(false)
    getProfile().then(setPerfil).catch(() => setErro(true))
  }, [tentativa])

  const handlePhotoChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    if (!TIPOS_FOTO.includes(file.type)) return setErroFoto('Use uma imagem JPG, PNG ou WebP.')
    if (file.size > FOTO_MAX_MB * 1024 * 1024) return setErroFoto(`A imagem passa de ${FOTO_MAX_MB} MB. Escolha uma menor.`)

    setErroFoto('')
    setEnviandoFoto(true)
    try {
      const { foto_perfil } = await uploadProfilePhoto(file)
      // A URL é sempre a mesma; o parâmetro evita mostrar a foto antiga do cache.
      const url = `${foto_perfil}${foto_perfil.includes('?') ? '&' : '?'}v=${Date.now()}`
      setPerfil((p) => p && { ...p, foto_perfil: { String: url, Valid: true } })
      toast.success('Foto atualizada')
    } catch (err) {
      setErroFoto(apiError(err, 'Não foi possível enviar a foto. Tente de novo.'))
    } finally {
      setEnviandoFoto(false)
    }
  }

  const copiarLink = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url)
      toast.success('Link copiado')
    } catch {
      toast.error('Não foi possível copiar. Selecione o endereço e copie manualmente.')
    }
  }

  const fotografo = perfil?.tipo === 'fotografo'
  const avatarUrl = perfil?.foto_perfil?.Valid ? perfil.foto_perfil.String : null
  const linkPublico = perfil ? `${window.location.origin}/p/${perfil.id}` : ''

  return (
    <Layout>
      <div className="mx-auto max-w-3xl">
        <PageHeader
          title="Meu perfil"
          description={fotografo ? 'Sua foto e sua bio aparecem na sua página pública.' : 'Os dados da sua conta.'}
        />

        <div className="mt-8">
          {erro && (
            <StateMessage
              tone="error"
              icon={CloudOff}
              title="Não foi possível carregar seu perfil"
              description="Verifique sua conexão e tente de novo."
              action={<Button variant="outline" onClick={() => setTentativa((t) => t + 1)}>Tentar de novo</Button>}
            />
          )}

          {!erro && !perfil && (
            <div role="status" className="space-y-6">
              <span className="sr-only">Carregando perfil…</span>
              <Skeleton className="h-24 w-24 rounded-full" />
              <Skeleton className="h-5 w-1/3" />
              <Skeleton className="h-28 w-full" />
            </div>
          )}

          {!erro && perfil && (
            <>
              <Section title="Foto">
                <div className="flex flex-wrap items-center gap-5">
                  <Avatar nome={perfil.nome} src={avatarUrl} className="h-24 w-24 text-4xl" />
                  <div className="space-y-2">
                    <Button variant="outline" onClick={() => fileRef.current?.click()} disabled={enviandoFoto}>
                      {enviandoFoto ? <Loader2 className="animate-spin" /> : <Upload aria-hidden="true" />}
                      {enviandoFoto ? 'Enviando…' : avatarUrl ? 'Trocar foto' : 'Adicionar foto'}
                    </Button>
                    <p className="text-sm text-muted-foreground">JPG, PNG ou WebP de até {FOTO_MAX_MB} MB, cortada em quadrado.</p>
                    {erroFoto && <p role="alert" className="text-sm text-destructive">{erroFoto}</p>}
                  </div>
                  <input
                    ref={fileRef}
                    type="file"
                    accept={TIPOS_FOTO.join(',')}
                    aria-label="Foto de perfil"
                    className="hidden"
                    onChange={handlePhotoChange}
                  />
                </div>
              </Section>

              {fotografo && (
                <Section title="Página pública">
                  <BioForm inicial={perfil.bio?.Valid ? perfil.bio.String : ''} />
                  <div className="mt-6 flex flex-wrap items-center gap-x-4 gap-y-2">
                    <Link to={`/p/${perfil.id}`} className="min-w-0 break-all rounded-sm text-sm text-primary underline-offset-4 hover:underline">
                      {linkPublico}
                    </Link>
                    <Button variant="outline" size="sm" onClick={() => copiarLink(linkPublico)}>
                      <Copy aria-hidden="true" />
                      Copiar link
                    </Button>
                  </div>
                </Section>
              )}

              <Section title="Conta">
                <dl className="space-y-4 text-sm">
                  <div>
                    <dt className="text-muted-foreground">Nome</dt>
                    <dd className="mt-1 break-words text-base">{perfil.nome}</dd>
                  </div>
                  <div>
                    <dt className="text-muted-foreground">E-mail</dt>
                    <dd className="mt-1 break-all text-base">{perfil.email}</dd>
                  </div>
                </dl>
                <Link to="/account/password" className="mt-5 inline-block rounded-sm py-1 text-sm text-primary underline-offset-4 hover:underline">
                  Alterar senha
                </Link>
              </Section>
            </>
          )}
        </div>
      </div>
    </Layout>
  )
}
