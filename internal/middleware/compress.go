package middleware

import (
	"bufio"
	"compress/gzip"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// gzipTamanhoMinimo: abaixo disso o cabeçalho do gzip custa mais do que economiza.
const gzipTamanhoMinimo = 1024

var gzipPool = sync.Pool{New: func() any {
	gz, _ := gzip.NewWriterLevel(nil, 5)
	return gz
}}

// Gzip comprime respostas de texto (JSON, HTML, JS, CSS, SVG). Ficam de fora:
// handshake de WebSocket, requisições Range, respostas parciais, conteúdo já
// codificado e tipos que não se beneficiam (imagens, zip).
func Gzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "" {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{
			ResponseWriter: w,
			aceita: r.Method != http.MethodHead && r.Header.Get("Range") == "" &&
				aceitaGzip(r.Header.Get("Accept-Encoding")),
		}
		next.ServeHTTP(gw, r)
		// Sem defer de propósito: em caso de pânico a resposta parcial não deve
		// ser finalizada como se estivesse completa.
		gw.finalizar()
	})
}

// aceitaGzip interpreta o Accept-Encoding, respeitando "gzip;q=0".
func aceitaGzip(header string) bool {
	coringa := false
	for _, item := range strings.Split(header, ",") {
		nome, params, _ := strings.Cut(item, ";")
		nome = strings.ToLower(strings.TrimSpace(nome))
		if nome != "gzip" && nome != "*" {
			continue
		}
		aceita := true
		if q, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q="); ok {
			v, err := strconv.ParseFloat(q, 64)
			aceita = err == nil && v > 0
		}
		if nome == "gzip" {
			return aceita
		}
		coringa = aceita
	}
	return coringa
}

func tipoComprimivel(contentType string) bool {
	tipo, _, _ := strings.Cut(contentType, ";")
	tipo = strings.ToLower(strings.TrimSpace(tipo))
	switch tipo {
	case "application/json", "application/javascript", "application/manifest+json", "image/svg+xml":
		return true
	case "text/event-stream":
		return false
	}
	return strings.HasPrefix(tipo, "text/")
}

// gzipWriter adia o envio do cabeçalho até saber o tipo e o tamanho da resposta.
type gzipWriter struct {
	http.ResponseWriter
	aceita   bool
	status   int    // status pedido pelo handler (0 = ainda não informado)
	buf      []byte // início do corpo, enquanto não se decide
	decidido bool
	gz       *gzip.Writer
}

func (g *gzipWriter) WriteHeader(status int) {
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		g.ResponseWriter.WriteHeader(status) // respostas informativas não encerram o cabeçalho
		return
	}
	if g.status == 0 {
		g.status = status
	}
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if g.status == 0 {
		g.status = http.StatusOK
	}
	if !g.decidido {
		if g.Header().Get("Content-Type") == "" && g.Header().Get("Content-Encoding") == "" {
			// Mesma detecção do net/http, mas sobre o conteúdo ainda não comprimido.
			g.Header().Set("Content-Type", http.DetectContentType(append(g.buf[:len(g.buf):len(g.buf)], p[:min(len(p), 512)]...)))
		}
		if g.podeComprimir() && len(g.buf)+len(p) < gzipTamanhoMinimo {
			g.buf = append(g.buf, p...)
			return len(p), nil
		}
		if err := g.decidir(g.podeComprimir()); err != nil {
			return 0, err
		}
	}
	if g.gz != nil {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

// podeComprimir avalia status e cabeçalhos definidos pelo handler.
func (g *gzipWriter) podeComprimir() bool {
	h := g.Header()
	if !g.aceita || g.status < 200 || g.status == http.StatusNoContent ||
		g.status == http.StatusPartialContent || g.status == http.StatusNotModified ||
		h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" ||
		!tipoComprimivel(h.Get("Content-Type")) {
		return false
	}
	if n, err := strconv.Atoi(h.Get("Content-Length")); err == nil && n < gzipTamanhoMinimo {
		return false
	}
	return true
}

// decidir envia o cabeçalho e o que estava retido, com ou sem compressão.
func (g *gzipWriter) decidir(comprimir bool) error {
	g.decidido = true
	h := g.Header()
	if tipoComprimivel(h.Get("Content-Type")) || g.status == http.StatusNotModified {
		h.Add("Vary", "Accept-Encoding")
	}
	if comprimir {
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		h.Del("Accept-Ranges")
		if etag := h.Get("ETag"); etag != "" && !strings.HasPrefix(etag, "W/") {
			h.Set("ETag", "W/"+etag)
		}
		g.gz = gzipPool.Get().(*gzip.Writer)
		g.gz.Reset(g.ResponseWriter)
	}
	if g.status != 0 {
		g.ResponseWriter.WriteHeader(g.status)
	}
	if len(g.buf) == 0 {
		return nil
	}
	buf := g.buf
	g.buf = nil
	var err error
	if g.gz != nil {
		_, err = g.gz.Write(buf)
	} else {
		_, err = g.ResponseWriter.Write(buf)
	}
	return err
}

func (g *gzipWriter) finalizar() {
	if !g.decidido {
		_ = g.decidir(false) // resposta pequena ou sem corpo
	}
	if g.gz != nil {
		_ = g.gz.Close()
		g.gz.Reset(nil)
		gzipPool.Put(g.gz)
		g.gz = nil
	}
}

// Flush envia imediatamente o que já foi escrito (streaming).
func (g *gzipWriter) Flush() {
	if !g.decidido {
		if g.status == 0 {
			g.status = http.StatusOK
		}
		_ = g.decidir(g.podeComprimir())
	}
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	_ = http.NewResponseController(g.ResponseWriter).Flush()
}

// Hijack mantém o WebSocket funcionando mesmo sem o cabeçalho Upgrade.
func (g *gzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(g.ResponseWriter).Hijack()
	if err == nil {
		g.decidido = true // a conexão não pertence mais ao servidor HTTP
	}
	return conn, rw, err
}

// Unwrap permite que http.ResponseController alcance o writer original.
func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }
