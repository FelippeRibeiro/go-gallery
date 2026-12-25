import { useState } from 'react'
import { Navigate, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import AlbumForm from '@/components/AlbumForm'
import AvisoPlano from '@/components/AvisoPlano'
import { createAlbum } from '@/api/albums'
import { useAuth } from '@/context/AuthContext'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

export default function AlbumCreate() {
  const navigate = useNavigate()
  const { user } = useAuth()
  const [publico, setPublico] = useState(false)

  // A API também recusa: só fotógrafos criam álbuns.
  if (user?.tipo === 'cliente') return <Navigate to="/dashboard" replace />

  return (
    <Layout>
      <div className="mx-auto max-w-xl space-y-6">
        <PageHeader title="Novo álbum" />
        <AvisoPlano criando />
        <AlbumForm
          textoEnviar="Criar álbum"
          onCancel={() => navigate('/dashboard')}
          onSubmit={async (dados) => {
            const album = await createAlbum({ ...dados, publico })
            toast.success('Álbum criado')
            navigate(`/albums/${album.ID}`)
          }}
        >
          <div className="flex items-center justify-between gap-4 rounded-lg border p-4">
            <div className="space-y-0.5">
              <Label htmlFor="publico" className="cursor-pointer text-sm font-medium">Álbum público</Label>
              <p className="text-xs text-muted-foreground">
                {publico ? 'Qualquer pessoa pode ver' : 'Só quem você convidar pode ver'}
              </p>
            </div>
            <Switch id="publico" checked={publico} onCheckedChange={setPublico} />
          </div>
        </AlbumForm>
      </div>
    </Layout>
  )
}
