package config

import (
	"strings"
	"testing"
)

// ambiente devolve um getenv a partir de um mapa.
func ambiente(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestProblemasDeProducao(t *testing.T) {
	seguro := map[string]string{
		"COOKIE_SECURE": "true",
		"JWT_SECRET":    "aleatorio-longo-e-unico",
		"S3_SECRET_KEY": "outra-chave-aleatoria",
		"DB_URL":        "postgres://postgres:senha-propria@db:5432/gallery",
	}
	casos := []struct {
		nome   string
		muda   map[string]string
		espera string // trecho esperado no problema; "" = nenhum problema
	}{
		{"produção segura", nil, ""},
		{"fora de produção ignora", map[string]string{"COOKIE_SECURE": "false", "JWT_SECRET": exemploJWTSecret}, ""},
		{"JWT de exemplo", map[string]string{"JWT_SECRET": exemploJWTSecret}, "JWT_SECRET"},
		{"JWT vazio", map[string]string{"JWT_SECRET": ""}, "JWT_SECRET"},
		{"S3 de exemplo", map[string]string{"S3_SECRET_KEY": exemploS3Secret}, "S3_SECRET_KEY"},
		{"senha de banco de exemplo não bloqueia", map[string]string{"DB_URL": "postgres://postgres:" + exemploDBSenha + "@db:5432/gallery"}, ""},
		{"webhook vazio em produção", map[string]string{"MP_ACCESS_TOKEN": "APP_USR-xxx", "MP_SANDBOX": "false"}, "MP_WEBHOOK_SECRET"},
		{"webhook vazio em sandbox não é problema", map[string]string{"MP_ACCESS_TOKEN": "APP_USR-xxx", "MP_SANDBOX": "true"}, ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			env := map[string]string{}
			for k, v := range seguro {
				env[k] = v
			}
			for k, v := range c.muda {
				env[k] = v
			}
			probs := ProblemasDeProducao(ambiente(env))
			if c.espera == "" {
				if len(probs) != 0 {
					t.Fatalf("esperava nenhum problema, veio %v", probs)
				}
				return
			}
			if !strings.Contains(strings.Join(probs, "\n"), c.espera) {
				t.Fatalf("esperava problema com %q, veio %v", c.espera, probs)
			}
		})
	}
}

func TestAvisosDeProducao(t *testing.T) {
	base := map[string]string{"COOKIE_SECURE": "true", "JWT_SECRET": "x", "S3_SECRET_KEY": "y"}

	base["DB_URL"] = "postgres://postgres:senha-propria@db:5432/gallery"
	if a := AvisosDeProducao(ambiente(base)); len(a) != 0 {
		t.Errorf("senha própria não deveria gerar aviso: %v", a)
	}

	base["DB_URL"] = "postgres://postgres:" + exemploDBSenha + "@db:5432/gallery"
	if a := AvisosDeProducao(ambiente(base)); len(a) == 0 {
		t.Error("senha de banco de exemplo deveria gerar aviso")
	}

	base["COOKIE_SECURE"] = "false"
	if a := AvisosDeProducao(ambiente(base)); len(a) != 0 {
		t.Errorf("fora de produção não deveria avisar: %v", a)
	}
}
