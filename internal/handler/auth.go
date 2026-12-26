package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	"golang.org/x/crypto/bcrypt"
)

const (
	minSenhaLen   = 6
	msgSenhaCurta = "a senha deve ter pelo menos 6 caracteres"
)

type userDTO struct {
	ID    int64  `json:"id"`
	Nome  string `json:"nome"`
	Email string `json:"email"`
	Tipo  string `json:"tipo"`
}

func toUserDTO(u db.Usuario) userDTO {
	return userDTO{
		ID:    u.ID,
		Nome:  u.Nome,
		Email: u.Email,
		Tipo:  fmt.Sprintf("%v", u.Tipo),
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// hashFicticio é comparado quando a conta não existe, para que o tempo de
// resposta não revele quais e-mails têm cadastro.
var hashFicticio = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("conta inexistente"), bcrypt.DefaultCost)
	return h
})

// conferirSenha devolve a conta cuja senha confere. Há mais de uma candidata
// apenas quando contas antigas diferem só pela caixa das letras do e-mail.
func conferirSenha(contas []db.Usuario, senha string) (db.Usuario, bool) {
	comparou := false
	for _, u := range contas {
		if !u.SenhaHash.Valid {
			continue
		}
		comparou = true
		if bcrypt.CompareHashAndPassword([]byte(u.SenhaHash.String), []byte(senha)) == nil {
			return u, true
		}
	}
	if !comparou {
		_ = bcrypt.CompareHashAndPassword(hashFicticio(), []byte(senha))
	}
	return db.Usuario{}, false
}

// iniciarSessao grava o cookie de autenticação. Em caso de erro já responde ao
// cliente e devolve false.
func iniciarSessao(w http.ResponseWriter, u db.Usuario) bool {
	token, err := middleware.GenerateToken(u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao gerar token")
		return false
	}
	middleware.SetTokenCookie(w, token)
	return true
}

// iniciarSessaoPedido abre uma sessão limitada a um único pedido (compra sem
// conta, link mágico e consulta): dá acesso só àquele pedido, não à conta toda.
func iniciarSessaoPedido(w http.ResponseWriter, u db.Usuario, pedidoID int64) bool {
	token, err := middleware.GenerateTokenPedido(u, pedidoID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao gerar token")
		return false
	}
	middleware.SetTokenCookie(w, token)
	return true
}

// usuarioDaSessao devolve o ID do usuário do cookie, ou 0 se não houver sessão
// válida. Serve para rotas públicas em que estar logado é opcional.
func usuarioDaSessao(r *http.Request) int64 {
	c, err := r.Cookie(middleware.TokenCookieName)
	if err != nil {
		return 0
	}
	u, escopo, err := middleware.ValidarSessao(r.Context(), c.Value)
	// Sessão limitada a um pedido não vale como identidade plena (não loga, não
	// aceita convite, não edita conta): para esses fins é como não ter sessão.
	if err != nil || escopo != 0 {
		return 0
	}
	return u.ID
}

