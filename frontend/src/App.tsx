import { lazy, Suspense } from 'react'
import { BrowserRouter, Routes, Route, Navigate, useLocation } from 'react-router-dom'
import { Toaster } from 'sonner'
import { Loader2 } from 'lucide-react'
import { AuthProvider, useAuth } from '@/context/AuthContext'
import { ConfigProvider, useConfig } from '@/context/ConfigContext'

// Cada página vira um arquivo próprio, baixado só quando a rota é aberta.
const Login = lazy(() => import('@/pages/Login'))
const Register = lazy(() => import('@/pages/Register'))
const Dashboard = lazy(() => import('@/pages/Dashboard'))
const AlbumCreate = lazy(() => import('@/pages/AlbumCreate'))
const AlbumDetail = lazy(() => import('@/pages/AlbumDetail'))
const AlbumEdit = lazy(() => import('@/pages/AlbumEdit'))
const ForgotPassword = lazy(() => import('@/pages/ForgotPassword'))
const ResetPassword = lazy(() => import('@/pages/ResetPassword'))
const ChangePassword = lazy(() => import('@/pages/ChangePassword'))
const AcceptInvite = lazy(() => import('@/pages/AcceptInvite'))
const Home = lazy(() => import('@/pages/Home'))
const PublicGallery = lazy(() => import('@/pages/PublicGallery'))
const Order = lazy(() => import('@/pages/Order'))
const Orders = lazy(() => import('@/pages/Orders'))
const PublicPhotographer = lazy(() => import('@/pages/PublicPhotographer'))
const Discover = lazy(() => import('@/pages/Discover'))
const Profile = lazy(() => import('@/pages/Profile'))
const Sales = lazy(() => import('@/pages/Sales'))
const Sale = lazy(() => import('@/pages/Sale'))
const FindMe = lazy(() => import('@/pages/FindMe'))
const Plan = lazy(() => import('@/pages/Plan'))
const Admin = lazy(() => import('@/pages/Admin'))
const Legal = lazy(() => import('@/pages/Legal'))
const Consulta = lazy(() => import('@/pages/Consulta'))
const Acesso = lazy(() => import('@/pages/Acesso'))

// Após um deploy, uma aba aberta pode pedir um arquivo de página que não existe
// mais. Recarregar busca a versão nova; o intervalo evita um laço de recargas.
window.addEventListener('vite:preloadError', () => {
  const ultima = Number(sessionStorage.getItem('recarga') ?? 0)
  if (Date.now() - ultima < 10_000) return
  sessionStorage.setItem('recarga', String(Date.now()))
  window.location.reload()
})

function PageLoading() {
  return (
    <div role="status" className="flex min-h-screen items-center justify-center bg-background">
      <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" aria-hidden="true" />
      <span className="sr-only">Carregando página...</span>
    </div>
  )
}

function PrivateRoute({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, checking } = useAuth()
  const { pathname, search } = useLocation()
  if (isAuthenticated) return <>{children}</>
  if (checking) return <PageLoading />
  // Volta à página pedida depois do login.
  return <Navigate to={`/login?redirect=${encodeURIComponent(pathname + search)}`} replace />
}

function Avisos() {
  const { config } = useConfig()
  return <Toaster theme={config.tema_claro ? 'light' : 'dark'} richColors position="top-right" closeButton />
}

export default function App() {
  return (
    <ConfigProvider><AuthProvider>
      {/* startTransition mantém a página atual na tela enquanto a próxima carrega */}
      <BrowserRouter future={{ v7_startTransition: true }}>
        <Avisos />
        <Suspense fallback={<PageLoading />}>
          <Routes>
            {/* Public routes */}
            <Route path="/" element={<Home />} />
            <Route path="/find-me" element={<FindMe />} />
            <Route path="/login" element={<Login />} />
            <Route path="/register" element={<Register />} />
            <Route path="/accept-invite" element={<AcceptInvite />} />
            <Route path="/forgot-password" element={<ForgotPassword />} />
            <Route path="/reset-password" element={<ResetPassword />} />
            {/* Reacesso de quem comprou sem conta */}
            <Route path="/consulta" element={<Consulta />} />
            <Route path="/acesso/:token" element={<Acesso />} />
            <Route path="/gallery" element={<PublicGallery />} />
            <Route path="/p/:id" element={<PublicPhotographer />} />
            <Route path="/discover" element={<Discover />} />
            {/* Álbum: rota única para dono, colaborador, cliente e visitante público */}
            <Route path="/albums/:id" element={<AlbumDetail />} />

            <Route path="/terms" element={<Legal />} />
            <Route path="/privacy" element={<Legal />} />

            {/* Protected routes */}
            <Route path="/plan" element={<PrivateRoute><Plan /></PrivateRoute>} />
            <Route path="/admin" element={<PrivateRoute><Admin /></PrivateRoute>} />
            <Route
              path="/dashboard"
              element={<PrivateRoute><Dashboard /></PrivateRoute>}
            />
            <Route
              path="/albums/new"
              element={<PrivateRoute><AlbumCreate /></PrivateRoute>}
            />
            <Route
              path="/albums/:id/edit"
              element={<PrivateRoute><AlbumEdit /></PrivateRoute>}
            />
            <Route
              path="/account/password"
              element={<PrivateRoute><ChangePassword /></PrivateRoute>}
            />
            <Route
              path="/orders"
              element={<PrivateRoute><Orders /></PrivateRoute>}
            />
            <Route
              path="/orders/:id"
              element={<PrivateRoute><Order /></PrivateRoute>}
            />
            <Route
              path="/sales"
              element={<PrivateRoute><Sales /></PrivateRoute>}
            />
            <Route
              path="/sales/:id"
              element={<PrivateRoute><Sale /></PrivateRoute>}
            />
            <Route
              path="/profile"
              element={<PrivateRoute><Profile /></PrivateRoute>}
            />

            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </Suspense>
      </BrowserRouter>
    </AuthProvider></ConfigProvider>
  )
}
