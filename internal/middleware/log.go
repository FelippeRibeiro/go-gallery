package middleware

import (
	"bufio"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

// respostaObservada guarda o status enviado, sem perder Flush e Hijack.
type respostaObservada struct {
	http.ResponseWriter
	status    int
	sequestro bool
}

func (o *respostaObservada) WriteHeader(status int) {
	if o.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		o.status = status
	}
	o.ResponseWriter.WriteHeader(status)
}

func (o *respostaObservada) Write(p []byte) (int, error) {
	if o.status == 0 {
		o.status = http.StatusOK
	}
	return o.ResponseWriter.Write(p)
}

func (o *respostaObservada) Flush() {
	if o.status == 0 {
		o.status = http.StatusOK
	}
	_ = http.NewResponseController(o.ResponseWriter).Flush()
}

func (o *respostaObservada) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(o.ResponseWriter).Hijack()
	if err == nil {
		o.sequestro = true
		o.status = http.StatusSwitchingProtocols
	}
	return conn, rw, err
}

func (o *respostaObservada) Unwrap() http.ResponseWriter { return o.ResponseWriter }

// LogERecuperacao registra as requisições de API e todos os erros, e transforma
// pânico de handler em resposta 500 em vez de derrubar a conexão.
func LogERecuperacao(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inicio := time.Now()
		o := &respostaObservada{ResponseWriter: w}

		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p) // aborto intencional: o net/http trata em silêncio
				}
				log.Printf("[PANIC] %s %s: %v\n%s", r.Method, caminhoSeguro(r), p, debug.Stack())
				if o.status != 0 || o.sequestro {
					// A resposta já começou: abortar evita que o cliente a tome por completa.
					panic(http.ErrAbortHandler)
				}
				h := o.Header()
				for _, nome := range []string{"Content-Length", "Content-Encoding", "Content-Disposition"} {
					h.Del(nome)
				}
				h.Set("Content-Type", "application/json")
				h.Set("Cache-Control", "no-store")
				o.WriteHeader(http.StatusInternalServerError)
				_, _ = o.Write([]byte(`{"error":"erro interno"}`))
			}
			registrar(r, o.status, time.Since(inicio))
		}()

		next.ServeHTTP(o, r)
	})
}

func registrar(r *http.Request, status int, duracao time.Duration) {
	if status == 0 {
		status = http.StatusOK
	}
	dinamica := strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/")
	if !dinamica && status < 400 {
		return // assets e health check só poluiriam o log
	}
	log.Printf("%s %s %d %s %s", r.Method, caminhoSeguro(r), status, duracao.Round(100*time.Microsecond), IP(r))
}

// caminhoSeguro devolve o caminho sem a query string e, em rotas que recebem um
// token no próprio caminho, apenas o padrão da rota. EscapedPath impede que
// quebras de linha na URL forjem entradas no log.
func caminhoSeguro(r *http.Request) string {
	if strings.Contains(strings.ToLower(r.Pattern), "token}") {
		_, rota, _ := strings.Cut(r.Pattern, " ")
		return rota
	}
	return r.URL.EscapedPath()
}
