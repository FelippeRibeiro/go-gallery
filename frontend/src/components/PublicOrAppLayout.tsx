import Footer from '@/components/Footer'
import Layout from '@/components/Layout'
import PublicHeader from '@/components/PublicHeader'
import SkipLink from '@/components/SkipLink'
import { useAuth } from '@/context/AuthContext'

export default function PublicOrAppLayout({ children }: { children: React.ReactNode }) {
  const { isAuthenticated } = useAuth()

  if (isAuthenticated) {
    return <Layout>{children}</Layout>
  }

  return (
    <div className="flex min-h-screen flex-col bg-background text-foreground">
      <SkipLink />
      <PublicHeader />
      <main id="conteudo" tabIndex={-1} className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 outline-none md:py-12">
        {children}
      </main>
      <Footer />
    </div>
  )
}
