package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/handler"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	"github.com/FelippeRibeiro/go-gallery/internal/payment/mpfake"
	"github.com/FelippeRibeiro/go-gallery/internal/server"
)

// Testes de pedidos e pagamentos pela API completa, com o simulador no lugar do
// Mercado Pago.

type loja struct {
	t                  *testing.T
	mp                 *mpfake.Servidor
	fotografo, cliente *navegador
	album              int64
	fotos              []int64
	falhaMP            *bool // true = o gateway responde 500
	falhaPut           *bool // true = o gateway recusa cancelamentos e encerramentos
	criados            *int  // pagamentos e checkouts criados no gateway
}

func novaLoja(t *testing.T, comWebhook bool, extra map[string]any) *loja {
	t.Helper()
	exigirBanco(t)
	t.Setenv("SMTP_HOST", "")
	t.Setenv("MP_ACCESS_TOKEN", "token-de-teste")
	t.Setenv("MP_WEBHOOK_SECRET", "segredo-de-teste")
	t.Setenv("API_URL", "http://localhost:8080")
	t.Setenv("APP_URL", "http://localhost:8080")

	app := httptest.NewServer(server.New())
	t.Cleanup(app.Close)
	cfg := mpfake.Config{PublicURL: "http://localhost:8099", WebhookSecret: "segredo-de-teste"}
	if comWebhook {
		cfg.WebhookURL = app.URL + "/api/webhooks/mercadopago"
	}
	l := &loja{t: t, mp: mpfake.Novo(cfg), falhaMP: new(bool), falhaPut: new(bool), criados: new(int)}
	var mu sync.Mutex
	h := l.mp.Handler()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		falha := *l.falhaMP || (*l.falhaPut && r.Method == http.MethodPut)
		if r.Method == http.MethodPost {
			*l.criados++
		}
		mu.Unlock()
		if falha {
			w.WriteHeader(500)
			_, _ = io.WriteString(w, "segredo interno do gateway")
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(gateway.Close)
	t.Setenv("MP_API_BASE", gateway.URL)
	// Antes de o ambiente do teste ser desfeito.
	t.Cleanup(func() { l.mp.Aguardar(); handler.AguardarSobras(); l.mp.Aguardar() })

	l.fotografo, l.cliente = cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	dados := map[string]any{"publico": true}
	for k, v := range extra {
		dados[k] = v
	}
	l.album = l.fotografo.criarAlbum(dados)
	if _, err := db.GetDB().Exec(`UPDATE albuns SET publico = TRUE WHERE id = $1`, l.album); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		l.fotos = append(l.fotos, inserirFoto(t, l.album, l.fotografo.id))
	}
	return l
}

func (l *loja) comprar(fotos ...int64) int64 {
	l.t.Helper()
	return int64(l.cliente.esperar(201, "POST", fmt.Sprintf("/api/albums/%d/orders", l.album), map[string]any{"foto_ids": fotos})["pedido_id"].(float64))
}

func rota(id int64, resto string) string { return fmt.Sprintf("/api/orders/%d%s", id, resto) }

func statusNoBanco(t *testing.T, pedido int64) string {
	t.Helper()
	p, err := db.GetQueries().ObterPedidoPorID(context.Background(), pedido)
	if err != nil {
		t.Fatal(err)
	}
	return p.Status
}

func (l *loja) pagamentos(pedido int64) []db.Pagamento {
	l.t.Helper()
	p, err := db.GetQueries().ListarPagamentosPedido(context.Background(), pedido)
	if err != nil {
		l.t.Fatal(err)
	}
	return p
}

func (l *loja) aplicar(id string, acao string) {
	l.t.Helper()
	n, _ := strconv.ParseInt(id, 10, 64)
	if err := l.mp.Aplicar(n, acao); err != nil {
		l.t.Fatal(err)
	}
	l.mp.Aguardar()
	handler.AguardarSobras()
	l.mp.Aguardar()
}

// pagarCartao simula o cliente no checkout do gateway.
func (l *loja) pagarCartao(pedido int64, resultado string) {
	l.t.Helper()
	ponto := l.cliente.esperar(200, "POST", rota(pedido, "/checkout"), nil)["init_point"].(string)
	r := httptest.NewRequest("POST", strings.TrimPrefix(ponto, "http://localhost:8099"), strings.NewReader("resultado="+resultado))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	l.mp.Handler().ServeHTTP(w, r)
	if w.Code != 303 || !strings.Contains(w.Header().Get("Location"), fmt.Sprintf("/orders/%d?", pedido)) {
		l.t.Fatalf("checkout: %d %s", w.Code, w.Header().Get("Location"))
	}
	l.mp.Aguardar()
	handler.AguardarSobras()
	l.mp.Aguardar()
}

