package handler_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	"github.com/FelippeRibeiro/go-gallery/internal/server"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/bcrypt"
)

// Testes de contas, convites e álbuns pela API completa. Precisam de um banco
// com as migrations aplicadas, indicado em TEST_DB_URL.

var (
	conectar sync.Once
	erroBD   error
	contador atomic.Int64
)

func exigirBanco(t *testing.T) {
	t.Helper()
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL não definida")
	}
	conectar.Do(func() {
		os.Setenv("DB_URL", url)
		erroBD = db.Init()
		if erroBD == nil { // os testes daqui usam uma conta só; os do SaaS trocam o modo
			_, _, erroBD = plataforma.Alterar(context.Background(), []byte(`{"modo":"unico"}`))
		}
	})
	if erroBD != nil {
		t.Fatal(erroBD)
	}
}

// navegador simula um cliente com cookies e IP próprios.
type navegador struct {
	t      *testing.T
	api    http.Handler
	ip     string
	cookie *http.Cookie
	id     int64
	email  string
}

func novoNavegador(t *testing.T) *navegador {
	n := contador.Add(1)
	return &navegador{t: t, api: server.New(), ip: fmt.Sprintf("10.9.%d.%d:1000", n/250, n%250+1)}
}

func (n *navegador) enviar(r *http.Request) (int, map[string]any) {
	n.t.Helper()
	r.RemoteAddr = n.ip
	if n.cookie != nil {
		r.AddCookie(n.cookie)
	}
	w := httptest.NewRecorder()
	n.api.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.Name == "token" && c.Value != "" {
			n.cookie = c
		}
	}
	var corpo map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &corpo)
	return w.Code, corpo
}

func (n *navegador) pedir(metodo, rota string, corpo any) (int, map[string]any) {
	n.t.Helper()
	b, _ := json.Marshal(corpo)
	r := httptest.NewRequest(metodo, rota, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	return n.enviar(r)
}

func (n *navegador) esperar(status int, metodo, rota string, corpo any) map[string]any {
	n.t.Helper()
	s, res := n.pedir(metodo, rota, corpo)
	if s != status {
		n.t.Fatalf("%s %s: status %d, esperado %d — %v", metodo, rota, s, status, res)
	}
	return res
}

func emailNovo(prefixo string) string { return prefixo + "-" + uuid.NewString()[:8] + "@teste.local" }

const senhaPadrao = "senha-secreta"

func cadastrar(t *testing.T, tipo string) *navegador {
	t.Helper()
	n := novoNavegador(t)
	n.email = emailNovo(tipo)
	// Com o cadastro de fotógrafos fechado (produto único), a conta vira fotógrafo no banco.
	pedido := tipo
	if tipo == "fotografo" && !plataforma.Atual(context.Background()).SaaS() {
		pedido = "cliente"
	}
	res := n.esperar(201, "POST", "/api/auth/register", map[string]any{"nome": "Teste", "email": n.email, "senha": senhaPadrao, "tipo": pedido})
	n.id = int64(res["user"].(map[string]any)["id"].(float64))
	if pedido != tipo {
		executarSQL(t, `UPDATE usuarios SET tipo = $2::usuario_tipo WHERE id = $1`, n.id, tipo)
		n.esperar(200, "POST", "/api/auth/login", map[string]any{"email": n.email, "senha": senhaPadrao})
	}
	return n
}

func (n *navegador) criarAlbum(extra map[string]any) int64 {
	n.t.Helper()
	dados := map[string]any{"titulo": "Álbum", "data_evento": "2026-05-10", "valor_unitario_fotografia": "10,00"}
	for k, v := range extra {
		dados[k] = v
	}
	return int64(n.esperar(201, "POST", "/api/albums", dados)["ID"].(float64))
}

// convidar cria o convite e devolve o token contido no link.
func (n *navegador) convidar(album int64, email string) string {
	n.t.Helper()
	link := n.esperar(201, "POST", fmt.Sprintf("/api/albums/%d/invite", album), map[string]any{"email": email})["link"].(string)
	_, token, ok := strings.Cut(link, "token=")
	if !ok {
		n.t.Fatalf("link sem token: %s", link)
	}
	return token
}

func inserirFoto(t *testing.T, album, fotografo int64) (id int64) {
	t.Helper()
	err := db.GetDB().QueryRow(`INSERT INTO fotografias (url_alta, url_baixa, id_fotografo, id_album, valor_unitario)
		VALUES ('albums/0/original-segredo.jpg', 'albums/0/preview-x.jpg', $1, $2, 10) RETURNING id`, fotografo, album).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func inserirPedido(t *testing.T, cliente, album, foto int64) (id int64) {
	t.Helper()
	if err := db.GetDB().QueryRow(`INSERT INTO pedidos (id_cliente, id_album, status, valor_total) VALUES ($1, $2, 'pago', 10) RETURNING id`,
		cliente, album).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetDB().Exec(`INSERT INTO pedidos_fotos (id_pedido, id_fotografia, valor_unitario) VALUES ($1, $2, 10)`, id, foto); err != nil {
		t.Fatal(err)
	}
	return id
}

// ─── Convites ─────────────────────────────────────────────────────────────────

func TestConviteNaoDaAcessoAContaExistente(t *testing.T) {
	exigirBanco(t)
	t.Setenv("SMTP_HOST", "")
	fotografo, vitima := cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	album := fotografo.criarAlbum(nil)
	token := fotografo.convidar(album, strings.ToUpper(vitima.email))

	// O fotógrafo conhece o link, mas não a senha da cliente.
	atacante := novoNavegador(t)
	for _, senha := range []string{"", "nova-senha-do-atacante"} {
		atacante.esperar(403, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "nome": "X", "senha": senha})
		if atacante.cookie != nil {
			t.Fatal("o convite abriu sessão na conta de outra pessoa")
		}
	}
	// Logado como outra pessoa também não basta.
	fotografo.esperar(403, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "nome": "X", "senha": "errada"})

	info := novoNavegador(t).esperar(200, "POST", "/api/auth/invite", map[string]any{"token": token})
	if info["conta_existente"] != true || info["ja_autenticado"] != false {
		t.Fatalf("informações do convite: %v", info)
	}

	// A dona da conta aceita com a própria senha.
	dona := novoNavegador(t)
	res := dona.esperar(200, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "senha": senhaPadrao})
	if int64(res["user"].(map[string]any)["id"].(float64)) != vitima.id {
		t.Fatalf("entrou na conta errada: %v", res)
	}
	dona.esperar(200, "GET", fmt.Sprintf("/api/albums/%d", album), nil)
	dona.esperar(410, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "senha": senhaPadrao})
}