// POST /api/auth/register
func Register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Nome   string `json:"nome"`
		Email  string `json:"email"`
		Senha  string `json:"senha"`
		Tipo   string `json:"tipo"`
		Codigo string `json:"codigo"` // só na promoção de conta-sombra (compra sem conta)
	}
	if !lerJSON(w, r, &req) {
		return
	}
	nome, err := validarTexto("nome", req.Nome, maxNomeLen, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	email, err := validarEmail(req.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validarSenha(req.Senha); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Sem o campo, mantém o comportamento original da API (fotógrafo). O tipo
	// admin nunca pode ser escolhido no cadastro.
	cfg := plataforma.Atual(r.Context())
	if req.Tipo == "" {
		req.Tipo = "fotografo"
		if !cfg.SaaS() {
			req.Tipo = "cliente"
		}
	}
	if req.Tipo != "fotografo" && req.Tipo != "cliente" {
		writeError(w, http.StatusBadRequest, "tipo de conta inválido")
		return
	}
	if (req.Tipo == "fotografo" && !(cfg.SaaS() && cfg.CadastroFotografos)) || (req.Tipo == "cliente" && !cfg.CadastroClientes) {
		writeError(w, http.StatusForbidden, "o cadastro está fechado no momento")
		return
	}
	if !limiteCadastro.permitir(middleware.IP(r)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}

	queries := db.GetQueries()
	existe, err := queries.ExisteEmail(r.Context(), email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao criar conta")
		return
	}
	if existe {
		// Conta-sombra (comprou sem conta): em vez de recusar, promove-a a conta
		// normal definindo nome e senha, preservando os pedidos já feitos.
		alvo, errBusca := queries.ObterUsuarioPorEmail(r.Context(), email)
		promovivel := errBusca == nil && !alvo.SenhaHash.Valid && alvo.Tipo == "cliente" && req.Tipo == "cliente"
		if !promovivel {
			writeError(w, http.StatusConflict, "email já cadastrado")
			return
		}
		// Prova de posse do e-mail: o código de um pedido que este e-mail comprou
		// (enviado ao e-mail na compra). Sem isso, qualquer um tomaria a conta.
		codigo := normalizarCodigo(req.Codigo)
		if codigo == "" {
			writeError(w, http.StatusConflict, "este e-mail já comprou sem conta — informe o código de um pedido recebido por e-mail para criar a conta")
			return
		}
		ped, errCod := queries.ObterPedidoPorEmailCodigo(r.Context(), db.ObterPedidoPorEmailCodigoParams{
			Column1: email,
			Codigo:  sql.NullString{String: codigo, Valid: true},
		})
		if errCod != nil && !errors.Is(errCod, sql.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "erro ao criar conta")
			return
		}
		if errors.Is(errCod, sql.ErrNoRows) || ped.IDCliente != alvo.ID {
			writeError(w, http.StatusConflict, "código do pedido inválido para este e-mail")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Senha), bcrypt.DefaultCost)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "erro ao processar senha")
			return
		}
		user, err := queries.PromoverContaSombra(r.Context(), db.PromoverContaSombraParams{
			ID:        alvo.ID,
			Nome:      nome,
			SenhaHash: sql.NullString{String: string(hash), Valid: true},
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "erro ao criar conta")
			return
		}
		if !iniciarSessao(w, user) {
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"user": toUserDTO(user)})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Senha), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao processar senha")
		return
	}
	senhaHash := sql.NullString{String: string(hash), Valid: true}

	var user db.Usuario
	if req.Tipo == "cliente" {
		user, err = queries.CriarCliente(r.Context(), db.CriarClienteParams{Nome: nome, Email: email, SenhaHash: senhaHash})
	} else {
		user, err = queries.CriarFotografo(r.Context(), db.CriarFotografoParams{Nome: nome, Email: email, SenhaHash: senhaHash})
	}
	if db.ViolouUnicidade(err) {
		writeError(w, http.StatusConflict, "email já cadastrado")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao criar conta")
		return
	}

	if !iniciarSessao(w, user) {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": toUserDTO(user)})
}

// POST /api/auth/login
func Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Senha string `json:"senha"`
	}
	if !lerJSON(w, r, &req) {
		return
	}

	// Proteção contra força bruta: limita tentativas por IP+email; um login
	// correto zera o contador.
	limiterKey := middleware.IP(r) + "|" + normalizarEmail(req.Email)
	if !middleware.LoginAllowed(limiterKey) {
		writeError(w, http.StatusTooManyRequests, "muitas tentativas de login — tente novamente em alguns minutos")
		return
	}

	contas, err := db.GetQueries().ListarUsuariosPorEmail(r.Context(), req.Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao entrar")
		return
	}
	user, ok := conferirSenha(contas, req.Senha)
	if !ok {
		writeError(w, http.StatusUnauthorized, "credenciais inválidas")
		return
	}
	middleware.LoginSucceeded(limiterKey)

	if !iniciarSessao(w, user) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": toUserDTO(user)})
}

// conviteValido carrega um convite que ainda pode ser aceito e o seu álbum. Em
// caso de erro já responde ao cliente e devolve false.
func conviteValido(w http.ResponseWriter, r *http.Request, token string) (db.Convite, db.Albun, bool) {
	queries := db.GetQueries()
	convite, err := queries.ObterConvitePorToken(r.Context(), token)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "convite não encontrado")
		return db.Convite{}, db.Albun{}, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar convite")
		return db.Convite{}, db.Albun{}, false
	}
	if convite.UsedAt.Valid {
		writeError(w, http.StatusGone, "convite já utilizado")
		return db.Convite{}, db.Albun{}, false
	}
	if time.Now().After(convite.ExpiresAt) {
		writeError(w, http.StatusGone, "convite expirado")
		return db.Convite{}, db.Albun{}, false
	}
	album, err := queries.ObterAlbumPorID(r.Context(), convite.IDAlbum)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusGone, "este álbum não está mais disponível")
		return db.Convite{}, db.Albun{}, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar convite")
		return db.Convite{}, db.Albun{}, false
	}
	return convite, album, true
}

func contaDaSessao(contas []db.Usuario, sessao int64) (db.Usuario, bool) {
	for _, u := range contas {
		if u.ID == sessao {
			return u, true
		}
	}
	return db.Usuario{}, false
}

