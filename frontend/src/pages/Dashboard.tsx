import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { CloudOff, Images, Mail, PlusCircle, SearchX } from 'lucide-react'
import Layout from '@/components/Layout'
import AlbumCard, { AlbumGridSkeleton, albumGridClass } from '@/components/AlbumCard'
import AvisoPlano from '@/components/AvisoPlano'
import PageHeader from '@/components/PageHeader'
import SearchInput from '@/components/SearchInput'
import StateMessage from '@/components/StateMessage'
import { listAlbums } from '@/api/albums'
import { useAuth } from '@/context/AuthContext'
import { contemBusca } from '@/lib/search'
import type { Album } from '@/types'
import { Button } from '@/components/ui/button'

const plural = (n: number) => `${n} ${n === 1 ? 'álbum' : 'álbuns'}`

export default function Dashboard() {
  const { user } = useAuth()
  const isClient = user?.tipo === 'cliente'
  // null = carregando
  const [albums, setAlbums] = useState<Album[] | null>(null)
  const [erro, setErro] = useState(false)
  const [tentativa, setTentativa] = useState(0)
  const [busca, setBusca] = useState('')

  useEffect(() => {
    setErro(false)
    listAlbums().then(setAlbums).catch(() => setErro(true))
  }, [tentativa])

  const visiveis = albums?.filter((a) => contemBusca(busca, a.Titulo, a.Descricao?.Valid ? a.Descricao.String : ''))

  let descricao = isClient ? 'Álbuns que os fotógrafos compartilharam com você.' : 'Álbuns que você criou ou em que colabora.'
  if (albums && visiveis && albums.length > 0) {
    descricao = busca
      ? `${visiveis.length} de ${plural(albums.length)}`
      : isClient
        ? `${plural(albums.length)} compartilhado${albums.length === 1 ? '' : 's'} com você`
        : `${plural(albums.length)}, ${albums.filter((a) => a.Publico).length} em Descobrir`
  }

  return (
    <Layout>
      <div className="mx-auto max-w-6xl space-y-8">
        <PageHeader
          title="Meus álbuns"
          description={<span aria-live="polite">{descricao}</span>}
          actions={
            !isClient && !!albums?.length && (
              <Button asChild>
                <Link to="/albums/new">
                  <PlusCircle aria-hidden="true" />
                  Novo álbum
                </Link>
              </Button>
            )
          }
        />

        <AvisoPlano />

        {erro && (
          <StateMessage
            tone="error"
            icon={CloudOff}
            title="Não foi possível carregar seus álbuns"
            description="Verifique sua conexão e tente de novo."
            action={<Button variant="outline" onClick={() => setTentativa((t) => t + 1)}>Tentar de novo</Button>}
          />
        )}

        {!erro && !albums && <AlbumGridSkeleton />}

        {!erro && albums?.length === 0 && (
          isClient ? (
            <StateMessage
              icon={Mail}
              title="Nenhum álbum compartilhado com você"
              description="Quando um fotógrafo convidar você, o link chega por e-mail e o álbum passa a aparecer aqui. Seu evento também pode estar entre os álbuns públicos."
              action={<Button asChild><Link to="/discover">Procurar meu evento</Link></Button>}
            />
          ) : (
            <StateMessage
              icon={Images}
              title="Publique seu primeiro álbum"
              description="Crie o álbum com a data e o preço, envie as fotos e convide seus clientes por e-mail. Eles veem as prévias e compram as que quiserem."
              action={
                <Button asChild>
                  <Link to="/albums/new">
                    <PlusCircle aria-hidden="true" />
                    Criar primeiro álbum
                  </Link>
                </Button>
              }
            />
          )
        )}

        {!erro && albums && albums.length > 0 && visiveis && (
          <>
            <SearchInput
              className="max-w-sm"
              label="Buscar nos meus álbuns"
              placeholder="Buscar pelo título ou descrição"
              value={busca}
              onChange={setBusca}
            />
            {visiveis.length === 0 ? (
              <StateMessage
                icon={SearchX}
                title={`Nenhum álbum encontrado para “${busca}”`}
                action={<Button variant="outline" onClick={() => setBusca('')}>Limpar busca</Button>}
              />
            ) : (
              <div className={albumGridClass}>
                {visiveis.map((album, i) => (
                  <AlbumCard key={album.ID} album={album} showVisibility={!isClient} eager={i < 3} />
                ))}
              </div>
            )}
          </>
        )}
      </div>
    </Layout>
  )
}