func TestConviteAceitoComSessaoAberta(t *testing.T) {
	exigirBanco(t)
	fotografo, cliente := cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	token := fotografo.convidar(fotografo.criarAlbum(nil), cliente.email)
	if info := cliente.esperar(200, "POST", "/api/auth/invite", map[string]any{"token": token}); info["ja_autenticado"] != true {
		t.Fatalf("informações do convite: %v", info)
	}
	cliente.esperar(200, "POST", "/api/auth/accept-invite", map[string]any{"token": token})
}

func TestConviteCriaContaDeCliente(t *testing.T) {
	exigirBanco(t)
	fotografo := cadastrar(t, "fotografo")
	token := fotografo.convidar(fotografo.criarAlbum(nil), emailNovo("Novo"))
	n := novoNavegador(t)
	n.esperar(400, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "nome": "Novo", "senha": "123"})
	res := n.esperar(200, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "nome": "Novo", "senha": senhaPadrao})
	if res["user"].(map[string]any)["tipo"] != "cliente" {
		t.Fatalf("tipo inesperado: %v", res)
	}
	n.esperar(404, "POST", "/api/auth/invite", map[string]any{"token": "inexistente"})
}

func TestConviteUsadoUmaUnicaVezEmParalelo(t *testing.T) {
	exigirBanco(t)
	fotografo := cadastrar(t, "fotografo")
	token := fotografo.convidar(fotografo.criarAlbum(nil), emailNovo("corrida"))
	var aceitos atomic.Int64
	var wg sync.WaitGroup
	for range 6 {
		n := novoNavegador(t)
		wg.Go(func() {
			if s, _ := n.pedir("POST", "/api/auth/accept-invite", map[string]any{"token": token, "nome": "N", "senha": senhaPadrao}); s == 200 {
				aceitos.Add(1)
			}
		})
	}
	wg.Wait()
	if aceitos.Load() != 1 {
		t.Fatalf("convite aceito %d vezes", aceitos.Load())
	}
}

