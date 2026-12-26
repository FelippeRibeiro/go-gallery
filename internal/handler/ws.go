package handler

import (
	"errors"
	"net/http"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/ws"
)

// GET /ws/albums/{id}
func ServeAlbumWS(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		http.Error(w, "id inválido", http.StatusBadRequest)
		return
	}

	// Auth via cookie httpOnly — o navegador envia o cookie no handshake do WS
	// (mesma origem), então não é preciso passar o token na query string.
	c, err := r.Cookie(middleware.TokenCookieName)
	if err != nil || c.Value == "" {
		http.Error(w, "não autenticado", http.StatusUnauthorized)
		return
	}
	usuario, err := middleware.ValidarSessao(r.Context(), c.Value)
	if errors.Is(err, middleware.ErrSessaoInvalida) {
		http.Error(w, "sessão inválida ou expirada", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "serviço indisponível", http.StatusServiceUnavailable)
		return
	}

	queries := db.GetQueries()
	album, err := queries.ObterAlbumPorID(r.Context(), albumID)
	if err != nil {
		http.Error(w, "álbum não encontrado", http.StatusNotFound)
		return
	}

	// Mesmo critério de acesso do GetAlbum. Sem isso, qualquer usuário autenticado
	// poderia entrar na sala de um álbum privado alheio e receber os eventos.
	papel, err := papelNoAlbum(r.Context(), album, usuario.ID)
	if err != nil {
		http.Error(w, "erro ao verificar acesso", http.StatusInternalServerError)
		return
	}
	if papel == papelVisitante && !album.Publico {
		http.Error(w, "acesso negado", http.StatusForbidden)
		return
	}

	// Os eventos trazem a prévia de toda foto nova: em álbum liberado por rosto, o
	// cliente receberia fotos em que não aparece.
	if bloqueadoPorRosto(album, papel) {
		http.Error(w, "acesso negado", http.StatusForbidden)
		return
	}

	ws.GetHub().ServeWS(w, r, albumID, usuario.ID)
}
