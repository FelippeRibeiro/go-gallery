package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/handler"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
)

// Testes do modo SaaS: split, planos, assinatura e painel do administrador.

func configurar(t *testing.T, dados string) {
	t.Helper()
	if _, _, err := plataforma.Alterar(context.Background(), []byte(dados)); err != nil {
		t.Fatal(err)
	}
}

const configSaaS = `{"modo":"saas","cadastro_fotografos":true,"cadastro_clientes":true,"premium_preco":4990,
	"gratis":{"max_albuns":1,"armazenamento_mb":1,"taxa_fixa":200,"taxa_percentual":0},
	"premium":{"max_albuns":0,"armazenamento_mb":10,"taxa_fixa":50,"taxa_percentual":100}}`

func usarSaaS(t *testing.T) {
	t.Helper()
	exigirBanco(t)
	configurar(t, configSaaS)
	t.Setenv("MP_CLIENT_ID", "123")
	t.Setenv("MP_CLIENT_SECRET", "segredo-do-app")
	t.Cleanup(func() { configurar(t, `{"modo":"unico"}`) })
}

func executarSQL(t *testing.T, texto string, args ...any) {
	t.Helper()
	if _, err := db.GetDB().Exec(texto, args...); err != nil {
		t.Fatal(err)
	}
}

// conectarMP passa pela autorização inteira com a conta indicada.
func (l *loja) conectarMP(n *navegador, conta int64) {
	l.t.Helper()
	u, err := url.Parse(n.esperar(200, "POST", "/api/mp/connect", nil)["url"].(string))
	if err != nil {
		l.t.Fatal(err)
	}
	if destino := voltarDoMP(n, u.Query().Get("state"), l.mp.Autorizar(conta)); !strings.HasSuffix(destino, "conexao=ok") {
		l.t.Fatalf("conexão: %s", destino)
	}
}

func voltarDoMP(n *navegador, state, codigo string) string {
	r := httptest.NewRequest("GET", "/api/mp/callback?"+url.Values{"state": {state}, "code": {codigo}}.Encode(), nil)
	r.RemoteAddr = n.ip
	if n.cookie != nil {
		r.AddCookie(n.cookie)
	}
	w := httptest.NewRecorder()
	n.api.ServeHTTP(w, r)
	return w.Header().Get("Location")
}

func (l *loja) pedido(id int64) db.Pedido {
	l.t.Helper()
	p, err := db.GetQueries().ObterPedidoPorID(context.Background(), id)
	if err != nil {
		l.t.Fatal(err)
	}
	return p
}

func TestSplitCaiNaContaDoFotografoComComissao(t *testing.T) {
	l := novaLoja(t, true, nil)
	usarSaaS(t)
	// Sem conta conectada, ninguém compra — nem cai na conta da plataforma.
	l.cliente.esperar(409, "POST", fmt.Sprintf("/api/albums/%d/orders", l.album), map[string]any{"foto_ids": l.fotos[:1]})
	if v := l.cliente.esperar(200, "GET", fmt.Sprintf("/api/albums/%d", l.album), nil)["venda_disponivel"]; v != false {
		t.Errorf("venda_disponivel = %v", v)
	}
	l.conectarMP(l.fotografo, 1001)

	// PIX confirmado por webhook, que precisa consultar com o token do fotógrafo.
	pix := l.comprar(l.fotos[0], l.fotos[1])
	l.cliente.esperar(200, "POST", rota(pix, "/pix"), nil)
	p := l.pedido(pix)
	if !p.IDContaMp.Valid || p.TaxaPlataforma != "2.00" {
		t.Fatalf("recebedor %+v, comissão %s", p.IDContaMp, p.TaxaPlataforma)
	}
	id := l.pagamentos(pix)[0].MpPaymentID
	l.aplicar(id, "approve")
	if s := statusNoBanco(t, pix); s != "pago" {
		t.Fatalf("PIX: %s", s)
	}
	// 20,00 − 0,20 do MP − 2,00 da plataforma.
	if pg := l.pagamentos(pix)[0]; pg.ValorTaxa.String != "2.20" || pg.ValorLiquido.String != "17.80" {
		t.Errorf("taxas: %+v", pg)
	}
	if v := l.fotografo.esperar(200, "GET", fmt.Sprintf("/api/sales/%d", pix), nil)["taxa_plataforma"]; v != "2.00" {
		t.Errorf("comissão na venda: %v", v)
	}
	l.aplicar(id, "refund")
	if s := statusNoBanco(t, pix); s != "estornado" {
		t.Fatalf("estorno: %s", s)
	}

	// Cartão, já no premium: 0,50 + 1% de 10,00.
	executarSQL(t, `UPDATE usuarios SET premium_cortesia_ate = NOW() + INTERVAL '1 day' WHERE id = $1`, l.fotografo.id)
	cartao := l.comprar(l.fotos[2])
	l.pagarCartao(cartao, "aprovar")
	if p := l.pedido(cartao); p.Status != "pago" || p.TaxaPlataforma != "0.60" {
		t.Errorf("cartão: %s, comissão %s", p.Status, p.TaxaPlataforma)
	}
}