func TestListaDeConvitesNaoExpoeToken(t *testing.T) {
	exigirBanco(t)
	fotografo := cadastrar(t, "fotografo")
	album := fotografo.criarAlbum(nil)
	token := fotografo.convidar(album, emailNovo("cliente"))
	res := fotografo.esperar(200, "GET", fmt.Sprintf("/api/albums/%d/invites", album), nil)
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), token) || strings.Contains(string(b), "Token") {
		t.Fatalf("a listagem expõe o token: %s", b)
	}
	if len(res["convites"].([]any)) != 1 {
		t.Fatalf("convite ausente da listagem: %s", b)
	}
}

func TestAceiteLimitaTentativasDeSenha(t *testing.T) {
	exigirBanco(t)
	fotografo, vitima := cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	token := fotografo.convidar(fotografo.criarAlbum(nil), vitima.email)
	for range 10 {
		novoNavegador(t).esperar(403, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "senha": "chute"})
	}
	// Trocar de IP não ajuda: o limite é por conta.
	novoNavegador(t).esperar(429, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "senha": "chute"})
}

// ─── Contas ───────────────────────────────────────────────────────────────────

func TestCadastroEscolheTipo(t *testing.T) {
	exigirBanco(t)
	n := novoNavegador(t)
	base := func(tipo string) map[string]any {
		return map[string]any{"nome": "N", "email": emailNovo("t"), "senha": senhaPadrao, "tipo": tipo}
	}
	n.esperar(400, "POST", "/api/auth/register", base("admin"))
	res := n.esperar(201, "POST", "/api/auth/register", base("cliente"))
	if res["user"].(map[string]any)["tipo"] != "cliente" {
		t.Fatalf("tipo inesperado: %v", res)
	}
	n.esperar(403, "POST", "/api/albums", map[string]any{"titulo": "A", "data_evento": "2026-01-01"})
}

func TestLoginIgnoraCaixaDoEmailSemBloquearContasAntigas(t *testing.T) {
	exigirBanco(t)
	hash := func(s string) string {
		h, _ := bcrypt.GenerateFromPassword([]byte(s), bcrypt.MinCost)
		return string(h)
	}
	misto := "Maria." + uuid.NewString()[:8] + "@Teste.Local"
	inserir := func(email, senha string) (id int64) {
		if err := db.GetDB().QueryRow(`INSERT INTO usuarios (nome, email, senha_hash, ativo, tipo) VALUES ('M', $1, $2, TRUE, 'cliente') RETURNING id`,
			email, hash(senha)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	entrar := func(email, senha string, id int64) {
		t.Helper()
		res := novoNavegador(t).esperar(200, "POST", "/api/auth/login", map[string]any{"email": email, "senha": senha})
		if got := int64(res["user"].(map[string]any)["id"].(float64)); got != id {
			t.Fatalf("login em %s entrou na conta %d, esperado %d", email, got, id)
		}
	}
	antiga := inserir(misto, "senha-a")
	entrar(misto, "senha-a", antiga)
	entrar(" "+strings.ToLower(misto), "senha-a", antiga)
	novoNavegador(t).esperar(409, "POST", "/api/auth/register", map[string]any{"nome": "N", "email": strings.ToLower(misto), "senha": senhaPadrao})

	// Duas contas antigas que diferem só pela caixa continuam acessíveis.
	outra := inserir(strings.ToLower(misto), "senha-b")
	entrar(misto, "senha-a", antiga)
	entrar(misto, "senha-b", outra)
	entrar(strings.ToLower(misto), "senha-b", outra)
}

func TestTrocaDeSenhaExigeSenhaAtual(t *testing.T) {
	exigirBanco(t)
	n := cadastrar(t, "cliente")
	n.esperar(403, "POST", "/api/profile/password", map[string]any{"senha_atual": "errada", "nova_senha": "outra-senha"})
	n.esperar(204, "POST", "/api/profile/password", map[string]any{"senha_atual": senhaPadrao, "nova_senha": "outra-senha"})
	novoNavegador(t).esperar(401, "POST", "/api/auth/login", map[string]any{"email": n.email, "senha": senhaPadrao})
	novoNavegador(t).esperar(200, "POST", "/api/auth/login", map[string]any{"email": n.email, "senha": "outra-senha"})
	novoNavegador(t).esperar(401, "POST", "/api/profile/password", map[string]any{"senha_atual": "outra-senha", "nova_senha": senhaPadrao})
}

func TestTrocaDeSenhaEncerraOutrasSessoes(t *testing.T) {
	exigirBanco(t)
	n := cadastrar(t, "cliente")
	outro := novoNavegador(t)
	outro.esperar(200, "POST", "/api/auth/login", map[string]any{"email": n.email, "senha": senhaPadrao})
	outro.esperar(200, "GET", "/api/me", nil)
	n.esperar(204, "POST", "/api/profile/password", map[string]any{"senha_atual": senhaPadrao, "nova_senha": "outra-senha"})
	n.esperar(200, "GET", "/api/me", nil)
	outro.esperar(401, "GET", "/api/me", nil)
}

// smtpFalso aceita e-mails localmente e entrega cada mensagem no canal.
func smtpFalso(t *testing.T) <-chan string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	_, porta, _ := net.SplitHostPort(l.Addr().String())
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", porta)
	t.Setenv("SMTP_USER", "")
	t.Setenv("SMTP_FROM", "Go Gallery <nao-responda@teste.local>")
	mensagens := make(chan string, 10)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				fmt.Fprint(conn, "220 teste\r\n")
				in := bufio.NewReader(conn)
				var corpo strings.Builder
				emDados := false
				for {
					linha, err := in.ReadString('\n')
					if err != nil {
						return
					}
					switch {
					case emDados && linha == ".\r\n":
						emDados = false
						mensagens <- corpo.String()
						fmt.Fprint(conn, "250 ok\r\n")
					case emDados:
						corpo.WriteString(linha)
					case strings.HasPrefix(linha, "DATA"):
						emDados = true
						fmt.Fprint(conn, "354 envie\r\n")
					case strings.HasPrefix(linha, "QUIT"):
						fmt.Fprint(conn, "221 tchau\r\n")
						return
					default:
						fmt.Fprint(conn, "250 ok\r\n")
					}
				}
			}()
		}
	}()
	return mensagens
}