func (l *loja) webhook(query, corpo string, assinar string) int {
	r := httptest.NewRequest("POST", "/api/webhooks/mercadopago?"+query, strings.NewReader(corpo))
	if assinar != "" {
		r.Header.Set("x-request-id", "r1")
		r.Header.Set("x-signature", "ts=1,v1="+payment.AssinarWebhook("segredo-de-teste", assinar, "r1", "1"))
	}
	w := httptest.NewRecorder()
	server.New().ServeHTTP(w, r)
	return w.Code
}

func TestPixPagoPorWebhookEEstornado(t *testing.T) {
	l := novaLoja(t, true, nil)
	pedido := l.comprar(l.fotos[0], l.fotos[1])

	pix := l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
	if s := pix["segundos_restantes"].(float64); s < 3500 || s > 3600 {
		t.Errorf("expiração inesperada: %v s", s)
	}
	repetido := l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
	if pix["qr_code"] != repetido["qr_code"] || len(l.pagamentos(pedido)) != 1 {
		t.Error("clicar de novo deveria devolver o mesmo PIX")
	}
	l.cliente.esperar(403, "GET", rota(pedido, "/downloads"), nil)

	id := l.pagamentos(pedido)[0].MpPaymentID
	l.aplicar(id, "approve")
	if s := statusNoBanco(t, pedido); s != "pago" {
		t.Fatalf("após o webhook: %s", s)
	}
	links := l.cliente.esperar(200, "GET", rota(pedido, "/downloads"), nil)["downloads"].([]any)
	if len(links) != 2 {
		t.Errorf("%d links", len(links))
	}
	l.cliente.esperar(409, "POST", rota(pedido, "/pix"), nil)

	pg := l.pagamentos(pedido)[0]
	if pg.ValorBruto != "20.00" || pg.ValorTaxa.String != "0.20" || pg.ValorLiquido.String != "19.80" || !pg.AprovadoEm.Valid {
		t.Errorf("valores: %+v", pg)
	}

	// Nada do gateway nem a chave do original aparece nas respostas.
	for _, c := range []struct {
		n    *navegador
		rota string
	}{{l.cliente, rota(pedido, "")}, {l.fotografo, fmt.Sprintf("/api/sales/%d", pedido)}} {
		b, _ := json.Marshal(c.n.esperar(200, "GET", c.rota, nil))
		for _, proibido := range []string{id, "original-segredo", "UrlAlta", "MpPay", "MpPref", "Referencia"} {
			if strings.Contains(string(b), proibido) {
				t.Errorf("%s expõe %q", c.rota, proibido)
			}
		}
	}

	l.aplicar(id, "refund")
	if s := statusNoBanco(t, pedido); s != "estornado" {
		t.Fatalf("após o estorno: %s", s)
	}
	for _, r := range []string{"/downloads", "/download", fmt.Sprintf("/download/%d", l.fotos[0])} {
		l.cliente.esperar(403, "GET", rota(pedido, r), nil)
	}
	// Depois do estorno as fotos podem ser compradas de novo.
	if novo := l.comprar(l.fotos[0], l.fotos[1]); novo == pedido {
		t.Error("pedido estornado reaproveitado")
	}
}

func TestSemWebhookATelaDescobreOPagamento(t *testing.T) {
	l := novaLoja(t, false, nil)
	pedido := l.comprar(l.fotos[0])
	l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
	// Gera um PIX, desiste, tenta um cartão recusado e paga com outro.
	l.pagarCartao(pedido, "recusar")
	if s := l.cliente.esperar(200, "GET", rota(pedido, ""), nil)["pedido"].(map[string]any)["Status"]; s != "pendente" {
		t.Errorf("com o PIX ainda aberto: %v", s)
	}
	l.pagarCartao(pedido, "aprovar")
	time.Sleep(3100 * time.Millisecond) // intervalo mínimo entre consultas
	res := l.cliente.esperar(200, "GET", rota(pedido, ""), nil)
	if s := res["pedido"].(map[string]any)["Status"]; s != "pago" {
		t.Fatalf("status %v", s)
	}
	if n := len(l.pagamentos(pedido)); n != 3 {
		t.Errorf("%d pagamentos registrados", n)
	}
}