// contaSombra devolve a conta-sombra (cliente que comprou sem conta, sem senha
// definida) da lista, se houver.
func contaSombra(contas []db.Usuario) (db.Usuario, bool) {
	for _, u := range contas {
		if u.Tipo == "cliente" && !u.SenhaHash.Valid {
			return u, true
		}
	}
	return db.Usuario{}, false
}

// POST /api/auth/invite — dados que a página de aceite precisa. Só responde a
// quem tem um token válido, então não serve para descobrir quem tem conta. O
// token vai no corpo para não aparecer em logs de acesso.
func GetInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	if !limiteConsultaConv.permitir(middleware.IP(r)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	convite, album, ok := conviteValido(w, r, req.Token)
	if !ok {
		return
	}
	contas, err := db.GetQueries().ListarUsuariosPorEmail(r.Context(), convite.Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar convite")
		return
	}
	_, logado := contaDaSessao(contas, usuarioDaSessao(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"email":           convite.Email,
		"album_titulo":    album.Titulo,
		"conta_existente": len(contas) > 0,
		"ja_autenticado":  logado,
	})
}

// POST /api/auth/accept-invite
//
// O token prova apenas que alguém recebeu o convite, e o fotógrafo que o criou
// também pode conhecê-lo. Por isso, se o e-mail já tem conta, é preciso estar
// logado nela ou informar a senha dela; o token sozinho nunca abre sessão.
func AcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
		Nome  string `json:"nome"`
		Senha string `json:"senha"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token é obrigatório")
		return
	}
	if !limiteAceiteIP.permitir(middleware.IP(r)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	convite, _, ok := conviteValido(w, r, req.Token)
	if !ok {
		return
	}

	queries := db.GetQueries()
	contas, err := queries.ListarUsuariosPorEmail(r.Context(), convite.Email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro interno")
		return
	}

	var user db.Usuario
	if len(contas) > 0 {
		user, ok = contaDaSessao(contas, usuarioDaSessao(r))
		if !ok {
			// Conta-sombra (comprou sem conta, sem senha): o token do convite NÃO
			// serve para defini-la, pois o próprio fotógrafo que criou o convite o
			// conhece — promover por aqui deixaria ele sequestrar as compras. A pessoa
			// precisa criar a conta antes (em /register, com o código de um pedido, que
			// o fotógrafo não conhece) e então aceitar o convite.
			if _, ehSombra := contaSombra(contas); ehSombra {
				writeError(w, http.StatusConflict, "este e-mail já tem compras sem conta — crie sua conta em /register com o código de um pedido e depois aceite o convite")
				return
			}
			// Limite por e-mail, e não por convite: revogar e recriar o convite
			// não pode render novas tentativas contra a mesma conta.
			chave := normalizarEmail(convite.Email)
			if !limiteAceiteConvite.permitir(chave) {
				writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
				return
			}
			// 403 e não 401: o frontend trata 401 como sessão expirada.
			if user, ok = conferirSenha(contas, req.Senha); !ok {
				writeError(w, http.StatusForbidden, "este e-mail já tem conta — informe a senha correta dela para aceitar o convite")
				return
			}
			limiteAceiteConvite.limpar(chave)
		}
	} else {
		nome, err := validarTexto("nome", req.Nome, maxNomeLen, true)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := validarSenha(req.Senha); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Senha), bcrypt.DefaultCost)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "erro ao processar senha")
			return
		}
		user = db.Usuario{
			Nome:      nome,
			Email:     normalizarEmail(convite.Email),
			SenhaHash: sql.NullString{String: string(hash), Valid: true},
		}
	}

	user, err = queries.AceitarConvite(r.Context(), convite.ID, user)
	switch {
	case errors.Is(err, db.ErrConviteIndisponivel):
		writeError(w, http.StatusGone, "este convite não está mais disponível")
		return
	case db.ViolouUnicidade(err):
		writeError(w, http.StatusConflict, "não foi possível criar a conta com este e-mail")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "erro ao aceitar convite")
		return
	}

	if !iniciarSessao(w, user) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":     toUserDTO(user),
		"album_id": convite.IDAlbum,
	})
}

// GET /api/me — retorna o usuário autenticado (decodificado do cookie JWT).
// Fonte da verdade do frontend para restaurar a sessão.
func Me(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)
	user, err := db.GetQueries().ObterUsuarioPorID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "usuário não encontrado")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": toUserDTO(user)})
}

// POST /api/auth/logout — limpa o cookie de autenticação.
func Logout(w http.ResponseWriter, r *http.Request) {
	middleware.ClearTokenCookie(w)
	w.WriteHeader(http.StatusNoContent)
}