var tokenNoEmail = regexp.MustCompile(`reset-password\?token=([A-Za-z0-9_-]+)`)

func TestRedefinicaoDeSenha(t *testing.T) {
	exigirBanco(t)
	mensagens := smtpFalso(t)
	n := cadastrar(t, "cliente")

	pedirToken := func() string {
		t.Helper()
		novoNavegador(t).esperar(202, "POST", "/api/auth/forgot-password", map[string]any{"email": strings.ToUpper(n.email)})
		select {
		case m := <-mensagens:
			if !strings.Contains(m, "To: <"+n.email+">") {
				t.Fatalf("destinatário errado:\n%s", m)
			}
			return tokenNoEmail.FindStringSubmatch(m)[1]
		case <-time.After(10 * time.Second):
			t.Fatal("nenhum e-mail enviado")
			return ""
		}
	}
	redefinir := func(status int, token, senha string) {
		t.Helper()
		novoNavegador(t).esperar(status, "POST", "/api/auth/reset-password", map[string]any{"token": token, "senha": senha})
	}

	antigo, novo := pedirToken(), pedirToken()
	var gravados int
	if err := db.GetDB().QueryRow(`SELECT COUNT(*) FROM tokens_redefinicao_senha WHERE token_hash IN ($1, $2)`, antigo, novo).Scan(&gravados); err != nil || gravados != 0 {
		t.Fatalf("token gravado sem hash (%d, %v)", gravados, err)
	}
	redefinir(410, antigo, "senha-nova-1") // um pedido novo invalida o anterior
	redefinir(400, novo, "123")            // senha fraca não gasta o token
	redefinir(204, novo, "senha-nova-1")
	redefinir(410, novo, "senha-nova-2") // uso único
	novoNavegador(t).esperar(200, "POST", "/api/auth/login", map[string]any{"email": n.email, "senha": "senha-nova-1"})

	expirado := pedirToken()
	if _, err := db.GetDB().Exec(`UPDATE tokens_redefinicao_senha SET expires_at = NOW() - INTERVAL '1 minute' WHERE id_usuario = $1`, n.id); err != nil {
		t.Fatal(err)
	}
	redefinir(410, expirado, "senha-nova-3")

	// Mesma resposta para e-mail sem conta, e o mesmo limite.
	sConta, rConta := novoNavegador(t).pedir("POST", "/api/auth/forgot-password", map[string]any{"email": n.email})
	desconhecido := emailNovo("ninguem")
	for range 3 {
		s, r := novoNavegador(t).pedir("POST", "/api/auth/forgot-password", map[string]any{"email": desconhecido})
		if s != 202 || (sConta == 202 && fmt.Sprint(r) != fmt.Sprint(rConta)) {
			t.Fatalf("resposta revela se há conta: %d %v / %d %v", s, r, sConta, rConta)
		}
	}
	novoNavegador(t).esperar(429, "POST", "/api/auth/forgot-password", map[string]any{"email": desconhecido})
	select {
	case m := <-mensagens:
		if !strings.Contains(m, n.email) {
			t.Fatalf("e-mail enviado para endereço sem conta:\n%s", m)
		}
	case <-time.After(300 * time.Millisecond):
	}
}

