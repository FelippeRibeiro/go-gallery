package server

import (
	"net/http"
	"path"
	"strings"
)

// spaHandler serve os arquivos estáticos de root. Caminhos desconhecidos caem no
// index.html para o React Router tratar a navegação no cliente.
type spaHandler struct{ root string }

func (h spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}

	upath := path.Clean("/" + r.URL.Path)
	if strings.HasPrefix(upath, "/assets/") {
		// O Vite põe o hash do conteúdo no nome: o arquivo nunca muda.
		if !h.servir(w, r, upath, "public, max-age=31536000, immutable") {
			// Devolver o index.html aqui faria o navegador interpretar HTML como JS.
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
		}
		return
	}
	if upath != "/" && upath != "/index.html" && h.servir(w, r, upath, "public, max-age=3600") {
		return
	}
	// O index.html aponta para os assets do build atual: precisa ser revalidado sempre.
	if !h.servirPagina(w, r) {
		http.NotFound(w, r)
	}
}

// servir envia o arquivo com a política de cache dada; devolve false se ele não
// existir ou for um diretório (diretórios nunca são listados).
func (h spaHandler) servir(w http.ResponseWriter, r *http.Request, nome, cache string) bool {
	f, err := http.Dir(h.root).Open(nome)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}

// rotaInexistente responde 404 em JSON para caminhos de API não registrados, em
// vez de devolver o HTML da SPA com status 200.
func rotaInexistente(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":"rota não encontrada"}`))
}