func TestPagamentoDeOutraContaNaoQuitaPedido(t *testing.T) {
	l := novaLoja(t, true, nil)
	usarSaaS(t)
	l.conectarMP(l.fotografo, 2001)
	golpista := cadastrar(t, "fotografo")
	l.conectarMP(golpista, 2002)
	pedido := l.comprar(l.fotos[0])
	l.cliente.esperar(200, "POST", rota(pedido, "/pix"), nil)

	// O golpista cria, na conta dele, um pagamento com a referência do pedido alheio.
	var conta int64
	if err := db.GetDB().QueryRow(`SELECT id FROM contas_mp WHERE id_usuario = $1`, golpista.id).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	token, _, err := plataforma.TokenDaConta(context.Background(), conta)
	if err != nil {
		t.Fatal(err)
	}
	corpo := fmt.Sprintf(`{"transaction_amount":10.00,"payment_method_id":"pix","payer":{"email":"a@b.c"},"external_reference":%q}`, l.pedido(pedido).Referencia.String)
	r := httptest.NewRequest("POST", "/v1/payments", strings.NewReader(corpo))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-Idempotency-Key", "golpe")
	w := httptest.NewRecorder()
	l.mp.Handler().ServeHTTP(w, r)
	var pago struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pago); err != nil || pago.ID == 0 {
		t.Fatalf("simulador: %d %s", w.Code, w.Body)
	}
	id := fmt.Sprint(pago.ID)
	l.aplicar(id, "approve")
	for _, q := range []string{"", fmt.Sprintf("&conta=%d", conta)} {
		if c := l.webhook("type=payment&data.id="+id+q, `{"user_id":2002}`, id); c != 200 {
			t.Errorf("webhook %q: %d", q, c)
		}
	}
	if s := statusNoBanco(t, pedido); s != "pendente" {
		t.Fatalf("pagamento de outra conta mudou o pedido para %s", s)
	}
}

func TestTrocaDeContaBloqueiaPedidoAntigo(t *testing.T) {
	l := novaLoja(t, true, nil)
	usarSaaS(t)
	l.conectarMP(l.fotografo, 3001)
	antigo := l.comprar(l.fotos[0])
	l.cliente.esperar(200, "POST", rota(antigo, "/checkout"), nil)
	l.conectarMP(l.fotografo, 3002)
	l.cliente.esperar(409, "POST", rota(antigo, "/checkout"), nil)

	// O pedido novo não reaproveita o antigo, e o checkout antigo é encerrado na conta certa.
	novo := l.comprar(l.fotos[0])
	if novo == antigo {
		t.Fatal("pedido da conta antiga reaproveitado")
	}
	l.pagarCartao(novo, "aprovar")
	if s := statusNoBanco(t, novo); s != "pago" {
		t.Fatalf("pedido novo: %s", s)
	}
	l.fotografo.esperar(204, "DELETE", "/api/mp/connect", nil)
	l.cliente.esperar(409, "POST", fmt.Sprintf("/api/albums/%d/orders", l.album), map[string]any{"foto_ids": l.fotos[1:2]})
}

func TestConexaoExigeOMesmoUsuarioEValeUmaVez(t *testing.T) {
	l := novaLoja(t, false, nil)
	usarSaaS(t)
	outro := cadastrar(t, "fotografo")
	u, _ := url.Parse(l.fotografo.esperar(200, "POST", "/api/mp/connect", nil)["url"].(string))
	state := u.Query().Get("state")
	if d := voltarDoMP(outro, state, l.mp.Autorizar(1)); !strings.HasSuffix(d, "vencida") {
		t.Errorf("outro usuário: %s", d)
	}
	if d := voltarDoMP(novoNavegador(t), state, l.mp.Autorizar(1)); !strings.Contains(d, "/login") {
		t.Errorf("sem sessão: %s", d)
	}
	if d := voltarDoMP(l.fotografo, state, l.mp.Autorizar(1)); !strings.HasSuffix(d, "ok") {
		t.Errorf("dono: %s", d)
	}
	if d := voltarDoMP(l.fotografo, state, l.mp.Autorizar(2)); !strings.HasSuffix(d, "vencida") {
		t.Errorf("repetido: %s", d)
	}
	l.cliente.esperar(403, "POST", "/api/mp/connect", nil)

	// Os tokens não ficam legíveis no banco, e um vencido é renovado sozinho.
	var gravado []byte
	var id int64
	if err := db.GetDB().QueryRow(`UPDATE contas_mp SET expira_em = NOW() WHERE id_usuario = $1 RETURNING access_token, id`, l.fotografo.id).Scan(&gravado, &id); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(gravado), "SIM-VENDEDOR") {
		t.Error("token em texto puro")
	}
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := plataforma.TokenDaConta(context.Background(), id); err != nil {
				t.Errorf("renovação: %v", err)
			}
		}()
	}
	wg.Wait()
}

