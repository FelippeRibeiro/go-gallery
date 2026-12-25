import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import api from '@/api/client'
import type { ConfigPublica } from '@/types'

/** Usada só até a configuração chegar, no servidor de desenvolvimento. */
const PADRAO: ConfigPublica = {
  modo: 'saas', nome: 'Go Gallery', descricao: '', email_contato: '', logo_url: '',
  titulo_inicio: 'Encontre as fotos do seu evento', texto_inicio: '', texto_login: '', rodape: '',
  tem_termos: false, tem_privacidade: false, cadastro_clientes: true, cadastro_fotografos: true,
  busca_facial: false, tema_claro: false, css: '',
}

// O servidor embute a configuração no HTML, para a página abrir com o nome e as
// cores certas. O Vite, no desenvolvimento, não faz isso.
function embutida(): ConfigPublica | null {
  try {
    return JSON.parse(document.getElementById('config')?.textContent ?? '')
  } catch {
    return null
  }
}

const inicial = embutida()

function aplicarTema(c: ConfigPublica) {
  let estilo = document.getElementById('tema')
  if (!estilo) {
    estilo = document.createElement('style')
    estilo.id = 'tema'
    document.head.append(estilo)
  }
  // Vem calculado do servidor: só números e nomes de variáveis.
  estilo.textContent = `html:root{${c.css}}`
  document.title = c.nome
}

const ConfigContext = createContext<{ config: ConfigPublica; aplicar: (c: ConfigPublica) => void } | null>(null)

export function ConfigProvider({ children }: { children: ReactNode }) {
  const [config, setConfig] = useState(inicial ?? PADRAO)
  const aplicar = (c: ConfigPublica) => {
    aplicarTema(c)
    setConfig(c)
  }
  useEffect(() => {
    if (!inicial) api.get<ConfigPublica>('/config').then((r) => aplicar(r.data)).catch(() => { /* fica o padrão */ })
  }, [])
  return <ConfigContext.Provider value={{ config, aplicar }}>{children}</ConfigContext.Provider>
}

export function useConfig() {
  const ctx = useContext(ConfigContext)
  if (!ctx) throw new Error('useConfig fora do ConfigProvider')
  return ctx
}
