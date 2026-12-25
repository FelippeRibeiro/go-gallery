package handler_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/handler"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
	"github.com/FelippeRibeiro/go-gallery/internal/server"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Testes de compras que se cruzam e do download do que foi comprado.

func executar(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := db.GetDB().Exec(sql, args...); err != nil {
		t.Fatal(err)
	}
}

// abrirNoGateway abre a página do checkout como o cliente e devolve o status.
func (l *loja) abrirNoGateway(link string) int {
	w := httptest.NewRecorder()
	l.mp.Handler().ServeHTTP(w, httptest.NewRequest("GET", strings.TrimPrefix(link, "http://localhost:8099"), nil))
	return w.Code
}

func TestZipIncompletoNuncaPareceInteiro(t *testing.T) {
	l := novaLoja(t, true, nil)
	pedido := l.comprar(l.fotos[0], l.fotos[1])
	l.pagarCartao(pedido, "aprovar")
	for i, chave := range []string{"a.jpg", "b.jpg"} {
		executar(t, `UPDATE fotografias SET url_alta = $1 WHERE id = $2`, chave, l.fotos[i])
	}

	// Um S3 falso, para não depender do bucket nem sujá-lo.
	modo := "ok"
	conteudo := bytes.Repeat([]byte("x"), 200_000)
	falso := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		segunda := strings.HasSuffix(r.URL.Path, "/b.jpg")
		if segunda && modo == "ausente" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", fmt.Sprint(len(conteudo)))
		if r.Method == http.MethodHead {
			return
		}
		if segunda && modo == "corta" {
			_, _ = w.Write(conteudo[:100_000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		_, _ = w.Write(conteudo)
	}))
	defer falso.Close()
	cliente := s3client.ObterS3Client()
	original := *cliente
	*cliente = *s3.New(s3.Options{BaseEndpoint: aws.String(falso.URL), UsePathStyle: true, Region: "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("a", "b", "")})
	defer func() { *cliente = original }()

	app := httptest.NewServer(server.New())
	defer app.Close()
	baixar := func(resto string) (int, []byte, error) {
		t.Helper()
		rq, _ := http.NewRequest("GET", app.URL+rota(pedido, resto), nil)
		rq.AddCookie(l.cliente.cookie)
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return res.StatusCode, b, err
	}

	status, corpo, err := baixar("/download")
	if status != 200 || err != nil {
		t.Fatalf("zip completo: %d %v", status, err)
	}
	z, err := zip.NewReader(bytes.NewReader(corpo), int64(len(corpo)))
	if err != nil || len(z.File) != 2 || z.File[1].UncompressedSize64 != uint64(len(conteudo)) {
		t.Fatalf("zip completo: %v", err)
	}
	if status, _, _ := baixar("/download?verificar=1"); status != 204 {
		t.Errorf("verificação: %d", status)
	}

	modo = "ausente"
	for _, r := range []string{"/download", "/download?verificar=1"} {
		if status, corpo, _ := baixar(r); status != 502 || !strings.Contains(string(corpo), "error") {
			t.Errorf("%s com foto ausente: %d", r, status)
		}
	}

	modo = "corta"
	for _, r := range []string{"/download", fmt.Sprintf("/download/%d", l.fotos[1])} {
		_, corpo, err := baixar(r)
		if err == nil {
			t.Errorf("%s interrompido terminou sem erro", r)
		}
		if _, err := zip.NewReader(bytes.NewReader(corpo), int64(len(corpo))); err == nil {
			t.Errorf("%s interrompido é um zip válido", r)
		}
	}
}

func TestPedidosComAMesmaFotoNaoSaoPagosDuasVezes(t *testing.T) {
	l := novaLoja(t, true, nil)
	a, b := l.comprar(l.fotos[2]), l.comprar(l.fotos[0], l.fotos[2])
	semRelacao := l.comprar(l.fotos[1])

	l.cliente.esperar(200, "POST", rota(a, "/pix"), nil)
	for _, r := range []string{"/pix", "/checkout"} {
		res := l.cliente.esperar(409, "POST", rota(b, r), nil)
		if !strings.Contains(res["error"].(string), fmt.Sprintf("#%d", a)) || res["pedido_em_aberto"].(float64) != float64(a) {
			t.Errorf("%s: %v", r, res)
		}
	}
	l.cliente.esperar(200, "POST", rota(semRelacao, "/pix"), nil)

	// Sem o PIX aberto, o outro pedido é liberado.
	l.aplicar(l.pagamentos(a)[0].MpPaymentID, "cancel")
	link := l.cliente.esperar(200, "POST", rota(b, "/checkout"), nil)["init_point"].(string)
	if c := l.abrirNoGateway(link); c != 200 {
		t.Fatalf("checkout: %d", c)
	}
	// Um checkout só aberto não prende o cliente: é encerrado.
	l.cliente.esperar(200, "POST", rota(a, "/pix"), nil)
	if c := l.abrirNoGateway(link); c != 410 {
		t.Errorf("o checkout do outro pedido continua aberto: %d", c)
	}
	// Se o gateway não confirma o encerramento, não libera.
	l.aplicar(l.pagamentos(a)[1].MpPaymentID, "cancel")
	l.cliente.esperar(200, "POST", rota(b, "/checkout"), nil)
	*l.falhaPut = true
	l.cliente.esperar(409, "POST", rota(a, "/pix"), nil)
}

func TestInicioSimultaneoDePedidosComAMesmaFoto(t *testing.T) {
	l := novaLoja(t, true, nil)
	pedidos := []int64{l.comprar(l.fotos[0]), l.comprar(l.fotos[0], l.fotos[1]), l.comprar(l.fotos[0], l.fotos[2])}
	var wg sync.WaitGroup
	status := make([]int, 12)
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i], _ = l.cliente.pedir("POST", rota(pedidos[i%3], "/pix"), nil)
		}()
	}
	wg.Wait()
	abertos := 0
	for _, p := range pedidos {
		abertos += len(l.pagamentos(p))
	}
	if abertos != 1 {
		t.Fatalf("%d PIX abertos para a mesma foto (%v)", abertos, status)
	}
}