func TestLimitesDoPlanoGratuito(t *testing.T) {
	usarSaaS(t)
	f := cadastrar(t, "fotografo")
	dados := map[string]any{"titulo": "A", "data_evento": "2026-01-01"}

	// Criação simultânea não fura o limite de um álbum.
	var mu sync.Mutex
	criados := 0
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outra := *f
			if s, _ := outra.pedir("POST", "/api/albums", dados); s == 201 {
				mu.Lock()
				criados++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if criados != 1 {
		t.Fatalf("%d álbuns criados no plano gratuito", criados)
	}
	if res := f.esperar(402, "POST", "/api/albums", dados); res["limite_do_plano"] != true {
		t.Errorf("resposta: %v", res)
	}

	var album int64
	if err := db.GetDB().QueryRow(`SELECT id FROM albuns WHERE id_fotografo = $1`, f.id).Scan(&album); err != nil {
		t.Fatal(err)
	}
	inserirFoto(t, album, f.id)
	executarSQL(t, `UPDATE fotografias SET tamanho = 1048576 WHERE id_album = $1`, album)
	if s, res := f.enviarFoto(album); s != 402 {
		t.Errorf("envio com o armazenamento cheio: %d %v", s, res)
	}
	// Excluir o álbum libera a vaga, mas o espaço só depois da limpeza.
	f.esperar(204, "DELETE", fmt.Sprintf("/api/albums/%d", album), nil)
	f.esperar(201, "POST", "/api/albums", dados)
	uso := func() float64 {
		return f.esperar(200, "GET", "/api/plan", nil)["uso"].(map[string]any)["bytes"].(float64)
	}
	if uso() != 1048576 {
		t.Errorf("uso antes da limpeza: %v", uso())
	}
	handler.LimparExcluidos(context.Background(), time.Hour)
	if uso() != 1048576 {
		t.Error("limpeza antes do prazo")
	}
	executarSQL(t, `UPDATE albuns_excluidos SET excluido_em = NOW() - INTERVAL '2 hours' WHERE id_album = $1`, album)
	handler.LimparExcluidos(context.Background(), time.Hour)
	if uso() != 0 {
		t.Errorf("uso depois da limpeza: %v", uso())
	}
	// Premium não tem limite de álbuns.
	executarSQL(t, `UPDATE usuarios SET premium_cortesia_ate = NOW() + INTERVAL '1 day' WHERE id = $1`, f.id)
	f.esperar(201, "POST", "/api/albums", dados)
}

func TestLimpezaMantemFotosCompradas(t *testing.T) {
	exigirBanco(t)
	f, c := cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	album := f.criarAlbum(nil)
	pedida, livre := inserirFoto(t, album, f.id), inserirFoto(t, album, f.id)
	inserirPedido(t, c.id, album, pedida)
	f.esperar(204, "DELETE", fmt.Sprintf("/api/albums/%d", album), nil)
	handler.LimparExcluidos(context.Background(), -time.Minute)
	if _, err := db.GetQueries().ObterFotografiaPorID(context.Background(), pedida); err != nil {
		t.Errorf("foto de pedido apagada: %v", err)
	}
	if _, err := db.GetQueries().ObterFotografiaPorID(context.Background(), livre); err == nil {
		t.Error("foto sem pedido continua")
	}
}

func TestAssinaturaPremium(t *testing.T) {
	l := novaLoja(t, false, nil)
	usarSaaS(t)
	f := l.fotografo
	premium := func() bool {
		executarSQL(t, `UPDATE assinaturas SET consultada_em = NOW() - INTERVAL '1 minute' WHERE id_usuario = $1`, f.id)
		return f.esperar(200, "GET", "/api/plan", nil)["premium"].(bool)
	}
	assinar := func() string {
		link := f.esperar(200, "POST", "/api/plan/subscribe", map[string]any{"email": "a@b.com"})["init_point"].(string)
		return link[strings.LastIndex(link, "/")+1:]
	}
	esquecida, id := assinar(), assinar()
	if premium() {
		t.Fatal("premium sem autorizar a cobrança")
	}
	if err := l.mp.Cobrar(id, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !premium() {
		t.Fatal("cobrança feita e plano não liberado")
	}
	if err := l.mp.Cobrar(esquecida, time.Now()); err == nil {
		t.Error("a assinatura começada e abandonada ainda pode ser cobrada")
	}
	f.esperar(409, "POST", "/api/plan/subscribe", map[string]any{"email": "a@b.com"})

	// Cancelar mantém o mês pago; um mês sem cobrança derruba.
	f.esperar(204, "POST", "/api/plan/cancel", nil)
	if !premium() {
		t.Error("cancelar tirou o mês já pago")
	}
	f.esperar(409, "POST", "/api/plan/cancel", nil)

	id = assinar()
	if err := l.mp.Cobrar(id, time.Now().AddDate(0, -2, 0)); err != nil {
		t.Fatal(err)
	}
	executarSQL(t, `UPDATE assinaturas SET paga_ate = NOW() - INTERVAL '1 day' WHERE id_usuario = $1`, f.id)
	if premium() {
		t.Error("premium com a última cobrança há dois meses")
	}

	// O webhook também atualiza.
	if err := l.mp.Cobrar(id, time.Now()); err != nil {
		t.Fatal(err)
	}
	if c := l.webhook("type=subscription_preapproval&data.id="+id, `{}`, id); c != 200 {
		t.Errorf("webhook: %d", c)
	}
	if d, err := plataforma.DireitosDe(context.Background(), f.id); err != nil || !d.Premium {
		t.Errorf("depois do webhook: %+v %v", d, err)
	}
}

func administrador(t *testing.T) *navegador {
	t.Helper()
	exigirBanco(t)
	n := novoNavegador(t)
	n.email = emailNovo("admin")
	t.Setenv("ADMIN_EMAIL", n.email)
	t.Setenv("ADMIN_SENHA", "senha-longa-do-admin")
	if err := handler.GarantirAdmin(context.Background()); err != nil {
		t.Fatal(err)
	}
	n.id = int64(n.esperar(200, "POST", "/api/auth/login", map[string]any{"email": n.email, "senha": "senha-longa-do-admin"})["user"].(map[string]any)["id"].(float64))
	return n
}

func TestPainelSoParaAdmin(t *testing.T) {
	usarSaaS(t)
	f, c := cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	for _, r := range [][2]string{{"GET", "summary"}, {"GET", "config"}, {"PATCH", "config"}, {"POST", "logo"}, {"DELETE", "logo"},
		{"GET", "users"}, {"PATCH", fmt.Sprintf("users/%d", c.id)}, {"GET", "orders"}, {"GET", "audit"}} {
		for _, n := range []*navegador{f, c} {
			n.esperar(403, r[0], "/api/admin/"+r[1], map[string]any{"tipo": "admin"})
		}
		novoNavegador(t).esperar(401, r[0], "/api/admin/"+r[1], nil)
	}
	novoNavegador(t).esperar(400, "POST", "/api/auth/register", map[string]any{"nome": "X", "email": emailNovo("x"), "senha": senhaPadrao, "tipo": "admin"})

	// Uma conta comum com o e-mail do administrador não é promovida.
	t.Setenv("ADMIN_EMAIL", c.email)
	t.Setenv("ADMIN_SENHA", "senha-longa-do-admin")
	if err := handler.GarantirAdmin(context.Background()); err == nil {
		t.Error("conta comum aceita como administrador")
	}
	c.esperar(403, "GET", "/api/admin/summary", nil)
}

func TestAdminConfigura(t *testing.T) {
	usarSaaS(t)
	a := administrador(t)
	t.Cleanup(func() {
		configurar(t, `{"nome":"Go Gallery","rodape":"","cor_destaque":"#92bfd8","cor_fundo":"#131110"}`)
	})
	a.esperar(200, "PATCH", "/api/admin/config", map[string]any{"nome": "Fotos & <b>Cia</b>", "rodape": "linha 1\nlinha 2", "cor_destaque": "#7c2d12", "cor_fundo": "#ffffff"})
	pub := novoNavegador(t).esperar(200, "GET", "/api/config", nil)
	if pub["nome"] != "Fotos & <b>Cia</b>" || pub["tema_claro"] != true || !strings.Contains(pub["css"].(string), "--primary:") {
		t.Errorf("configuração pública: %v", pub)
	}
	for _, ruim := range []map[string]any{
		{"nome": ""}, {"modo": "outro"}, {"cor_destaque": "red;}body{display:none"}, {"cor_destaque": "#fefefe"}, {"cor_fundo": "#808080"},
		{"campo_novo": 1}, {"premium_preco": -1}, {"gratis": map[string]any{"taxa_percentual": 9000}}, {"email_contato": "x"}, {"nome": "a\nb"},
	} {
		a.esperar(400, "PATCH", "/api/admin/config", ruim)
	}
	// O logotipo só muda pelo envio de imagem.
	a.esperar(200, "PATCH", "/api/admin/config", map[string]any{"logo": "albums/1/original-x.jpg"})
	if u := novoNavegador(t).esperar(200, "GET", "/api/config", nil)["logo_url"]; u != "" {
		t.Errorf("logo trocado por texto: %v", u)
	}
	// Resumo, listas e histórico; nenhum segredo sai.
	res, _ := json.Marshal(a.esperar(200, "GET", "/api/admin/summary", nil))
	if strings.Contains(string(res), "segredo-do-app") {
		t.Error("segredo no resumo")
	}
	a.esperar(200, "GET", "/api/admin/orders", nil)
	if n := len(a.esperar(200, "GET", "/api/admin/audit", nil)["registros"].([]any)); n == 0 {
		t.Error("histórico vazio")
	}
}

func TestAdminModoUnicoFechaCadastroDeFotografos(t *testing.T) {
	usarSaaS(t)
	a, f := administrador(t), cadastrar(t, "fotografo")
	a.esperar(200, "PATCH", "/api/admin/config", map[string]any{"modo": "unico"})
	conta := map[string]any{"nome": "X", "email": emailNovo("x"), "senha": senhaPadrao, "tipo": "fotografo"}
	novoNavegador(t).esperar(403, "POST", "/api/auth/register", conta)
	f.esperar(404, "GET", "/api/plan", nil)
	for range 2 { // sem limites
		f.criarAlbum(nil)
		a.criarAlbum(nil)
	}
	a.esperar(200, "GET", "/api/sales", nil)
	a.esperar(200, "PATCH", "/api/admin/config", map[string]any{"cadastro_clientes": false})
	conta["tipo"] = "cliente"
	novoNavegador(t).esperar(403, "POST", "/api/auth/register", conta)
	a.esperar(200, "PATCH", "/api/admin/config", map[string]any{"cadastro_clientes": true})
}

func TestAdminBloqueiaUsuario(t *testing.T) {
	l := novaLoja(t, true, nil)
	usarSaaS(t)
	l.conectarMP(l.fotografo, 4001)
	a := administrador(t)
	usuario := fmt.Sprintf("/api/admin/users/%d", l.fotografo.id)
	a.esperar(200, "PATCH", usuario, map[string]any{"cortesia_meses": 1})
	if d, _ := plataforma.DireitosDe(context.Background(), l.fotografo.id); !d.Premium {
		t.Error("cortesia não aplicada")
	}
	pedido := l.comprar(l.fotos[0])
	a.esperar(409, "PATCH", usuario, map[string]any{"tipo": "cliente"})
	a.esperar(400, "PATCH", usuario, map[string]any{"tipo": "admin"})
	a.esperar(403, "PATCH", fmt.Sprintf("/api/admin/users/%d", a.id), map[string]any{"ativo": false})
	a.esperar(200, "PATCH", usuario, map[string]any{"ativo": false})

	l.fotografo.esperar(401, "GET", "/api/me", nil)
	novoNavegador(t).esperar(404, "GET", fmt.Sprintf("/api/public/albums/%d", l.album), nil)
	l.cliente.esperar(409, "POST", rota(pedido, "/pix"), nil)
	lista := a.esperar(200, "GET", "/api/admin/users?busca="+url.QueryEscape(l.fotografo.email), nil)["usuarios"].([]any)
	if len(lista) != 1 || lista[0].(map[string]any)["ativo"] != false {
		t.Errorf("lista: %v", lista)
	}
	if n := a.esperar(200, "GET", "/api/admin/users?busca=%25", nil)["total"]; n != 0.0 {
		t.Errorf("%% tratado como curinga: %v", n)
	}
	a.esperar(200, "PATCH", usuario, map[string]any{"ativo": true})
	l.fotografo.esperar(200, "GET", "/api/me", nil)
}
