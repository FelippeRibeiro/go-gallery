// Comando trafego: proxy de laboratório que grava as requisições em um arquivo
// JSON por linha, para o agente fluxo-defesa analisar. SÓ para testes locais: o
// arquivo guarda parte do corpo das requisições. Senhas, tokens e cookies são
// omitidos.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"
)

const maxCorpo = 2048

var segredo = regexp.MustCompile(`(?i)("?(?:senha[a-z_]*|token|code|state)"?\s*[:=]\s*"?)[^"&\s,}]+`)

type registro struct {
	Hora    string `json:"hora"`
	Metodo  string `json:"metodo"`
	Caminho string `json:"caminho"`
	Query   string `json:"query,omitempty"`
	Origem  string `json:"origin,omitempty"`
	Tipo    string `json:"content_type,omitempty"`
	Agente  string `json:"user_agent,omitempty"`
	XFF     string `json:"x_forwarded_for,omitempty"`
	Sessao  bool   `json:"tem_sessao"`
	Corpo   string `json:"corpo,omitempty"`
	Bytes   int64  `json:"bytes"`
	Status  int    `json:"status"`
	Ms      int64  `json:"ms"`
}

type corpo struct {
	io.ReadCloser
	inicio bytes.Buffer
	total  int64
}

func (c *corpo) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	c.total += int64(n)
	if falta := maxCorpo - c.inicio.Len(); falta > 0 {
		c.inicio.Write(p[:min(n, falta)])
	}
	return n, err
}

type resposta struct {
	http.ResponseWriter
	status int
}

func (r *resposta) WriteHeader(s int) {
	if r.status == 0 {
		r.status = s
	}
	r.ResponseWriter.WriteHeader(s)
}

func (r *resposta) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "endereço de escuta")
	destino := flag.String("destino", "http://127.0.0.1:8091", "aplicação")
	saida := flag.String("saida", "trafego.jsonl", "arquivo gravado")
	flag.Parse()

	alvo, err := url.Parse(*destino)
	if err != nil {
		log.Fatal(err)
	}
	arquivo, err := os.OpenFile(*saida, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	var mu sync.Mutex
	grava := json.NewEncoder(arquivo)
	proxy := httputil.NewSingleHostReverseProxy(alvo)
	log.Printf("proxy em http://%s → %s, gravando em %s", *addr, alvo, *saida)
	srv := &http.Server{Addr: *addr, ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inicio := time.Now()
		c := &corpo{ReadCloser: r.Body}
		r.Body = c
		_, errCookie := r.Cookie("token")
		g := registro{Hora: inicio.Format("15:04:05.000"), Metodo: r.Method, Caminho: r.URL.EscapedPath(), Query: segredo.ReplaceAllString(r.URL.RawQuery, "$1***"),
			Origem: r.Header.Get("Origin"), Tipo: r.Header.Get("Content-Type"), Agente: r.UserAgent(), XFF: r.Header.Get("X-Forwarded-For"), Sessao: errCookie == nil}
		o := &resposta{ResponseWriter: w}
		proxy.ServeHTTP(o, r)
		g.Status, g.Ms, g.Bytes = o.status, time.Since(inicio).Milliseconds(), c.total
		if utf8.Valid(c.inicio.Bytes()) {
			g.Corpo = segredo.ReplaceAllString(c.inicio.String(), "$1***")
		}
		mu.Lock()
		defer mu.Unlock()
		_ = grava.Encode(g)
	})}
	log.Fatal(srv.ListenAndServe())
}