// ─── Álbuns ───────────────────────────────────────────────────────────────────

func TestCriarAlbumValidaEntrada(t *testing.T) {
	exigirBanco(t)
	f := cadastrar(t, "fotografo")
	for nome, extra := range map[string]map[string]any{
		"preço negativo":  {"valor_unitario_fotografia": "-5"},
		"preço absurdo":   {"valor_album": "99999999"},
		"preço em float":  {"valor_album": "1e3"},
		"título vazio":    {"titulo": "   "},
		"título longo":    {"titulo": strings.Repeat("a", 121)},
		"descrição longa": {"descricao": strings.Repeat("a", 2001)},
		"data inválida":   {"data_evento": "2026-02-30"},
		"data absurda":    {"data_evento": "9999-01-01"},
	} {
		dados := map[string]any{"titulo": "A", "data_evento": "2026-05-10"}
		for k, v := range extra {
			dados[k] = v
		}
		if s, res := f.pedir("POST", "/api/albums", dados); s != 400 {
			t.Errorf("%s: status %d %v", nome, s, res)
		}
	}
}

func TestEditarAlbum(t *testing.T) {
	exigirBanco(t)
	f, outro, cliente := cadastrar(t, "fotografo"), cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	album := f.criarAlbum(nil)
	foto := inserirFoto(t, album, f.id)
	rota := fmt.Sprintf("/api/albums/%d", album)

	outro.esperar(403, "PATCH", rota, map[string]any{"titulo": "Invadido"})
	res := f.esperar(200, "PATCH", rota, map[string]any{"titulo": " Novo título ", "valor_unitario_fotografia": "25,5"})
	if res["Titulo"] != "Novo título" || res["ValorUnitarioFotografia"] != "25.50" || !strings.HasPrefix(res["DataEvento"].(string), "2026-05-10") {
		t.Fatalf("edição incorreta: %v", res)
	}
	var preco string
	if err := db.GetDB().QueryRow(`SELECT valor_unitario FROM fotografias WHERE id = $1`, foto).Scan(&preco); err != nil || preco != "25.50" {
		t.Fatalf("preço da foto existente: %s, %v", preco, err)
	}

	// A visibilidade só muda quando é enviada.
	for _, c := range []struct {
		corpo   map[string]any
		publico bool
	}{{map[string]any{"publico": true}, true}, {map[string]any{"titulo": "Outro"}, true}, {map[string]any{"publico": false}, false}} {
		if res := f.esperar(200, "PATCH", rota, c.corpo); res["Publico"] != c.publico {
			t.Fatalf("visibilidade após %v: %v", c.corpo, res["Publico"])
		}
	}

	f.esperar(200, "PATCH", rota, map[string]any{"lote": true})
	f.esperar(200, "PATCH", rota, map[string]any{"lote": false})
	pedido := inserirPedido(t, cliente.id, album, foto)
	f.esperar(409, "PATCH", rota, map[string]any{"lote": true})
	f.esperar(200, "PATCH", rota, map[string]any{"lote": false, "valor_unitario_fotografia": "99"})
	if err := db.GetDB().QueryRow(`SELECT valor_unitario FROM pedidos_fotos WHERE id_pedido = $1`, pedido).Scan(&preco); err != nil || preco != "10.00" {
		t.Fatalf("o item do pedido mudou de preço: %s, %v", preco, err)
	}
}

