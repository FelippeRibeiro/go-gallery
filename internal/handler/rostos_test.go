package handler_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/facial"
)

// servicoFacial simula o serviço: devolve sempre os mesmos rostos ou o status.
type servicoFacial struct {
	status int
	rostos []facial.Rosto
}

func (s *servicoFacial) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.status != 0 {
		w.WriteHeader(s.status)
		return
	}
	fmt.Fprint(w, `{"rostos":[`)
	for i, r := range s.rostos {
		if i > 0 {
			fmt.Fprint(w, ",")
		}
		fmt.Fprintf(w, `{"largura":%f,"altura":%f,"vetor":[`, r.Largura, r.Altura)
		for j, x := range r.Vetor {
			if j > 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprint(w, x)
		}
		fmt.Fprint(w, "]}")
	}
	fmt.Fprint(w, "]}")
}

// rosto cria um vetor de norma 1 com semelhança s com a pessoa do eixo dado.
func rosto(eixo int, s, tamanho float64) facial.Rosto {
	v := make([]float32, 128)
	v[eixo] = float32(s)
	v[127] = float32(sqrt(1 - s*s))
	return facial.Rosto{Vetor: v, Largura: tamanho, Altura: tamanho}
}

func sqrt(x float64) float64 {
	r := x
	for i := 0; i < 60 && r > 0; i++ {
		r = (r + x/r) / 2
	}
	return r
}

func ligarFacial(t *testing.T) *servicoFacial {
	t.Helper()
	s := &servicoFacial{}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	t.Setenv("FACIAL_URL", srv.URL)
	return s
}

func (n *navegador) buscarRosto(consentimento string) (int, map[string]any) {
	n.t.Helper()
	var foto, corpo bytes.Buffer
	if err := jpeg.Encode(&foto, image.NewRGBA(image.Rect(0, 0, 32, 32)), nil); err != nil {
		n.t.Fatal(err)
	}
	form := multipart.NewWriter(&corpo)
	_ = form.WriteField("consentimento", consentimento)
	parte, _ := form.CreateFormFile("file", "eu.jpg")
	_, _ = parte.Write(foto.Bytes())
	form.Close()
	r := httptest.NewRequest("POST", "/api/faces/search", &corpo)
	r.Header.Set("Content-Type", form.FormDataContentType())
	return n.enviar(r)
}

// encontradas devolve foto → provável.
func (n *navegador) encontradas() map[int64]bool {
	n.t.Helper()
	status, res := n.buscarRosto("true")
	if status != 200 {
		n.t.Fatalf("busca: %d %v", status, res)
	}
	out := map[int64]bool{}
	for _, a := range res["albuns"].([]any) {
		for _, f := range a.(map[string]any)["fotos"].([]any) {
			foto := f.(map[string]any)
			out[int64(foto["id"].(float64))] = foto["provavel"].(bool)
		}
	}
	return out
}

func gravarRosto(t *testing.T, foto int64, r facial.Rosto) {
	t.Helper()
	if err := db.GetQueries().GravarRostos(context.Background(), foto, [][]byte{facial.Codificar(r.Vetor)}); err != nil {
		t.Fatal(err)
	}
}

