package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
)

// normalizarCodigo deixa o código em maiúsculas e sem espaços, para casar com o
// que foi gerado em gerarCodigo.
func normalizarCodigo(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

// Reacesso sem login a pedidos de compra sem conta: o link mágico (token) e a
// consulta (e-mail + código) apenas provam a identidade e reabrem a sessão da
// conta-sombra. A partir daí vale o fluxo normal de cliente.

// limiteAcessoPedido trava tentativas por IP (anti brute force do código).
var limiteAcessoPedido = novoLimitador(15, 10*time.Minute)

// abrirSessaoPedido abre a sessão da conta-sombra dona do pedido e devolve o id.
func abrirSessaoPedido(w http.ResponseWriter, r *http.Request, pedido db.Pedido) {
	usuario, err := db.GetQueries().ObterUsuarioPorID(r.Context(), pedido.IDCliente)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao abrir o pedido")
		return
	}
	// Sessão limitada a este pedido: o link e o código provam a posse só dele.
	if !iniciarSessaoPedido(w, usuario, pedido.ID) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pedido_id": pedido.ID})
}

// POST /api/auth/order-access — link mágico.
func OrderAccess(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token obrigatório")
		return
	}
	if !limiteAcessoPedido.permitir(middleware.IP(r)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	pedido, err := db.GetQueries().ObterPedidoPorToken(r.Context(), sql.NullString{String: req.Token, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "link inválido ou expirado")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao abrir o pedido")
		return
	}
	abrirSessaoPedido(w, r, pedido)
}

// POST /api/auth/order-lookup — consulta por e-mail + código.
func OrderLookup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email  string `json:"email"`
		Codigo string `json:"codigo"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	email, err := validarEmail(req.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, "informe um e-mail válido")
		return
	}
	codigo := normalizarCodigo(req.Codigo)
	if codigo == "" {
		writeError(w, http.StatusBadRequest, "informe o código do pedido")
		return
	}
	if !limiteAcessoPedido.permitir(middleware.IP(r)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	pedido, err := db.GetQueries().ObterPedidoPorEmailCodigo(r.Context(), db.ObterPedidoPorEmailCodigoParams{
		Column1: email,
		Codigo:  sql.NullString{String: codigo, Valid: true},
	})
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "não encontramos um pedido com esse e-mail e código")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao abrir o pedido")
		return
	}
	abrirSessaoPedido(w, r, pedido)
}