func TestExcluirAlbumPreservaDados(t *testing.T) {
	exigirBanco(t)
	f, outro := cadastrar(t, "fotografo"), cadastrar(t, "fotografo")
	album := f.criarAlbum(nil)
	inserirFoto(t, album, f.id)
	token := f.convidar(album, emailNovo("c"))
	rota := fmt.Sprintf("/api/albums/%d", album)

	outro.esperar(403, "DELETE", rota, nil)
	f.esperar(204, "DELETE", rota, nil)
	f.esperar(404, "GET", rota, nil)
	f.esperar(404, "PATCH", rota, map[string]any{"titulo": "X"})
	novoNavegador(t).esperar(410, "POST", "/api/auth/accept-invite", map[string]any{"token": token, "nome": "N", "senha": senhaPadrao})

	a, err := db.GetQueries().ObterAlbumPorIDIncluindoInativo(context.Background(), album)
	if err != nil || a.Ativo || a.ID != album {
		t.Fatalf("álbum inativo: %+v, %v", a, err)
	}
	if n, _ := db.GetQueries().ContarFotografiasPorAlbum(context.Background(), album); n != 1 {
		t.Fatalf("fotos apagadas junto com o álbum (restaram %d)", n)
	}
}

func TestReordenarTudoOuNada(t *testing.T) {
	exigirBanco(t)
	f := cadastrar(t, "fotografo")
	album := f.criarAlbum(nil)
	a, b := inserirFoto(t, album, f.id), inserirFoto(t, album, f.id)
	alheia := inserirFoto(t, f.criarAlbum(nil), f.id)
	rota := fmt.Sprintf("/api/albums/%d/photos/reorder", album)

	f.esperar(204, "PUT", rota, map[string]any{"foto_ids": []int64{b, a}})
	f.esperar(409, "PUT", rota, map[string]any{"foto_ids": []int64{a, b, alheia}})
	f.esperar(400, "PUT", rota, map[string]any{"foto_ids": []int64{a, a}})
	fotos, err := db.GetQueries().ListarFotografiasPorAlbum(context.Background(), album)
	if err != nil || len(fotos) != 2 || fotos[0].ID != b {
		t.Fatalf("a ordem salva foi alterada por um pedido recusado: %+v, %v", fotos, err)
	}
}

func TestListarFotosUsaOPapelNoAlbum(t *testing.T) {
	exigirBanco(t)
	dono, visitante, cliente := cadastrar(t, "fotografo"), cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	album := dono.criarAlbum(map[string]any{"publico": true})
	inserirFoto(t, album, dono.id)
	rota := fmt.Sprintf("/api/albums/%d/photos", album)

	for _, n := range []*navegador{visitante, cliente} {
		b, _ := json.Marshal(n.esperar(200, "GET", rota+"?offset=-3", nil))
		if strings.Contains(string(b), "original-segredo") {
			t.Fatalf("visitante recebeu a chave do original: %s", b)
		}
	}
	b, _ := json.Marshal(dono.esperar(200, "GET", rota, nil))
	if !strings.Contains(string(b), "UrlAlta") {
		t.Fatalf("o dono deveria receber os originais: %s", b)
	}
	dono.esperar(200, "PATCH", fmt.Sprintf("/api/albums/%d/visibility", album), map[string]any{"publico": false})
	visitante.esperar(403, "GET", rota, nil)
}

// ─── Upload e eventos ─────────────────────────────────────────────────────────

// s3Falso registra os objetos e recusa os que contêm falharEm.
type s3Falso struct {
	mu       sync.Mutex
	objetos  map[string]bool
	usado    bool
	falharEm string
}