func TestCartaoRecusadoEDepoisAprovado(t *testing.T) {
	l := novaLoja(t, true, nil)
	pedido := l.comprar(l.fotos[0])
	l.pagarCartao(pedido, "recusar")
	if s := statusNoBanco(t, pedido); s != "falhou" {
		t.Fatalf("recusado: %s", s)
	}
	antes := *l.criados
	l.pagarCartao(pedido, "aprovar")
	if *l.criados != antes {
		t.Error("o checkout aberto deveria ser reaproveitado")
	}
	if s := statusNoBanco(t, pedido); s != "pago" {
		t.Fatalf("aprovado: %s", s)
	}
}

func TestPagamentoDuplicado(t *testing.T) {
	l := novaLoja(t, true, nil)
	pedido := l.comprar(l.fotos[0])
	*l.falhaPut = true // o PIX aberto não pôde ser cancelado
	l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
	l.pagarCartao(pedido, "aprovar") // paga com cartão...
	pgs := l.pagamentos(pedido)
	pix, cartao := pgs[0].MpPaymentID, pgs[1].MpPaymentID
	l.aplicar(pix, "approve") // ...e também o PIX que ficou aberto

	d := l.fotografo.esperar(200, "GET", "/api/sales", nil)["duplicados"].(map[string]any)
	if d["Quantidade"].(float64) != 1 || d["Total"] != "10.00" {
		t.Errorf("duplicados: %v", d)
	}
	l.aplicar(pix, "refund")
	if s := statusNoBanco(t, pedido); s != "pago" {
		t.Fatalf("estornar o duplicado revogou o pedido: %s", s)
	}
	l.aplicar(cartao, "refund")
	if s := statusNoBanco(t, pedido); s != "estornado" {
		t.Fatalf("estornar o pagador: %s", s)
	}
}

func TestDisputaEEstornoParcialMantemPago(t *testing.T) {
	l := novaLoja(t, true, nil)
	pedido := l.comprar(l.fotos[0])
	l.pagarCartao(pedido, "aprovar")
	id := l.pagamentos(pedido)[0].MpPaymentID
	l.aplicar(id, "partial-refund")
	rq := httptest.NewRequest("GET", "/api/sales/export", nil)
	rq.AddCookie(l.fotografo.cookie)
	w := httptest.NewRecorder()
	server.New().ServeHTTP(w, rq)
	if !strings.Contains(w.Body.String(), ";10,00;0,50;4,50;5,00") {
		t.Errorf("o líquido do CSV não bate com o painel: %s", w.Body)
	}
	r := l.fotografo.esperar(200, "GET", "/api/sales", nil)["resumo"].(map[string]any)
	// 10,00 − 0,50 de taxa − 5,00 devolvidos
	if r["TotalBruto"] != "10.00" || r["TotalTaxas"] != "0.50" || r["TotalEstornado"] != "5.00" || r["TotalLiquido"] != "4.50" {
		t.Errorf("resumo: %v", r)
	}
	l.aplicar(id, "mediation")
	if s := statusNoBanco(t, pedido); s != "pago" {
		t.Fatalf("em disputa: %s", s)
	}
	l.aplicar(id, "chargeback")
	if s := statusNoBanco(t, pedido); s != "estornado" {
		t.Fatalf("chargeback: %s", s)
	}
}

func TestWebhookRespostas(t *testing.T) {
	l := novaLoja(t, false, nil)
	pedido := l.comprar(l.fotos[0])
	l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
	id := l.pagamentos(pedido)[0].MpPaymentID
	l.aplicar(id, "approve")

	if c := l.webhook("type=payment&data.id="+id, "", ""); c != 401 {
		t.Errorf("sem assinatura: %d", c)
	}
	if c := l.webhook("type=payment&data.id=999", "", "999"); c != 200 {
		t.Errorf("pagamento desconhecido: %d", c)
	}
	if c := l.webhook("type=payment&data.id=../users", "", "../users"); c != 200 {
		t.Errorf("ID não numérico: %d", c)
	}
	if c := l.webhook("type=merchant_order&data.id="+id, "", id); c != 200 {
		t.Errorf("outro tipo: %d", c)
	}
	*l.falhaMP = true
	if c := l.webhook("type=payment&data.id="+id, "", id); c < 500 {
		t.Errorf("gateway fora do ar: %d, o MP não reenviaria", c)
	}
	if s := statusNoBanco(t, pedido); s != "pendente" {
		t.Errorf("status %s", s)
	}
	*l.falhaMP = false
	if c := l.webhook("type=payment&data.id="+id, "", id); c != 200 {
		t.Errorf("reenvio: %d", c)
	}
	if s := statusNoBanco(t, pedido); s != "pago" {
		t.Errorf("status %s após o reenvio", s)
	}
}

