// Package config confere, no boot, se a configuração de produção é segura.
package config

import "strings"

// Valores de exemplo versionados no repositório (.env.example / docker-compose).
// Em produção não podem continuar em uso: estão públicos no git.
const (
	exemploJWTSecret = "change-me-in-production"
	exemploS3Secret  = "xGGXvbprQad++HqXR3pGYhPddsF+pOr0wQep06TghnU="
	exemploDBSenha   = "go-gallery"
)

func ehProducao(getenv func(string) string) bool {
	v := strings.ToLower(getenv("COOKIE_SECURE"))
	return v == "true" || v == "1"
}

func ehSandbox(getenv func(string) string) bool {
	v := strings.ToLower(getenv("MP_SANDBOX"))
	return v == "true" || v == "1" || strings.HasPrefix(getenv("MP_ACCESS_TOKEN"), "TEST-")
}

// ProblemasDeProducao lista as configurações inseguras quando o ambiente é de
// produção (COOKIE_SECURE=true). Fora de produção devolve nada, para não atrapalhar
// o desenvolvimento e os testes. getenv é injetável para teste.
func ProblemasDeProducao(getenv func(string) string) []string {
	if !ehProducao(getenv) {
		return nil
	}
	var p []string

	switch getenv("JWT_SECRET") {
	case "":
		p = append(p, "JWT_SECRET está vazio — qualquer um poderia forjar sessões")
	case exemploJWTSecret:
		p = append(p, "JWT_SECRET ainda é o valor de exemplo do repositório — gere um aleatório")
	}

	switch getenv("S3_SECRET_KEY") {
	case "":
		p = append(p, "S3_SECRET_KEY está vazio")
	case exemploS3Secret:
		p = append(p, "S3_SECRET_KEY ainda é o valor de exemplo do repositório — gere um aleatório")
	}

	// Pagamentos ligados e em produção exigem a assinatura do webhook: sem ela,
	// uma confirmação de pagamento poderia ser forjada.
	if getenv("MP_ACCESS_TOKEN") != "" && !ehSandbox(getenv) && getenv("MP_WEBHOOK_SECRET") == "" {
		p = append(p, "MP_WEBHOOK_SECRET está vazio com pagamentos em produção — a assinatura do webhook não seria conferida")
	}

	return p
}

// AvisosDeProducao lista configurações que convém revisar em produção, mas que
// não impedem o servidor de subir — porque o risco depende de o serviço estar
// acessível, não da aplicação em si. A senha do banco só é explorável com acesso
// de rede ao Postgres, que deve ficar fechado ao público.
func AvisosDeProducao(getenv func(string) string) []string {
	if !ehProducao(getenv) {
		return nil
	}
	var a []string
	if dbURL := getenv("DB_URL"); strings.Contains(dbURL, ":"+exemploDBSenha+"@") {
		a = append(a, "a senha do banco em DB_URL ainda é a de exemplo — troque-a e mantenha o Postgres fechado ao público")
	}
	return a
}
