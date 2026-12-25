package middleware

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func capturarLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func TestPanicoViraErro500(t *testing.T) {
	saida := capturarLog(t)
	h := LogERecuperacao(Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("falhou") })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/x", nil))
	if rec.Code != 500 || rec.Body.String() != `{"error":"erro interno"}` {
		t.Errorf("status %d, corpo %q", rec.Code, rec.Body)
	}
	if !strings.Contains(saida.String(), "falhou") {
		t.Error("pânico não foi registrado")
	}
}

func TestPanicoAposInicioAbortaResposta(t *testing.T) {
	capturarLog(t)
	srv := httptest.NewServer(LogERecuperacao(Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, corpoGrande)
		w.(http.Flusher).Flush()
		panic("no meio")
	}))))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Error("a resposta interrompida chegou como completa")
	}
}

func TestLogNaoVazaTokens(t *testing.T) {
	saida := capturarLog(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/convites/{token}", func(w http.ResponseWriter, r *http.Request) {})
	h := LogERecuperacao(Cabecalhos("http://s3.test", CORS(Gzip(mux))))
	for _, url := range []string{"/api/convites/segredo1", "/api/y?token=segredo2", "/accept-invite?token=segredo3"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", url, nil))
	}
	if strings.Contains(saida.String(), "segredo") {
		t.Errorf("token no log:\n%s", saida)
	}
	if !strings.Contains(saida.String(), "/api/convites/{token} 200") {
		t.Errorf("requisição não registrada:\n%s", saida)
	}
}

func TestCabecalhosAPISemCache(t *testing.T) {
	h := Cabecalhos("http://s3.test", http.NotFoundHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/me", nil))
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "http://s3.test") {
		t.Errorf("cabeçalhos de segurança: %v", rec.Header())
	}
}
