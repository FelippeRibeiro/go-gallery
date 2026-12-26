import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import StateMessage from '@/components/StateMessage'
import AlbumForm from '@/components/AlbumForm'
import { deleteAlbum, getAlbum, updateAlbum } from '@/api/albums'
import type { Album } from '@/types'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { apiError } from '@/lib/format'

export default function AlbumEdit() {
  const albumId = Number(useParams().id)
  const navigate = useNavigate()
  const [album, setAlbum] = useState<Album | null>(null)
  const [erro, setErro] = useState('')
  const [confirmando, setConfirmando] = useState(false)
  const [excluindo, setExcluindo] = useState(false)

  useEffect(() => {
    let cancelado = false
    getAlbum(albumId)
      .then((res) => {
        if (cancelado) return
        if (res.papel === 'dono') setAlbum(res.album)
        else setErro('Só o dono do álbum pode editá-lo.')
      })
      .catch((e) => { if (!cancelado) setErro(apiError(e, 'Não foi possível carregar o álbum.')) })
    return () => { cancelado = true }
  }, [albumId])

  const excluir = async () => {
    setExcluindo(true)
    try {
      await deleteAlbum(albumId)
      toast.success('Álbum excluído')
      navigate('/dashboard', { replace: true })
    } catch (e) {
      toast.error(apiError(e, 'Não foi possível excluir o álbum.'))
      setExcluindo(false)
    }
  }

  return (
    <Layout>
      <div className="mx-auto max-w-xl space-y-6">
        <PageHeader title="Editar álbum" />

        {erro && (
          <StateMessage
            tone="error"
            title={erro}
            action={<Button asChild variant="outline"><Link to="/dashboard">Voltar aos álbuns</Link></Button>}
          />
        )}
        {!erro && !album && (
          <div role="status">
            <span className="sr-only">Carregando álbum…</span>
            <Skeleton className="h-96 w-full rounded-lg" />
          </div>
        )}

        {album && (
          <>
            <AlbumForm
              inicial={{
                titulo: album.Titulo,
                descricao: album.Descricao?.Valid ? album.Descricao.String : '',
                data_evento: album.DataEvento.slice(0, 10),
                lote: album.Lote,
                publico: album.Publico,
                busca_facial: album.BuscaFacial,
                privado_rosto: album.PrivadoRosto,
                exige_convite: album.ExigeConvite,
                valor_album: album.ValorAlbum.replace('.', ','),
                valor_unitario_fotografia: album.ValorUnitarioFotografia.replace('.', ','),
                vida_util_dias: album.ExpiraEm?.Valid
                  ? String(Math.max(1, Math.ceil((new Date(album.ExpiraEm.Time).getTime() - Date.now()) / 86400000)))
                  : '',
              }}
              textoEnviar="Salvar"
              onCancel={() => navigate(`/albums/${albumId}`)}
              onSubmit={async (dados) => {
                await updateAlbum(albumId, dados)
                toast.success('Álbum atualizado')
                navigate(`/albums/${albumId}`)
              }}
            >
              <p className="text-xs text-muted-foreground">
                O novo preço vale para todas as fotos do álbum. Pedidos já feitos mantêm o preço antigo.
              </p>
            </AlbumForm>

            <section className="flex flex-col gap-4 rounded-lg border p-5 sm:flex-row sm:items-center sm:justify-between">
              <div>
                <h2 className="text-sm font-medium">Excluir álbum</h2>
                <p className="mt-1 text-xs text-muted-foreground">
                  Ele deixa de aparecer para todos, e as fotos são apagadas depois de 7 dias. Quem já comprou continua com os downloads.
                </p>
              </div>
              <Dialog open={confirmando} onOpenChange={setConfirmando}>
                <DialogTrigger asChild>
                  <Button variant="destructive" className="shrink-0"><Trash2 /> Excluir</Button>
                </DialogTrigger>
                <DialogContent className="sm:max-w-md">
                  <DialogHeader>
                    <DialogTitle>Excluir “{album.Titulo}”?</DialogTitle>
                    <DialogDescription>
                      O álbum e os convites pendentes deixam de funcionar, e não é possível desfazer pelo site. As fotos que ninguém comprou são apagadas depois de 7 dias.
                      Quem já comprou continua com os downloads.
                    </DialogDescription>
                  </DialogHeader>
                  <DialogFooter>
                    <Button variant="outline" onClick={() => setConfirmando(false)} disabled={excluindo}>Cancelar</Button>
                    <Button variant="destructive" onClick={excluir} disabled={excluindo}>
                      {excluindo ? 'Excluindo…' : 'Excluir álbum'}
                    </Button>
                  </DialogFooter>
                </DialogContent>
              </Dialog>
            </section>
          </>
        )}
      </div>
    </Layout>
  )
}
