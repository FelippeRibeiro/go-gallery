package handler_test

// PROVA DE CONCEITO (achado: logout não invalida o JWT no servidor).
// Colocar em internal/handler/logout_sessao_test.go para rodar com `go test ./internal/handler/`.
// FALHA contra o código atual: após POST /api/auth/logout, o token ainda é aceito.
// Deve PASSAR depois de uma correção que revogue a sessão no logout
// (p.ex. versão de token por usuário no claim e conferência em ValidarSessao).

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLogoutInvalidaOTokenNoServidor(t *testing.T) {
	exigirBanco(t)
	cliente := cadastrar(t, "cliente")

	// O cliente está logado: /api/me responde 200.
	cliente.esperar(200, "GET", "/api/me", nil)

	// Simula um token já capturado/retido fora do cookie (ex.: outra aba, cópia
	// do token, cliente de API). O valor do cookie é o JWT.
	tokenCapturado := cliente.cookie.Value

	// Logout no servidor.
	cliente.esperar(204, "POST", "/api/auth/logout", nil)

	// Reusa o token capturado via header Authorization (independe do cookie limpo).
	r := httptest.NewRequest("GET", "/api/me", nil)
	r.Header.Set("Authorization", "Bearer "+tokenCapturado)
	r.RemoteAddr = cliente.ip
	w := httptest.NewRecorder()
	cliente.api.ServeHTTP(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("token reutilizado após logout: status %d, esperado 401 (o logout deveria encerrar a sessão no servidor)", w.Code)
	}
}
