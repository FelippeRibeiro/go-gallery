package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

var corpoGrande = strings.Repeat(`{"titulo":"Álbum"}`, 500)

func responder(contentType, corpo string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		io.WriteString(w, corpo)
	}
}

func requisitar(h http.Handler, metodo string, cabecalhos map[string]string) *http.Response {
	r := httptest.NewRequest(metodo, "/x", nil)
	for k, v := range cabecalhos {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	Gzip(h).ServeHTTP(rec, r)
	return rec.Result()
}

func TestGzipComprimeJSON(t *testing.T) {
	resp := requisitar(responder("application/json", corpoGrande), "GET", map[string]string{"Accept-Encoding": "br, gzip"})
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Vary") != "Accept-Encoding" {
		t.Fatalf("cabeçalhos inesperados: %v", resp.Header)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(gz); err != nil || string(b) != corpoGrande {
		t.Fatalf("corpo descomprimido difere (erro %v)", err)
	}
}

func TestGzipNaoComprime(t *testing.T) {
	gzipOK := map[string]string{"Accept-Encoding": "gzip"}
	casos := []struct {
		nome       string
		h          http.HandlerFunc
		metodo     string
		cabecalhos map[string]string
		status     int
		corpo      string
	}{
		{"imagem", responder("image/jpeg", corpoGrande), "GET", gzipOK, 200, corpoGrande},
		{"zip", responder("application/zip", corpoGrande), "GET", gzipOK, 200, corpoGrande},
		{"pequena", responder("application/json", `{"a":1}`), "GET", gzipOK, 200, `{"a":1}`},
		{"cliente sem gzip", responder("application/json", corpoGrande), "GET", nil, 200, corpoGrande},
		{"gzip recusado", responder("application/json", corpoGrande), "GET", map[string]string{"Accept-Encoding": "gzip;q=0, *"}, 200, corpoGrande},
		{"Range", responder("application/json", corpoGrande), "GET", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"}, 200, corpoGrande},
		{"parcial", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, corpoGrande)
		}, "GET", gzipOK, 206, corpoGrande},
		{"sem corpo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }, "DELETE", gzipOK, 204, ""},
		{"resposta vazia", func(w http.ResponseWriter, r *http.Request) {}, "GET", gzipOK, 200, ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			resp := requisitar(c.h, c.metodo, c.cabecalhos)
			corpo, _ := io.ReadAll(resp.Body)
			if resp.Header.Get("Content-Encoding") != "" || resp.StatusCode != c.status || string(corpo) != c.corpo {
				t.Errorf("status %d, cabeçalhos %v, %d bytes", resp.StatusCode, resp.Header, len(corpo))
			}
		})
	}

	t.Run("já codificado", func(t *testing.T) {
		resp := requisitar(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/css")
			w.Header().Set("Content-Encoding", "br")
			io.WriteString(w, corpoGrande)
		}), "GET", gzipOK)
		if corpo, _ := io.ReadAll(resp.Body); string(corpo) != corpoGrande || resp.Header.Get("Content-Encoding") != "br" {
			t.Errorf("conteúdo já codificado foi alterado: %v", resp.Header)
		}
	})
}

// O Flush precisa chegar ao cliente antes de o handler terminar.
func TestGzipPreservaFlush(t *testing.T) {
	for _, tipo := range []string{"text/plain", "application/zip"} {
		continuar := make(chan struct{})
		srv := httptest.NewServer(LogERecuperacao(Gzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", tipo)
			io.WriteString(w, "parte1")
			w.(http.Flusher).Flush()
			<-continuar
			io.WriteString(w, "parte2")
		}))))
		cliente := &http.Client{Timeout: 5 * time.Second}
		resp, err := cliente.Get(srv.URL) // o Transport negocia e descomprime gzip
		if err != nil {
			t.Fatal(err)
		}
		inicio := make([]byte, 6)
		if _, err := io.ReadFull(resp.Body, inicio); err != nil || string(inicio) != "parte1" {
			t.Errorf("%s: primeira parte %q, erro %v", tipo, inicio, err)
		}
		close(continuar)
		if resto, err := io.ReadAll(resp.Body); err != nil || string(resto) != "parte2" {
			t.Errorf("%s: resto %q, erro %v", tipo, resto, err)
		}
		resp.Body.Close()
		srv.Close()
	}
}

func TestWebSocketAtravessaMiddlewares(t *testing.T) {
	var up websocket.Upgrader
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		tipo, msg, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("leitura: %v", err)
			return
		}
		conn.WriteMessage(tipo, msg)
	})
	srv := httptest.NewServer(LogERecuperacao(Cabecalhos("http://s3.test", CORS(Gzip(h)))))
	defer srv.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"),
		http.Header{"Accept-Encoding": {"gzip"}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteMessage(websocket.TextMessage, []byte("oi")); err != nil {
		t.Fatal(err)
	}
	if _, msg, err := conn.ReadMessage(); err != nil || string(msg) != "oi" {
		t.Fatalf("eco %q, erro %v", msg, err)
	}
}