func TestErroDoGatewayNaoVaza(t *testing.T) {
	l := novaLoja(t, false, nil)
	pedido := l.comprar(l.fotos[0])
	*l.falhaMP = true
	for _, r := range []string{"/pix", "/checkout"} {
		_, res := l.cliente.pedir("POST", rota(pedido, r), nil)
		if msg, _ := res["error"].(string); msg == "" || strings.Contains(msg, "segredo") || strings.Contains(msg, "500") {
			t.Errorf("%s: %q", r, msg)
		}
	}
	*l.falhaMP = false
	l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
}

func TestSemConfiguracao(t *testing.T) {
	l := novaLoja(t, false, nil)
	t.Setenv("MP_ACCESS_TOKEN", "")
	pedido := l.comprar(l.fotos[0])
	if c := l.cliente.esperar(200, "GET", rota(pedido, ""), nil)["pagamento"].(map[string]any)["configurado"]; c != false {
		t.Errorf("configurado = %v", c)
	}
	l.cliente.esperar(503, "POST", rota(pedido, "/pix"), nil)
}

func TestPedidoGratuito(t *testing.T) {
	l := novaLoja(t, false, map[string]any{"lote": true, "valor_album": "0"})
	t.Setenv("MP_ACCESS_TOKEN", "")
	pedido := l.comprar()
	if s := statusNoBanco(t, pedido); s != "pago" {
		t.Fatalf("status %s", s)
	}
	l.cliente.esperar(200, "GET", rota(pedido, "/downloads"), nil)
	l.cliente.esperar(409, "POST", fmt.Sprintf("/api/albums/%d/orders", l.album), map[string]any{})
	if *l.criados != 0 {
		t.Error("pedido gratuito chamou o gateway")
	}
}

func TestCriarPedidoValidacoes(t *testing.T) {
	l := novaLoja(t, true, nil)
	albuns := fmt.Sprintf("/api/albums/%d/orders", l.album)
	if _, err := db.GetDB().Exec(`UPDATE fotografias SET ativo = FALSE WHERE id = $1`, l.fotos[2]); err != nil {
		t.Fatal(err)
	}
	l.cliente.esperar(409, "POST", albuns, map[string]any{"foto_ids": []int64{l.fotos[0], l.fotos[2]}})
	l.fotografo.esperar(403, "POST", albuns, map[string]any{"foto_ids": l.fotos[:1]})

	// IDs repetidos não são cobrados duas vezes; o total é exato em centavos.
	if _, err := db.GetDB().Exec(`UPDATE fotografias SET valor_unitario = 0.10 + 0.19 * (id = $1)::int WHERE id_album = $2`, l.fotos[0], l.album); err != nil {
		t.Fatal(err)
	}
	res := l.cliente.esperar(201, "POST", albuns, map[string]any{"foto_ids": []int64{l.fotos[0], l.fotos[0], l.fotos[1]}})
	if res["valor_total"] != "0.39" || res["fotos"].(float64) != 2 {
		t.Errorf("%v", res)
	}

	// Pagar um pedido com foto já comprada em outro é bloqueado.
	antigo := int64(res["pedido_id"].(float64))
	outro := l.comprar(l.fotos[0])
	l.pagarCartao(outro, "aprovar")
	l.cliente.esperar(409, "POST", rota(antigo, "/pix"), nil)
}

