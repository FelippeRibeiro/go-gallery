import { Navigate, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import Layout from '@/components/Layout'
import PageHeader from '@/components/PageHeader'
import AlbumForm from '@/components/AlbumForm'
import AvisoPlano from '@/components/AvisoPlano'
import { createAlbum } from '@/api/albums'
import { useAuth } from '@/context/AuthContext'

export default function AlbumCreate() {
  const navigate = useNavigate()
  const { user } = useAuth()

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
            const album = await createAlbum(dados)
            toast.success('Álbum criado')
            navigate(`/albums/${album.ID}`)
          }}
        />
      </div>
    </Layout>
  )
}