func TestLoteNaoAbreDoisPagamentos(t *testing.T) {
	l := novaLoja(t, true, map[string]any{"lote": true, "valor_album": "30"})
	a := l.comprar()
	// Fotos novas no álbum fechado podem gerar outro pedido; aqui, direto no banco.
	var b int64
	if err := db.GetDB().QueryRow(`INSERT INTO pedidos (id_cliente, id_album, status, valor_total)
		VALUES ($1, $2, 'pendente', 30) RETURNING id`, l.cliente.id, l.album).Scan(&b); err != nil {
		t.Fatal(err)
	}
	l.cliente.esperar(200, "POST", rota(a, "/pix"), nil)
	l.cliente.esperar(409, "POST", rota(b, "/pix"), nil)
}

func TestPainelMostraVendaSobreposta(t *testing.T) {
	l := novaLoja(t, true, nil)
	a, b := l.comprar(l.fotos[2]), l.comprar(l.fotos[0], l.fotos[2])
	l.pagarCartao(a, "aprovar")
	// Os dois já estavam abertos antes da trava existir.
	executar(t, `UPDATE pedidos SET status = 'pago', pago_em = NOW() + INTERVAL '1 second' WHERE id = $1`, b)

	s := l.fotografo.esperar(200, "GET", "/api/sales", nil)["sobrepostos"].(map[string]any)
	if ids := s["Pedidos"].([]any); len(ids) != 1 || ids[0].(float64) != float64(b) || s["Total"] != "10.00" {
		t.Errorf("sobrepostos: %v", s)
	}
	for pedido, quer := range map[int64]string{a: "0.00", b: "10.00"} {
		if v := l.fotografo.esperar(200, "GET", fmt.Sprintf("/api/sales/%d", pedido), nil)["valor_sobreposto"]; v != quer {
			t.Errorf("pedido %d: %v, esperado %s", pedido, v, quer)
		}
	}
	l.aplicar(l.pagamentos(a)[0].MpPaymentID, "refund")
	s = l.fotografo.esperar(200, "GET", "/api/sales", nil)["sobrepostos"].(map[string]any)
	if len(s["Pedidos"].([]any)) != 0 {
		t.Errorf("depois de devolver um deles: %v", s)
	}
}

