import { Link } from 'react-router-dom'
import { useConfig } from '@/context/ConfigContext'

/** Rodapé com o texto e os links definidos no painel. Some se não houver nada. */
export default function Footer() {
  const { config: c } = useConfig()
  if (!c.rodape && !c.tem_termos && !c.tem_privacidade && !c.email_contato) return null
  const link = 'rounded-sm underline-offset-4 hover:text-foreground hover:underline'
  return (
    <footer className="border-t px-4 py-6 text-sm text-muted-foreground">
      <div className="mx-auto flex max-w-6xl flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <p className="max-w-xl whitespace-pre-line break-words">{c.rodape}</p>
        <nav aria-label="Rodapé" className="flex shrink-0 flex-wrap gap-x-5 gap-y-2">
          {c.tem_termos && <Link to="/terms" className={link}>Termos de uso</Link>}
          {c.tem_privacidade && <Link to="/privacy" className={link}>Privacidade</Link>}
          {c.email_contato && <a href={`mailto:${c.email_contato}`} className={link}>Contato</a>}
        </nav>
      </div>
    </footer>
  )
}