func TestConcorrencia(t *testing.T) {
	l := novaLoja(t, true, nil)
	var wg sync.WaitGroup
	paralelo := func(n int, f func(i int)) {
		for i := range n {
			wg.Add(1)
			go func() { defer wg.Done(); f(i) }()
		}
		wg.Wait()
	}

	ids := make([]any, 12)
	paralelo(12, func(i int) {
		_, res := l.cliente.pedir("POST", fmt.Sprintf("/api/albums/%d/orders", l.album), map[string]any{"foto_ids": l.fotos[:2]})
		ids[i] = res["pedido_id"]
	})
	for _, id := range ids {
		if id == nil || id != ids[0] {
			t.Fatalf("cliques simultâneos criaram pedidos diferentes: %v", ids)
		}
	}
	pedido := int64(ids[0].(float64))

	codigos := make([]any, 12)
	paralelo(12, func(i int) {
		_, res := l.cliente.pedir("POST", rota(pedido, "/pix"), nil)
		codigos[i] = res["qr_code"]
	})
	for _, c := range codigos {
		if c == nil || c != codigos[0] {
			t.Fatalf("mais de um PIX: %v", codigos)
		}
	}
	pgs := l.pagamentos(pedido)
	if len(pgs) != 1 {
		t.Fatalf("%d pagamentos", len(pgs))
	}

	id := pgs[0].MpPaymentID
	l.aplicar(id, "approve")
	paralelo(12, func(i int) {
		if i%2 == 0 {
			l.webhook("type=payment&data.id="+id, "", id)
		} else {
			l.cliente.pedir("GET", rota(pedido, ""), nil)
		}
	})
	if s := statusNoBanco(t, pedido); s != "pago" {
		t.Fatalf("status %s", s)
	}
}

func TestPainelECSV(t *testing.T) {
	l := novaLoja(t, true, map[string]any{"titulo": "=cmd()"})
	a := l.comprar(l.fotos[0])
	l.pagarCartao(a, "aprovar")
	l.comprar(l.fotos[1]) // pendente
	// Pedido antigo, sem detalhes do pagamento: 23h de 31/01 em Brasília.
	antigo := inserirPedido(t, l.cliente.id, l.album, l.fotos[2])
	if _, err := db.GetDB().Exec(`UPDATE pedidos SET criado_em = '2024-02-01 02:00:00' WHERE id = $1`, antigo); err != nil {
		t.Fatal(err)
	}

	res := l.fotografo.esperar(200, "GET", "/api/sales", nil)
	r := res["resumo"].(map[string]any)
	quer := map[string]any{"TotalBruto": "20.00", "TotalTaxas": "0.50", "TotalLiquido": "9.50", "TotalPendente": "10.00",
		"TicketMedio": "10.00", "TotalSemTaxa": "10.00", "PedidosSemTaxa": 1.0, "PedidosPagos": 2.0}
	for k, v := range quer {
		if r[k] != v {
			t.Errorf("%s = %v, esperado %v", k, r[k], v)
		}
	}
	jan := l.fotografo.esperar(200, "GET", "/api/sales?de=2024-01-31&ate=2024-01-31", nil)
	if jan["total"].(float64) != 1 || jan["por_mes"].([]any)[0].(map[string]any)["Mes"] != "2024-01" {
		t.Errorf("fuso de Brasília: %v", jan["por_mes"])
	}
	l.cliente.esperar(403, "GET", "/api/sales", nil)
	outro := cadastrar(t, "fotografo")
	outro.esperar(403, "GET", fmt.Sprintf("/api/sales/%d", a), nil)

	rq := httptest.NewRequest("GET", "/api/sales/export?status=pago", nil)
	rq.AddCookie(l.fotografo.cookie)
	w := httptest.NewRecorder()
	server.New().ServeHTTP(w, rq)
	csv := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(csv, "\xEF\xBB\xBFPedido;") || !strings.Contains(csv, ";'=cmd();") ||
		!strings.Contains(csv, ";10,00;0,50;9,50;0,00") || !strings.Contains(csv, ";10,00;;;0,00") || !strings.Contains(csv, "31/01/2024 23:00") {
		t.Errorf("CSV (%d): %s", w.Code, csv)
	}
}

// Um 404 momentâneo do gateway não descarta um PIX que ainda pode ser pago.
func TestPixValidoNaoEDescartadoPor404(t *testing.T) {
	l := novaLoja(t, false, nil)
	pedido := l.comprar(l.fotos[0])
	l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)
	id := l.pagamentos(pedido)[0].MpPaymentID
	ctx := context.Background()
	if err := db.GetQueries().DescartarPagamentoPendente(ctx, id); err != nil {
		t.Fatal(err)
	}
	if s := l.pagamentos(pedido)[0].Status; s != "pending" {
		t.Fatalf("PIX válido descartado: %s", s)
	}
	if _, err := db.GetDB().Exec(`UPDATE pagamentos SET expira_em = NOW() - INTERVAL '1 minute' WHERE mp_payment_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := db.GetQueries().DescartarPagamentoPendente(ctx, id); err != nil {
		t.Fatal(err)
	}
	if s := l.pagamentos(pedido)[0].Status; s != "cancelled" {
		t.Fatalf("PIX vencido continua: %s", s)
	}
}