func (s *s3Falso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usado = true
	switch {
	case s.falharEm != "" && strings.Contains(r.URL.Path, s.falharEm) && r.Method == http.MethodPut:
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodPut:
		s.objetos[r.URL.Path] = true
	case r.Method == http.MethodDelete:
		delete(s.objetos, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *s3Falso) falhar(em string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.falharEm = em
}

func (n *navegador) enviarFoto(album int64) (int, map[string]any) {
	n.t.Helper()
	var foto, corpo bytes.Buffer
	if err := jpeg.Encode(&foto, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil); err != nil {
		n.t.Fatal(err)
	}
	form := multipart.NewWriter(&corpo)
	parte, _ := form.CreateFormFile("file", "foto.jpg")
	_, _ = parte.Write(foto.Bytes())
	form.Close()
	r := httptest.NewRequest("POST", fmt.Sprintf("/api/albums/%d/photos", album), &corpo)
	r.Header.Set("Content-Type", form.FormDataContentType())
	return n.enviar(r)
}

func TestUploadEventosELimpezaDoS3(t *testing.T) {
	exigirBanco(t)
	s3 := &s3Falso{objetos: map[string]bool{}}
	armazenamento := httptest.NewServer(s3)
	defer armazenamento.Close()
	t.Setenv("S3_ENDPOINT", armazenamento.URL)

	f, cliente := cadastrar(t, "fotografo"), cadastrar(t, "cliente")
	album := f.criarAlbum(map[string]any{"publico": true})

	// Cliente conectado à sala do álbum.
	srv := httptest.NewServer(server.New())
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws%s/ws/albums/%d", strings.TrimPrefix(srv.URL, "http"), album),
		http.Header{"Cookie": {cliente.cookie.Name + "=" + cliente.cookie.Value}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	proximoEvento := func() string {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		return string(msg)
	}

	status, foto := f.enviarFoto(album)
	s3.mu.Lock()
	usado := s3.usado
	s3.mu.Unlock()
	if !usado {
		t.Skip("o cliente S3 já foi inicializado por outro teste com outro endereço")
	}
	if status != 201 {
		t.Fatalf("upload: %d %v", status, foto)
	}
	if ev := proximoEvento(); !strings.Contains(ev, `"new_photo"`) || !strings.Contains(ev, "preview-") || strings.Contains(ev, "original") {
		t.Fatalf("evento de foto nova: %s", ev)
	}
	id := int64(foto["ID"].(float64))
	f.esperar(204, "DELETE", fmt.Sprintf("/api/albums/%d/photos/%d", album, id), nil)
	if ev := proximoEvento(); ev != fmt.Sprintf(`{"type":"photo_removed","data":{"id":%d}}`, id) {
		t.Fatalf("evento de remoção: %s", ev)
	}

	// Falha no segundo envio: o original já gravado precisa ser apagado.
	s3.falhar("preview-")
	if status, res := f.enviarFoto(album); status != 500 {
		t.Fatalf("upload deveria falhar: %d %v", status, res)
	}
	s3.mu.Lock()
	defer s3.mu.Unlock()
	if len(s3.objetos) != 0 {
		t.Fatalf("objetos órfãos no S3: %v", s3.objetos)
	}
}

func TestCorpoIncompletoNaoAlteraDados(t *testing.T) {
	exigirBanco(t)
	f := cadastrar(t, "fotografo")
	album := f.criarAlbum(map[string]any{"publico": true})
	f.esperar(204, "PATCH", "/api/profile", map[string]any{"bio": "minha bio"})
	f.esperar(400, "PATCH", "/api/profile", map[string]any{})
	f.esperar(400, "PATCH", fmt.Sprintf("/api/albums/%d/visibility", album), map[string]any{})
	novoNavegador(t).esperar(200, "GET", fmt.Sprintf("/api/public/albums/%d", album), nil)
	novoNavegador(t).esperar(400, "POST", "/api/auth/invite", map[string]any{"token": "\x00"})
	novoNavegador(t).esperar(400, "POST", "/api/auth/login", map[string]any{"email": "a\x00@b.c", "senha": "x"})
}

func TestAlteracaoDeOutroSiteRecusada(t *testing.T) {
	exigirBanco(t)
	f := cadastrar(t, "fotografo")
	for origem, status := range map[string]int{"https://malicioso.example": 403, "http://example.com": 204, "": 204} {
		r := httptest.NewRequest("PATCH", "http://example.com/api/profile", strings.NewReader(`{"bio":"x"}`))
		if origem != "" {
			r.Header.Set("Origin", origem)
		}
		if s, _ := f.enviar(r); s != status {
			t.Errorf("origem %q: %d, esperado %d", origem, s, status)
		}
	}
}

func TestTrocaDeSenhaDerrubaWebSocket(t *testing.T) {
	exigirBanco(t)
	f := cadastrar(t, "fotografo")
	album := f.criarAlbum(nil)
	srv := httptest.NewServer(server.New())
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws%s/ws/albums/%d", strings.TrimPrefix(srv.URL, "http"), album),
		http.Header{"Cookie": {f.cookie.Name + "=" + f.cookie.Value}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	f.esperar(204, "POST", "/api/profile/password", map[string]any{"senha_atual": senhaPadrao, "nova_senha": "outra-senha"})
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNoStatusReceived) {
		t.Fatalf("conexão continuou aberta: %v", err)
	}
}
