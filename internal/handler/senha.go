package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/email"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/ws"
	"golang.org/x/crypto/bcrypt"
)

const validadeRedefinicao = 30 * time.Minute

// novoTokenRedefinicao devolve o token enviado por e-mail e o hash gravado no banco.
func novoTokenRedefinicao() (token, hash string) {
	b := make([]byte, 32)
	rand.Read(b) //nolint:errcheck // nunca falha (Go 1.24+)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token)
}

func hashToken(token string) string {
	soma := sha256.Sum256([]byte(token))
	return hex.EncodeToString(soma[:])
}

// POST /api/auth/forgot-password
//
// A resposta é a mesma com ou sem conta. A busca e o envio acontecem em segundo
// plano, para que o tempo de resposta também não revele nada.
func ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	endereco, err := validarEmail(req.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !limiteEsqueciIP.permitir(middleware.IP(r)) || !limiteEsqueciEmail.permitir(endereco) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	if !email.Configurado() {
		writeError(w, http.StatusServiceUnavailable, "a recuperação de senha por e-mail não está disponível no momento")
		return
	}

	go enviarRedefinicao(endereco)

	writeJSON(w, http.StatusAccepted, map[string]string{
		"mensagem": "Se houver uma conta com este e-mail, enviaremos um link para criar uma nova senha.",
	})
}

func enviarRedefinicao(endereco string) {
	ctx, cancelar := context.WithTimeout(context.Background(), time.Minute)
	defer cancelar()
	queries := db.GetQueries()
	contas, err := queries.ListarUsuariosPorEmail(ctx, endereco)
	if err != nil {
		log.Printf("[WARN] redefinição de senha: falha ao buscar conta: %v", err)
		return
	}
	for _, u := range contas {
		token, hash := novoTokenRedefinicao()
		if err := queries.CriarTokenRedefinicao(ctx, u.ID, hash, validadeRedefinicao); err != nil {
			log.Printf("[WARN] redefinição de senha: falha ao gravar token do usuário %d: %v", u.ID, err)
			continue
		}
		// Sempre para o endereço gravado na conta, nunca para o digitado.
		if err := email.EnviarRedefinicaoSenha(u.Email, token); err != nil {
			log.Printf("[WARN] redefinição de senha: falha no envio para o usuário %d: %v", u.ID, err)
		}
	}
}

// POST /api/auth/reset-password
func ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
		Senha string `json:"senha"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	if !limiteRedefinir.permitir(middleware.IP(r)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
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
	userID, err := db.GetQueries().RedefinirSenhaComToken(r.Context(), hashToken(req.Token), string(hash))
	if errors.Is(err, db.ErrTokenInvalido) {
		writeError(w, http.StatusGone, "link inválido ou expirado — solicite um novo")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao redefinir senha")
		return
	}
	ws.GetHub().FecharUsuario(userID)
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/profile/password — troca a senha do usuário logado.
func ChangePassword(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)
	var req struct {
		SenhaAtual string `json:"senha_atual"`
		NovaSenha  string `json:"nova_senha"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	if err := validarSenha(req.NovaSenha); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	chave := strconv.FormatInt(userID, 10)
	if !limiteTrocaSenha.permitir(chave) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	queries := db.GetQueries()
	user, err := queries.ObterUsuarioPorID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar usuário")
		return
	}
	if _, ok := conferirSenha([]db.Usuario{user}, req.SenhaAtual); !ok {
		// 403 e não 401: o frontend trata 401 como sessão expirada.
		writeError(w, http.StatusForbidden, "senha atual incorreta")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NovaSenha), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao processar senha")
		return
	}
	if err := queries.AtualizarSenha(r.Context(), userID, string(hash)); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao alterar senha")
		return
	}
	limiteTrocaSenha.limpar(chave)
	ws.GetHub().FecharUsuario(userID)
	// A troca encerra todas as sessões; esta recebe um novo cookie e continua.
	user.SenhaHash.String = string(hash)
	if !iniciarSessao(w, user) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
