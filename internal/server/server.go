package server

import (
	"net/http"

	"github.com/FelippeRibeiro/go-gallery/internal/handler"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
)

func New() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	// Auth — público
	mux.HandleFunc("POST /api/auth/register", handler.Register)
	mux.HandleFunc("POST /api/auth/login", handler.Login)
	mux.HandleFunc("POST /api/auth/invite", handler.GetInvite)
	mux.HandleFunc("POST /api/auth/accept-invite", handler.AcceptInvite)
	mux.HandleFunc("POST /api/auth/forgot-password", handler.ForgotPassword)
	mux.HandleFunc("POST /api/auth/reset-password", handler.ResetPassword)
	mux.HandleFunc("POST /api/auth/logout", handler.Logout)
	mux.HandleFunc("POST /api/auth/order-access", handler.OrderAccess)
	mux.HandleFunc("POST /api/auth/order-lookup", handler.OrderLookup)

	// Usuário autenticado (decodificado do cookie JWT)
	mux.HandleFunc("GET /api/me", middleware.AuthPedido(handler.Me))

	// Álbuns públicos — sem autenticação
	mux.HandleFunc("GET /api/public/albums", handler.ListPublicAlbums)
	mux.HandleFunc("GET /api/public/albums/{id}", handler.GetPublicAlbum)

	// Fotógrafos públicos
	mux.HandleFunc("GET /api/public/photographers", handler.ListPublicPhotographers)
	mux.HandleFunc("GET /api/public/photographers/{id}", handler.GetPublicPhotographer)

	// Perfil do fotógrafo autenticado
	mux.HandleFunc("GET /api/profile", middleware.RequireAuth(handler.GetProfile))
	mux.HandleFunc("PATCH /api/profile", middleware.RequireAuth(handler.UpdateProfile))
	mux.HandleFunc("POST /api/profile/photo", middleware.RequireAuth(handler.UploadProfilePhoto))
	mux.HandleFunc("POST /api/profile/password", middleware.RequireAuth(handler.ChangePassword))

	// Álbuns — protegidos
	mux.HandleFunc("GET /api/albums", middleware.RequireAuth(handler.ListAlbums))
	mux.HandleFunc("POST /api/albums", middleware.RequireAuth(handler.CreateAlbum))
	mux.HandleFunc("GET /api/albums/{id}", middleware.RequireAuth(handler.GetAlbum))
	mux.HandleFunc("PATCH /api/albums/{id}", middleware.RequireAuth(handler.UpdateAlbum))
	mux.HandleFunc("DELETE /api/albums/{id}", middleware.RequireAuth(handler.DeleteAlbum))
	mux.HandleFunc("PATCH /api/albums/{id}/visibility", middleware.RequireAuth(handler.UpdateVisibility))
	mux.HandleFunc("POST /api/albums/{id}/cover", middleware.RequireAuth(handler.UploadCover))

	// Fotos
	mux.HandleFunc("POST /api/albums/{id}/photos", middleware.RequireAuth(handler.UploadPhoto))
	mux.HandleFunc("DELETE /api/albums/{id}/photos/{photoId}", middleware.RequireAuth(handler.DeletePhoto))
	mux.HandleFunc("GET /api/albums/{id}/photos", middleware.RequireAuth(handler.ListPhotos))
	mux.HandleFunc("PUT /api/albums/{id}/photos/reorder", middleware.RequireAuth(handler.ReorderPhotos))

	// Convites de clientes
	mux.HandleFunc("POST /api/albums/{id}/invite", middleware.RequireAuth(handler.InviteClient))
	mux.HandleFunc("GET /api/albums/{id}/invites", middleware.RequireAuth(handler.ListInvites))
	mux.HandleFunc("DELETE /api/albums/{id}/invites/{inviteId}", middleware.RequireAuth(handler.RevokeInvite))
	mux.HandleFunc("POST /api/albums/{id}/invites/{inviteId}/resend", middleware.RequireAuth(handler.ResendInvite))

	// Fotógrafos colaboradores
	mux.HandleFunc("POST /api/albums/{id}/invite-photographer", middleware.RequireAuth(handler.InvitePhotographer))
	mux.HandleFunc("DELETE /api/albums/{id}/photographers/{faId}", middleware.RequireAuth(handler.RemovePhotographer))

	// Clientes convidados
	mux.HandleFunc("DELETE /api/albums/{id}/clients/{clientId}", middleware.RequireAuth(handler.RemoveClient))

	// Pedidos
	mux.HandleFunc("POST /api/albums/{id}/orders", middleware.OptionalAuth(handler.CreateOrder))
	mux.HandleFunc("GET /api/orders", middleware.AuthPedido(handler.ListMyOrders))
	mux.HandleFunc("GET /api/orders/{id}", middleware.AuthPedido(handler.GetOrder))
	mux.HandleFunc("POST /api/orders/{id}/checkout", middleware.AuthPedido(handler.CreateCheckout))
	mux.HandleFunc("POST /api/orders/{id}/pix", middleware.AuthPedido(handler.CreatePix))
	mux.HandleFunc("GET /api/orders/{id}/downloads", middleware.AuthPedido(handler.GetDownloadLinks))
	mux.HandleFunc("GET /api/orders/{id}/download", middleware.AuthPedido(handler.DownloadOrderZip))
	mux.HandleFunc("GET /api/orders/{id}/download/{fotoId}", middleware.AuthPedido(handler.DownloadOrderPhoto))

	// Vendas — visão do fotógrafo sobre os pedidos dos seus álbuns
	mux.HandleFunc("GET /api/sales", middleware.RequireAuth(handler.ListSales))
	mux.HandleFunc("GET /api/sales/export", middleware.RequireAuth(handler.ExportSales))
	mux.HandleFunc("GET /api/sales/{id}", middleware.RequireAuth(handler.GetSale))

	// Configuração pública da plataforma
	mux.HandleFunc("GET /api/config", handler.GetConfig)
	mux.HandleFunc("GET /api/config/legal", handler.GetLegal)

	// Plano do fotógrafo e conta que recebe as vendas
	mux.HandleFunc("GET /api/plan", middleware.RequireAuth(handler.GetPlan))
	mux.HandleFunc("POST /api/plan/subscribe", middleware.RequireAuth(handler.Subscribe))
	mux.HandleFunc("POST /api/plan/cancel", middleware.RequireAuth(handler.CancelSubscription))
	mux.HandleFunc("POST /api/mp/connect", middleware.RequireAuth(handler.ConnectMP))
	mux.HandleFunc("DELETE /api/mp/connect", middleware.RequireAuth(handler.DisconnectMP))
	mux.HandleFunc("GET /api/mp/callback", handler.CallbackMP)

	// Painel do administrador
	mux.HandleFunc("GET /api/admin/summary", handler.SomenteAdmin(handler.AdminSummary))
	mux.HandleFunc("GET /api/admin/config", handler.SomenteAdmin(handler.AdminGetConfig))
	mux.HandleFunc("PATCH /api/admin/config", handler.SomenteAdmin(handler.AdminUpdateConfig))
	mux.HandleFunc("POST /api/admin/logo", handler.SomenteAdmin(handler.AdminUploadLogo))
	mux.HandleFunc("DELETE /api/admin/logo", handler.SomenteAdmin(handler.AdminDeleteLogo))
	mux.HandleFunc("GET /api/admin/users", handler.SomenteAdmin(handler.AdminListUsers))
	mux.HandleFunc("PATCH /api/admin/users/{id}", handler.SomenteAdmin(handler.AdminUpdateUser))
	mux.HandleFunc("GET /api/admin/orders", handler.SomenteAdmin(handler.AdminListOrders))
	mux.HandleFunc("GET /api/admin/audit", handler.SomenteAdmin(handler.AdminAudit))

	// Webhook do Mercado Pago — público (sem autenticação)
	mux.HandleFunc("POST /api/webhooks/mercadopago", handler.MercadoPagoWebhook)

	// Busca por rosto
	mux.HandleFunc("POST /api/faces/search", middleware.OptionalAuth(handler.SearchFaces))
	mux.HandleFunc("POST /api/albums/{id}/faces/unlock", middleware.OptionalAuth(handler.UnlockAlbumFaces))

	// WebSocket
	mux.HandleFunc("GET /ws/albums/{id}", handler.ServeAlbumWS)

	// Rotas de API desconhecidas: 404 em vez do HTML da SPA
	mux.HandleFunc("/api/", rotaInexistente)
	mux.HandleFunc("/ws/", rotaInexistente)

	// Frontend SPA — serve arquivos buildados; fallback para index.html
	mux.Handle("/", spaHandler{root: "public"})

	// O log fica por fora para ver o status final; o gzip, por dentro, junto às rotas.
	return middleware.LogERecuperacao(
		middleware.Cabecalhos(s3client.PublicEndpoint(),
			middleware.CORS(middleware.MesmaOrigem(middleware.Gzip(mux)))))
}
