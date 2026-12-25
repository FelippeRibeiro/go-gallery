package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func raizTeste(t *testing.T) string {
	t.Helper()
	raiz := t.TempDir()
	if err := os.Mkdir(filepath.Join(raiz, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for nome, conteudo := range map[string]string{
		"index.html":          "<!DOCTYPE html>APP",
		"favicon.svg":         "<svg/>",
		"assets/index-abc.js": "console.log(1)",
	} {
		if err := os.WriteFile(filepath.Join(raiz, filepath.FromSlash(nome)), []byte(conteudo), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return raiz
}

func TestSPA(t *testing.T) {
	h := spaHandler{root: raizTeste(t)}
	const imutavel = "public, max-age=31536000, immutable"
	casos := []struct {
		metodo, caminho string
		status          int
		cache, contem   string
	}{
		{"GET", "/", 200, "no-cache", "APP"},
		{"GET", "/index.html", 200, "no-cache", "APP"},
		{"GET", "/albums/42", 200, "no-cache", "APP"},
		{"GET", "/accept-invite?token=x", 200, "no-cache", "APP"},
		{"GET", "/favicon.svg", 200, "public, max-age=3600", "svg"},
		{"GET", "/assets/index-abc.js", 200, imutavel, "console"},
		{"GET", "/assets/index-antigo.js", 404, "no-store", ""},
		{"GET", "/assets/", 200, "no-cache", "APP"}, // nunca lista o diretório
		{"GET", "/../../etc/passwd", 200, "no-cache", "APP"},
		{"POST", "/albums/42", 405, "", ""},
	}
	for _, c := range casos {
		t.Run(c.metodo+" "+c.caminho, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(c.metodo, c.caminho, nil))
			if rec.Code != c.status || rec.Header().Get("Cache-Control") != c.cache {
				t.Errorf("status %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
			}
			if !strings.Contains(rec.Body.String(), c.contem) {
				t.Errorf("corpo %q não contém %q", rec.Body, c.contem)
			}
		})
	}
}

func TestRotaDeAPIInexistente(t *testing.T) {
	h := New()
	for _, alvo := range []string{"GET /api/nao-existe", "POST /api/nao-existe", "GET /ws/nao-existe"} {
		metodo, caminho, _ := strings.Cut(alvo, " ")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(metodo, caminho, nil))
		if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: status %d, tipo %q", alvo, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}
