package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/handler"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
)

var blocoIdentidade = regexp.MustCompile(`(?s)<!-- identidade -->.*?<!-- /identidade -->`)

// identidade monta o trecho do <head> com o nome, a descrição, as cores e a
// configuração pública. Tudo é escapado: os textos vêm do painel. O JSON fica num
// bloco de dados, que o navegador não executa, e o encoding/json escapa < e >.
func identidade(c plataforma.Config) []byte {
	e := html.EscapeString
	p := handler.PublicarConfig(c)
	dados, _ := json.Marshal(p)
	esquema := "dark"
	if p.TemaClaro {
		esquema = "light"
	}
	var b bytes.Buffer
	b.WriteString("<title>" + e(c.Nome) + "</title>\n")
	b.WriteString(`<meta name="description" content="` + e(c.Descricao) + `" />` + "\n")
	b.WriteString(`<meta name="theme-color" content="` + e(c.CorFundo) + `" />` + "\n")
	b.WriteString(`<meta name="color-scheme" content="` + esquema + `" />` + "\n")
	b.WriteString(`<meta property="og:site_name" content="` + e(c.Nome) + `" />` + "\n")
	b.WriteString(`<meta property="og:title" content="` + e(c.Nome) + `" />` + "\n")
	b.WriteString(`<meta property="og:description" content="` + e(c.Descricao) + `" />` + "\n")
	// html:root vale mais que o :root do arquivo de estilos.
	b.WriteString(`<style id="tema">html:root{` + p.CSS + "}</style>\n")
	b.WriteString(`<script type="application/json" id="config">`)
	b.Write(dados)
	b.WriteString("</script>")
	return b.Bytes()
}

// servirPagina envia o index.html com a identidade da plataforma. Devolve false
// se o frontend não foi compilado.
func (h spaHandler) servirPagina(w http.ResponseWriter, r *http.Request) bool {
	pagina, err := os.ReadFile(filepath.Join(h.root, "index.html"))
	if err != nil {
		return false
	}
	trecho := identidade(plataforma.Atual(r.Context()))
	pagina = blocoIdentidade.ReplaceAllLiteral(pagina, trecho)
	soma := sha256.Sum256(pagina)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"`+hex.EncodeToString(soma[:12])+`"`)
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(pagina))
	return true
}
