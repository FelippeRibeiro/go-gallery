import { useEffect, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { FileText } from 'lucide-react'
import api from '@/api/client'
import PublicOrAppLayout from '@/components/PublicOrAppLayout'
import StateMessage from '@/components/StateMessage'
import { Skeleton } from '@/components/ui/skeleton'

/** Termos de uso e política de privacidade, em texto simples, escritos no painel. */
export default function Legal() {
  const termos = useLocation().pathname === '/terms'
  const [textos, setTextos] = useState<{ termos: string; privacidade: string } | null>(null)
  const [erro, setErro] = useState(false)
  useEffect(() => {
    api.get('/config/legal').then((r) => setTextos(r.data)).catch(() => setErro(true))
  }, [])
  const texto = termos ? textos?.termos : textos?.privacidade

  return (
    <PublicOrAppLayout>
      <article className="mx-auto max-w-2xl space-y-6">
        <h1 className="text-3xl leading-tight md:text-4xl">{termos ? 'Termos de uso' : 'Política de privacidade'}</h1>
        {erro ? <StateMessage tone="error" icon={FileText} title="Não foi possível carregar o texto" />
          : !textos ? <Skeleton className="h-64 w-full" />
          : texto ? <p className="whitespace-pre-line break-words leading-relaxed">{texto}</p>
          : <StateMessage icon={FileText} title="Este texto ainda não foi publicado" />}
      </article>
    </PublicOrAppLayout>
  )
}