func TestPagoPorUmMeioEncerraOOutro(t *testing.T) {
	l := novaLoja(t, true, nil)

	// Pago por PIX: o checkout aberto deixa de aceitar pagamento.
	pedido := l.comprar(l.fotos[0])
	link := l.cliente.esperar(200, "POST", rota(pedido, "/checkout"), nil)["init_point"].(string)
	l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
	if c := l.abrirNoGateway(link); c != 200 {
		t.Fatalf("checkout antes do PIX pago: %d", c)
	}
	l.aplicar(l.pagamentos(pedido)[0].MpPaymentID, "approve")
	if s, c := statusNoBanco(t, pedido), l.abrirNoGateway(link); s != "pago" || c != 410 {
		t.Errorf("pago por PIX: pedido %s, checkout %d", s, c)
	}

	// Pago com cartão: o PIX aberto é cancelado.
	outro := l.comprar(l.fotos[1])
	l.cliente.esperar(200, "POST", rota(outro, "/pix"), nil)
	l.pagarCartao(outro, "aprovar")
	if s, pix := statusNoBanco(t, outro), l.pagamentos(outro)[0].Status; s != "pago" || pix != "cancelled" {
		t.Errorf("pago com cartão: pedido %s, PIX %s", s, pix)
	}

	// Uma falha ao encerrar não muda o pedido pago.
	terceiro := l.comprar(l.fotos[2])
	*l.falhaPut = true
	l.cliente.esperar(200, "POST", rota(terceiro, "/pix"), nil)
	l.pagarCartao(terceiro, "aprovar")
	if s := statusNoBanco(t, terceiro); s != "pago" {
		t.Errorf("falha ao cancelar mudou o pedido: %s", s)
	}
}

func TestCheckoutTemPrazo(t *testing.T) {
	l := novaLoja(t, false, nil)
	pedido := l.comprar(l.fotos[0])
	l.cliente.esperar(200, "POST", rota(pedido, "/checkout"), nil)
	ler := func() *payment.PreferenceResponse {
		t.Helper()
		p, err := db.GetQueries().ObterPedidoPorID(context.Background(), pedido)
		if err != nil {
			t.Fatal(err)
		}
		pref, err := payment.GetPreference(context.Background(), p.MpPreferenceID.String)
		if err != nil {
			t.Fatal(err)
		}
		return pref
	}
	pref := ler()
	if !pref.Expires || pref.ExpirationDateTo == nil || time.Until(pref.ExpirationDateTo.Time) > 61*time.Minute {
		t.Fatalf("checkout sem prazo: %+v", pref)
	}
	// Perto do fim do prazo, abre outro e encerra o anterior.
	executar(t, `UPDATE pedidos SET mp_preference_expira_em = NOW() + INTERVAL '5 minutes' WHERE id = $1`, pedido)
	l.cliente.esperar(200, "POST", rota(pedido, "/checkout"), nil)
	if novo := ler(); novo.ID == pref.ID {
		t.Error("checkout quase vencido reaproveitado")
	}
	if c := l.abrirNoGateway(pref.InitPoint); c != 410 {
		t.Errorf("checkout anterior: %d", c)
	}
}

func TestPedidoAntigoConfereOAcessoAoPagar(t *testing.T) {
	for nome, c := range map[string]struct {
		status       int
		tirar, volta string
	}{
		"sem acesso":     {403, `UPDATE albuns SET publico = FALSE WHERE id = $1`, `UPDATE albuns SET publico = TRUE WHERE id = $1`},
		"álbum excluído": {409, `UPDATE albuns SET ativo = FALSE WHERE id = $1`, `UPDATE albuns SET ativo = TRUE WHERE id = $1`},
		"foto removida": {409, `UPDATE fotografias SET ativo = FALSE WHERE id = (SELECT MIN(id) FROM fotografias WHERE id_album = $1)`,
			`UPDATE fotografias SET ativo = TRUE WHERE id_album = $1`},
	} {
		t.Run(nome, func(t *testing.T) {
			l := novaLoja(t, false, nil)
			pedido := l.comprar(l.fotos[0])
			executar(t, c.tirar, l.album)
			for _, r := range []string{"/pix", "/checkout"} {
				l.cliente.esperar(c.status, "POST", rota(pedido, r), nil)
			}
			if *l.criados != 0 {
				t.Error("o gateway foi chamado")
			}
			info := l.cliente.esperar(200, "GET", rota(pedido, ""), nil)["pagamento"].(map[string]any)
			if info["bloqueio"] == nil {
				t.Error("a tela do pedido não explica o bloqueio")
			}

			// O que o MP já aprovou é reconhecido mesmo sem o acesso.
			executar(t, c.volta, l.album)
			l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
			executar(t, c.tirar, l.album)
			l.aplicar(l.pagamentos(pedido)[0].MpPaymentID, "approve")
			l.cliente.esperar(409, "POST", rota(pedido, "/pix"), nil)
			handler.AguardarSobras()
			if s := statusNoBanco(t, pedido); s != "pago" {
				t.Errorf("pagamento aprovado não reconhecido: %s", s)
			}
			l.cliente.esperar(200, "GET", rota(pedido, "/downloads"), nil)
		})
	}
}