func contarRostos(t *testing.T, foto int64) (n int) {
	t.Helper()
	if err := db.GetDB().QueryRow(`SELECT COUNT(*) FROM rostos WHERE id_fotografia = $1`, foto).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBuscaPorRostoRespeitaAcesso(t *testing.T) {
	exigirBanco(t)
	s := ligarFacial(t)
	f, convidado, estranho := cadastrar(t, "fotografo"), cadastrar(t, "cliente"), cadastrar(t, "cliente")
	publico, privado := f.criarAlbum(map[string]any{"publico": true}), f.criarAlbum(nil)
	if _, err := db.GetDB().Exec(`INSERT INTO clientes_albuns (id_cliente, id_album) VALUES ($1, $2)`, convidado.id, privado); err != nil {
		t.Fatal(err)
	}
	const eixo = 11
	igual, talvez, outra := inserirFoto(t, publico, f.id), inserirFoto(t, publico, f.id), inserirFoto(t, publico, f.id)
	secreta := inserirFoto(t, privado, f.id)
	gravarRosto(t, igual, rosto(eixo, 0.9, 1))
	gravarRosto(t, talvez, rosto(eixo, 0.42, 1))
	gravarRosto(t, outra, rosto(eixo, 0.2, 1))
	gravarRosto(t, secreta, rosto(eixo, 0.8, 1))
	s.rostos = []facial.Rosto{rosto(eixo, 1, 100)}

	conferir := func(quem string, n *navegador, veSecreta bool) {
		t.Helper()
		r := n.encontradas()
		provavel, achou := r[igual]
		incerta, achouTalvez := r[talvez]
		if !achou || !provavel || !achouTalvez || incerta {
			t.Errorf("%s: foto igual ou parecida errada: %v", quem, r)
		}
		if _, ok := r[outra]; ok {
			t.Errorf("%s: achou outra pessoa", quem)
		}
		if _, ok := r[secreta]; ok != veSecreta {
			t.Errorf("%s: vê a foto do álbum privado = %v", quem, ok)
		}
	}
	conferir("dono", f, true)
	conferir("convidado", convidado, true)
	conferir("estranho", estranho, false)
	if status, _ := novoNavegador(t).buscarRosto("true"); status != 401 {
		t.Errorf("sem login: %d", status)
	}

	// Foto removida e álbum com a busca desligada saem na hora; os vetores são
	// apagados na rodada seguinte.
	f.esperar(204, "DELETE", fmt.Sprintf("/api/albums/%d/photos/%d", publico, talvez), nil)
	f.esperar(200, "PATCH", fmt.Sprintf("/api/albums/%d", privado), map[string]any{"busca_facial": false})
	r := f.encontradas()
	if _, ok := r[talvez]; ok {
		t.Error("foto removida ainda aparece")
	}
	if _, ok := r[secreta]; ok {
		t.Error("álbum com a busca desligada ainda aparece")
	}
	if err := db.GetQueries().LimparRostos(context.Background()); err != nil {
		t.Fatal(err)
	}
	if contarRostos(t, secreta) != 0 || contarRostos(t, talvez) != 0 || contarRostos(t, igual) != 1 {
		t.Error("vetores não foram apagados corretamente")
	}
	// Uma análise que termina depois do desligamento não grava nada.
	gravarRosto(t, secreta, rosto(eixo, 0.8, 1))
	if contarRostos(t, secreta) != 0 {
		t.Error("gravou o rosto de um álbum com a busca desligada")
	}
}

func TestBuscaPorRostoEntradasInvalidas(t *testing.T) {
	exigirBanco(t)
	c := cadastrar(t, "cliente")
	t.Setenv("FACIAL_URL", "")
	if s, _ := c.buscarRosto("true"); s != 503 {
		t.Errorf("sem serviço configurado: %d", s)
	}
	s := ligarFacial(t)
	casos := []struct {
		nome, consentimento string
		servico             servicoFacial
		status              int
	}{
		{"sem consentimento", "", servicoFacial{rostos: []facial.Rosto{rosto(1, 1, 100)}}, 400},
		{"sem rosto", "true", servicoFacial{}, 422},
		{"duas pessoas", "true", servicoFacial{rostos: []facial.Rosto{rosto(1, 1, 100), rosto(2, 1, 90)}}, 422},
		{"pessoa ao fundo", "true", servicoFacial{rostos: []facial.Rosto{rosto(2, 1, 40), rosto(1, 1, 100)}}, 200},
		{"serviço com erro", "true", servicoFacial{status: 500}, 503},
		{"imagem ilegível", "true", servicoFacial{status: 422}, 400},
	}
	for _, k := range casos {
		*s = k.servico
		if status, res := c.buscarRosto(k.consentimento); status != k.status {
			t.Errorf("%s: %d %v, esperado %d", k.nome, status, res, k.status)
		}
	}
	*s = servicoFacial{}
	bloqueou := false
	for range 25 {
		if status, _ := c.buscarRosto("true"); status == 429 {
			bloqueou = true
		}
	}
	if !bloqueou {
		t.Error("não há limite de buscas")
	}
}

func TestIndexacaoDeRostos(t *testing.T) {
	exigirBanco(t)
	s := ligarFacial(t)
	ctx := context.Background()
	f := cadastrar(t, "fotografo")
	album := f.criarAlbum(nil)
	boa, semArquivo := inserirFoto(t, album, f.id), inserirFoto(t, album, f.id)
	for _, id := range []int64{boa, semArquivo} {
		if _, err := db.GetDB().Exec(`UPDATE fotografias SET url_alta = $2 WHERE id = $1`, id, fmt.Sprintf("rosto-%d", id)); err != nil {
			t.Fatal(err)
		}
	}
	ler := func(_ context.Context, key string) ([]byte, error) {
		if key == fmt.Sprintf("rosto-%d", semArquivo) {
			return nil, errors.New("não existe")
		}
		return []byte("x"), nil
	}
	situacao := func(id int64) (tentativas int, pronta bool) {
		_ = db.GetDB().QueryRow(`SELECT tentativas, indexada_em IS NOT NULL FROM rostos_indexacao WHERE id_fotografia = $1`, id).Scan(&tentativas, &pronta)
		return
	}

	// Serviço fora do ar: nada é marcado, para tentar de novo depois.
	s.status = 503
	if _, err := facial.Rodada(ctx, func(context.Context, string) ([]byte, error) { return []byte("x"), nil }); !errors.Is(err, facial.ErrIndisponivel) {
		t.Fatalf("erro: %v", err)
	}
	if n, _ := situacao(boa); n != 0 {
		t.Error("contou tentativa com o serviço fora do ar")
	}

	s.status = 0
	s.rostos = []facial.Rosto{rosto(3, 1, 50), rosto(4, 1, 50)}
	if _, err := facial.Rodada(ctx, ler); err != nil {
		t.Fatal(err)
	}
	if _, pronta := situacao(boa); !pronta || contarRostos(t, boa) != 2 {
		t.Errorf("foto não indexada: pronta=%v rostos=%d", pronta, contarRostos(t, boa))
	}
	if n, pronta := situacao(semArquivo); n != 1 || pronta {
		t.Errorf("foto com erro: tentativas=%d pronta=%v", n, pronta)
	}
}
