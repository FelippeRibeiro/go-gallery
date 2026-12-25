import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { getPlan } from '@/api/plan'
import { useAuth } from '@/context/AuthContext'
import { useConfig } from '@/context/ConfigContext'
import { Button } from '@/components/ui/button'
import type { PlanoInfo } from '@/types'

/** Avisa o fotógrafo do que o impede de vender ou de criar álbuns. */
export default function AvisoPlano({ criando }: { criando?: boolean }) {
  const { user } = useAuth()
  const { config } = useConfig()
  const [plano, setPlano] = useState<PlanoInfo | null>(null)
  const vale = config.modo === 'saas' && user?.tipo === 'fotografo'

  useEffect(() => {
    if (vale) getPlan().then(setPlano).catch(() => { /* o aviso é um extra */ })
  }, [vale])

  if (!vale || !plano) return null
  const max = plano.plano.max_albuns
  const avisos = []
  if (criando && max > 0 && plano.uso.albuns >= max) {
    avisos.push({ texto: `Seu plano permite ${max === 1 ? 'um álbum' : `${max} álbuns`}, e você já chegou ao limite.`, botao: 'Ver planos' })
  }
  if (!plano.conta || plano.conta.erro) {
    avisos.push({
      texto: plano.conta
        ? 'A conexão com o Mercado Pago parou de funcionar, e suas vendas estão pausadas.'
        : 'Conecte sua conta do Mercado Pago para vender. Até lá, os clientes veem as fotos, mas não conseguem comprar.',
      botao: plano.conta ? 'Reconectar' : 'Conectar conta',
    })
  }
  return (
    <>
      {avisos.map(({ texto, botao }) => (
        <div key={botao} className="flex flex-col gap-3 rounded-lg border border-warning/40 bg-warning/10 p-4 sm:flex-row sm:items-center sm:justify-between">
          <p className="text-sm">{texto}</p>
          <Button size="sm" variant="outline" className="shrink-0" asChild><Link to="/plan">{botao}</Link></Button>
        </div>
      ))}
    </>
  )
}
