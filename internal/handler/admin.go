package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/email"
	"github.com/FelippeRibeiro/go-gallery/internal/facial"
	imgproc "github.com/FelippeRibeiro/go-gallery/internal/image"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
	"github.com/FelippeRibeiro/go-gallery/internal/ws"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// Painel do administrador e a configuração pública da plataforma.

// ConfigPublica é o que qualquer visitante pode saber da plataforma. Vai embutida
// no HTML, para a página já abrir com o nome e as cores certas.
type ConfigPublica struct {
	Modo               string `json:"modo"`
	Nome               string `json:"nome"`
	Descricao          string `json:"descricao"`
	EmailContato       string `json:"email_contato"`
	LogoURL            string `json:"logo_url"`
	TituloInicio       string `json:"titulo_inicio"`
	TextoInicio        string `json:"texto_inicio"`
	TextoLogin         string `json:"texto_login"`
	Rodape             string `json:"rodape"`
	TemTermos          bool   `json:"tem_termos"`
	TemPrivacidade     bool   `json:"tem_privacidade"`
	CadastroClientes   bool   `json:"cadastro_clientes"`
	CadastroFotografos bool   `json:"cadastro_fotografos"`
	BuscaFacial        bool   `json:"busca_facial"`
	TemaClaro          bool   `json:"tema_claro"`
	CSS                string `json:"css"`
}

func PublicarConfig(c plataforma.Config) ConfigPublica {
	tema := c.Tema()
	return ConfigPublica{
		Modo: c.Modo, Nome: c.Nome, Descricao: c.Descricao, EmailContato: c.EmailContato, LogoURL: s3client.PublicURL(c.Logo),
		TituloInicio: c.TituloInicio, TextoInicio: c.TextoInicio, TextoLogin: c.TextoLogin, Rodape: c.Rodape,
		TemTermos: c.Termos != "", TemPrivacidade: c.Privacidade != "",
		CadastroClientes: c.CadastroClientes, CadastroFotografos: c.SaaS() && c.CadastroFotografos,
		BuscaFacial: c.BuscaFacial && facial.Configurado(), TemaClaro: tema.Claro, CSS: tema.CSS(),
	}
}

// GET /api/config
func GetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, PublicarConfig(plataforma.Atual(r.Context())))
}

// GET /api/config/legal
func GetLegal(w http.ResponseWriter, r *http.Request) {
	c := plataforma.Atual(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"termos": c.Termos, "privacidade": c.Privacidade})
}

// SomenteAdmin restringe a rota a administradores.
func SomenteAdmin(next http.HandlerFunc) http.HandlerFunc {
	return middleware.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		if tipo, _ := r.Context().Value(middleware.UserTipoKey).(string); tipo != "admin" {
			writeError(w, http.StatusForbidden, "acesso restrito ao administrador")
			return
		}
		next(w, r)
	})
}

// auditar registra o que o administrador fez. A ação já aconteceu: uma falha
// aqui só vai para o log.
func auditar(r *http.Request, acao, detalhe string) {
	admin := r.Context().Value(middleware.UserIDKey).(int64)
	if _, err := db.GetDB().ExecContext(context.WithoutCancel(r.Context()),
		`INSERT INTO admin_auditoria (id_admin, acao, detalhe) VALUES ($1, $2, $3)`, admin, acao, detalhe); err != nil {
		log.Printf("[WARN] auditoria não gravada (%s: %s): %v", acao, detalhe, err)
	}
}

// ─── Resumo ───────────────────────────────────────────────────────────────────

// GET /api/admin/summary
func AdminSummary(w http.ResponseWriter, r *http.Request) {
	var s struct {
		Fotografos    int64  `json:"fotografos"`
		Clientes      int64  `json:"clientes"`
		Albuns        int64  `json:"albuns"`
		Fotos         int64  `json:"fotos"`
		Bytes         int64  `json:"bytes"`
		Conectados    int64  `json:"fotografos_conectados"`
		Vendas30      string `json:"vendas_30_dias"`
		Pedidos30     int64  `json:"pedidos_30_dias"`
		Comissao30    string `json:"comissao_30_dias"`
		Comissao      string `json:"comissao_total"`
		Assinantes    int64  `json:"assinantes"`
		ReceitaMensal string `json:"receita_mensal"`
	}
	err := db.GetDB().QueryRowContext(r.Context(), `SELECT
		(SELECT COUNT(*) FROM usuarios WHERE tipo = 'fotografo' AND ativo),
		(SELECT COUNT(*) FROM usuarios WHERE tipo = 'cliente' AND ativo),
		(SELECT COUNT(*) FROM albuns WHERE ativo),
		(SELECT COUNT(*) FROM fotografias WHERE ativo),
		(SELECT COALESCE(SUM(tamanho), 0)::bigint FROM fotografias),
		(SELECT COUNT(*) FROM contas_mp WHERE ativa AND erro = ''),
		COALESCE(SUM(p.valor_total) FILTER (WHERE p.pago_em > NOW() - INTERVAL '30 days'), 0)::numeric(12,2)::text,
		COUNT(*) FILTER (WHERE p.pago_em > NOW() - INTERVAL '30 days'),
		COALESCE(SUM(p.taxa_plataforma) FILTER (WHERE p.pago_em > NOW() - INTERVAL '30 days'), 0)::numeric(12,2)::text,
		COALESCE(SUM(p.taxa_plataforma), 0)::numeric(12,2)::text,
		(SELECT COUNT(*) FROM assinaturas WHERE status = 'authorized'),
		(SELECT COALESCE(SUM(valor), 0)::numeric(12,2)::text FROM assinaturas WHERE status = 'authorized')
		FROM pedidos p WHERE p.status = 'pago'`).
		Scan(&s.Fotografos, &s.Clientes, &s.Albuns, &s.Fotos, &s.Bytes, &s.Conectados, &s.Vendas30, &s.Pedidos30,
			&s.Comissao30, &s.Comissao, &s.Assinantes, &s.ReceitaMensal)
	if err != nil {
		erroInterno(w, "erro ao carregar o resumo", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"numeros": s,
		// Só se está configurado; nunca os valores.
		"integracoes": map[string]bool{
			"pagamentos":  payment.Configured(),
			"modo_teste":  payment.IsTest(),
			"simulador":   payment.Simulado(),
			"split":       payment.OAuthConfigurado(),
			"webhook":     os.Getenv("MP_WEBHOOK_SECRET") != "",
			"email":       email.Configurado(),
			"rosto":       facial.Configurado(),
			"url_publica": payment.NotificationURL(apiBaseURL(), 0) != "",
		},
		"retorno_oauth": retornoConexao(),
		"webhook_url":   apiBaseURL() + "/api/webhooks/mercadopago",
	})
}

// ─── Configuração ─────────────────────────────────────────────────────────────

func responderConfig(w http.ResponseWriter, c plataforma.Config) {
	writeJSON(w, http.StatusOK, map[string]any{"config": c, "publica": PublicarConfig(c)})
}

// GET /api/admin/config
func AdminGetConfig(w http.ResponseWriter, r *http.Request) {
	responderConfig(w, plataforma.Atual(r.Context()))
}

// camposAlterados lista os nomes (não os valores) do que mudou.
func camposAlterados(a, b plataforma.Config) string {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	var nomes []string
	for i := range va.NumField() {
		if !reflect.DeepEqual(va.Field(i).Interface(), vb.Field(i).Interface()) {
			nomes = append(nomes, va.Type().Field(i).Tag.Get("json"))
		}
	}
	return strings.Join(nomes, ", ")
}

func erroConfig(w http.ResponseWriter, err error) {
	var v plataforma.ErroValidacao
	if errors.As(err, &v) {
		writeError(w, http.StatusBadRequest, v.Error())
		return
	}
	erroInterno(w, "erro ao salvar a configuração", err)
}

// PATCH /api/admin/config — altera só os campos enviados.
func AdminUpdateConfig(w http.ResponseWriter, r *http.Request) {
	corpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCorpoJSON))
	if err != nil || !json.Valid(corpo) {
		writeError(w, http.StatusBadRequest, "corpo inválido")
		return
	}
	antes, depois, err := plataforma.Alterar(r.Context(), corpo)
	if err != nil {
		erroConfig(w, err)
		return
	}
	if mudou := camposAlterados(antes, depois); mudou != "" {
		auditar(r, "configuração", mudou)
	}
	responderConfig(w, depois)
}

const maxLadoLogo = 600

// POST /api/admin/logo
func AdminUploadLogo(w http.ResponseWriter, r *http.Request) {
	data, _, _, err := readImageForm(w, r)
	if err != nil {
		return
	}
	img, ok := decodificarImagem(w, data)
	if !ok {
		return
	}
	// Reduz e regrava em PNG, que mantém a transparência e descarta os metadados.
	var pequena image.Image = img
	if b := img.Bounds(); b.Dx() > maxLadoLogo {
		pequena = imgproc.Resize(img, maxLadoLogo)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, pequena); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao processar o logotipo")
		return
	}
	key := "marca/logo-" + uuid.NewString() + ".png"
	if err := s3client.UploadPublic(r.Context(), key, buf.Bytes(), "image/png"); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao enviar o logotipo")
		return
	}
	antes, depois, err := plataforma.DefinirLogo(r.Context(), key)
	if err != nil {
		apagarObjetos(r.Context(), key)
		erroConfig(w, err)
		return
	}
	if antes.Logo != "" {
		apagarObjetos(r.Context(), antes.Logo)
	}
	auditar(r, "configuração", "logo")
	responderConfig(w, depois)
}

// DELETE /api/admin/logo
func AdminDeleteLogo(w http.ResponseWriter, r *http.Request) {
	antes, depois, err := plataforma.DefinirLogo(r.Context(), "")
	if err != nil {
		erroConfig(w, err)
		return
	}
	if antes.Logo != "" {
		apagarObjetos(r.Context(), antes.Logo)
		auditar(r, "configuração", "logo removido")
	}
	responderConfig(w, depois)
}

// ─── Usuários ─────────────────────────────────────────────────────────────────

const adminPorPagina = 50

func lerOffset(w http.ResponseWriter, r *http.Request) (int64, bool) {
	s := r.URL.Query().Get("offset")
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "offset inválido")
		return 0, false
	}
	return n, true
}

type usuarioAdmin struct {
	ID          int64      `json:"id"`
	Nome        string     `json:"nome"`
	Email       string     `json:"email"`
	Tipo        string     `json:"tipo"`
	Ativo       bool       `json:"ativo"`
	CriadoEm    time.Time  `json:"criado_em"`
	Albuns      int64      `json:"albuns"`
	Bytes       int64      `json:"bytes"`
	Conectado   bool       `json:"conectado"`
	Assinante   bool       `json:"assinante"`
	CortesiaAte *time.Time `json:"cortesia_ate"`
}

// GET /api/admin/users?busca=&tipo=&offset=
func AdminListUsers(w http.ResponseWriter, r *http.Request) {
	offset, ok := lerOffset(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	busca, tipo := strings.TrimSpace(q.Get("busca")), q.Get("tipo")
	if len(busca) > 200 || strings.ContainsRune(busca, 0) || (tipo != "" && tipo != "fotografo" && tipo != "cliente" && tipo != "admin") {
		writeError(w, http.StatusBadRequest, "filtro inválido")
		return
	}
	// A busca é texto comum: os curingas do LIKE são escapados.
	padrao := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(busca) + "%"
	rows, err := db.GetDB().QueryContext(r.Context(), `SELECT u.id, u.nome, u.email, u.tipo::text, u.ativo, u.criado_em,
			(SELECT COUNT(*) FROM albuns a WHERE a.id_fotografo = u.id AND a.ativo),
			(SELECT COALESCE(SUM(f.tamanho), 0)::bigint FROM fotografias f INNER JOIN albuns a ON a.id = f.id_album WHERE a.id_fotografo = u.id),
			EXISTS (SELECT 1 FROM contas_mp c WHERE c.id_usuario = u.id AND c.ativa AND c.erro = ''),
			EXISTS (SELECT 1 FROM assinaturas s WHERE s.id_usuario = u.id AND s.paga_ate > NOW()),
			u.premium_cortesia_ate, COUNT(*) OVER ()
		FROM usuarios u
		WHERE (u.nome ILIKE $1 OR u.email ILIKE $1) AND ($2 = '' OR u.tipo::text = $2)
		ORDER BY u.id DESC LIMIT $3 OFFSET $4`, padrao, tipo, adminPorPagina, offset)
	if err != nil {
		erroInterno(w, "erro ao listar usuários", err)
		return
	}
	defer rows.Close()
	lista, total := []usuarioAdmin{}, int64(0)
	for rows.Next() {
		var u usuarioAdmin
		var cortesia sql.NullTime
		if err := rows.Scan(&u.ID, &u.Nome, &u.Email, &u.Tipo, &u.Ativo, &u.CriadoEm, &u.Albuns, &u.Bytes, &u.Conectado, &u.Assinante, &cortesia, &total); err != nil {
			erroInterno(w, "erro ao listar usuários", err)
			return
		}
		u.CortesiaAte = ponteiro(cortesia)
		lista = append(lista, u)
	}
	if err := rows.Err(); err != nil {
		erroInterno(w, "erro ao listar usuários", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"usuarios": lista, "total": total})
}

// PATCH /api/admin/users/{id} — bloqueia, muda o tipo ou concede premium.
// Contas de administrador não são alteradas pelo painel.
func AdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	var req struct {
		Ativo *bool   `json:"ativo"`
		Tipo  *string `json:"tipo"`
		// Meses de premium sem cobrança a partir de hoje; 0 retira.
		CortesiaMeses *int `json:"cortesia_meses"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	if req.Ativo == nil && req.Tipo == nil && req.CortesiaMeses == nil {
		writeError(w, http.StatusBadRequest, "nada para alterar")
		return
	}
	if (req.Tipo != nil && *req.Tipo != "fotografo" && *req.Tipo != "cliente") ||
		(req.CortesiaMeses != nil && (*req.CortesiaMeses < 0 || *req.CortesiaMeses > 120)) {
		writeError(w, http.StatusBadRequest, "valor inválido")
		return
	}

	tx, err := db.GetDB().BeginTx(r.Context(), nil)
	if err != nil {
		erroInterno(w, "erro ao alterar usuário", err)
		return
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	var tipo string
	var albuns int64
	err = tx.QueryRowContext(r.Context(), `SELECT tipo::text, (SELECT COUNT(*) FROM albuns WHERE id_fotografo = usuarios.id AND ativo)
		FROM usuarios WHERE id = $1 FOR UPDATE`, id).Scan(&tipo, &albuns)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "usuário não encontrado")
		return
	}
	if err != nil {
		erroInterno(w, "erro ao alterar usuário", err)
		return
	}
	if tipo == "admin" {
		writeError(w, http.StatusForbidden, "contas de administrador não podem ser alteradas pelo painel")
		return
	}
	var feito []string
	executar := func(descricao, sqlTexto string, args ...any) bool {
		if _, err := tx.ExecContext(r.Context(), sqlTexto, args...); err != nil {
			erroInterno(w, "erro ao alterar usuário", err)
			return false
		}
		feito = append(feito, descricao)
		return true
	}
	if req.Tipo != nil && *req.Tipo != tipo {
		if *req.Tipo == "cliente" && albuns > 0 {
			writeError(w, http.StatusConflict, "este fotógrafo ainda tem álbuns — ele precisa excluí-los antes de virar cliente")
			return
		}
		if !executar("tipo: "+*req.Tipo, `UPDATE usuarios SET tipo = $2::usuario_tipo WHERE id = $1`, id, *req.Tipo) {
			return
		}
	}
	if req.CortesiaMeses != nil && !executar(fmt.Sprintf("premium de cortesia: %d meses", *req.CortesiaMeses),
		`UPDATE usuarios SET premium_cortesia_ate = CASE WHEN $2 = 0 THEN NULL ELSE NOW() + make_interval(months => $2) END WHERE id = $1`, id, *req.CortesiaMeses) {
		return
	}
	if req.Ativo != nil {
		descricao := "bloqueado"
		if *req.Ativo {
			descricao = "desbloqueado"
		}
		if !executar(descricao, `UPDATE usuarios SET ativo = $2 WHERE id = $1`, id, *req.Ativo) {
			return
		}
	}
	if err := tx.Commit(); err != nil {
		erroInterno(w, "erro ao alterar usuário", err)
		return
	}
	auditar(r, "usuário", fmt.Sprintf("#%d %s", id, strings.Join(feito, "; ")))

	aviso := ""
	if req.Ativo != nil && !*req.Ativo {
		ws.GetHub().FecharUsuario(id)
		// Quem não pode mais usar a plataforma não pode continuar pagando por ela.
		if a, err := plataforma.AssinaturaVigente(r.Context(), id); err == nil && a != nil && a.Status != "cancelled" {
			_, err := payment.CancelarAssinatura(r.Context(), a.PreapprovalID.String)
			if err == nil {
				err = sincronizarAssinatura(r.Context(), *a)
			}
			if err != nil {
				log.Printf("[WARN] assinatura %d de conta bloqueada não cancelada: %v", a.ID, err)
				aviso = "a conta foi bloqueada, mas a assinatura não foi cancelada — cancele no painel do Mercado Pago"
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"aviso": aviso})
}

// ─── Pedidos e auditoria ──────────────────────────────────────────────────────

// GET /api/admin/orders?offset=
func AdminListOrders(w http.ResponseWriter, r *http.Request) {
	offset, ok := lerOffset(w, r)
	if !ok {
		return
	}
	type pedidoAdmin struct {
		ID        int64     `json:"id"`
		Status    string    `json:"status"`
		Total     string    `json:"total"`
		Comissao  string    `json:"comissao"`
		Album     string    `json:"album"`
		Fotografo string    `json:"fotografo"`
		Cliente   string    `json:"cliente"`
		CriadoEm  time.Time `json:"criado_em"`
	}
	rows, err := db.GetDB().QueryContext(r.Context(), `SELECT p.id, p.status, p.valor_total::text, p.taxa_plataforma::text, a.titulo, f.nome, c.nome, p.criado_em,
			COUNT(*) OVER ()
		FROM pedidos p INNER JOIN albuns a ON a.id = p.id_album
		INNER JOIN usuarios f ON f.id = a.id_fotografo INNER JOIN usuarios c ON c.id = p.id_cliente
		ORDER BY p.id DESC LIMIT $1 OFFSET $2`, adminPorPagina, offset)
	if err != nil {
		erroInterno(w, "erro ao listar pedidos", err)
		return
	}
	defer rows.Close()
	lista, total := []pedidoAdmin{}, int64(0)
	for rows.Next() {
		var p pedidoAdmin
		if err := rows.Scan(&p.ID, &p.Status, &p.Total, &p.Comissao, &p.Album, &p.Fotografo, &p.Cliente, &p.CriadoEm, &total); err != nil {
			erroInterno(w, "erro ao listar pedidos", err)
			return
		}
		lista = append(lista, p)
	}
	if err := rows.Err(); err != nil {
		erroInterno(w, "erro ao listar pedidos", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pedidos": lista, "total": total})
}

// GET /api/admin/audit — as últimas ações dos administradores.
func AdminAudit(w http.ResponseWriter, r *http.Request) {
	type registro struct {
		Admin    string    `json:"admin"`
		Acao     string    `json:"acao"`
		Detalhe  string    `json:"detalhe"`
		CriadoEm time.Time `json:"criado_em"`
	}
	rows, err := db.GetDB().QueryContext(r.Context(), `SELECT u.nome, x.acao, x.detalhe, x.criado_em
		FROM admin_auditoria x INNER JOIN usuarios u ON u.id = x.id_admin ORDER BY x.id DESC LIMIT 100`)
	if err != nil {
		erroInterno(w, "erro ao listar o histórico", err)
		return
	}
	defer rows.Close()
	lista := []registro{}
	for rows.Next() {
		var x registro
		if err := rows.Scan(&x.Admin, &x.Acao, &x.Detalhe, &x.CriadoEm); err != nil {
			erroInterno(w, "erro ao listar o histórico", err)
			return
		}
		lista = append(lista, x)
	}
	if err := rows.Err(); err != nil {
		erroInterno(w, "erro ao listar o histórico", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registros": lista})
}

// ─── Primeira conta ───────────────────────────────────────────────────────────

const minSenhaAdmin = 12

// GarantirAdmin cria a conta definida em ADMIN_EMAIL e ADMIN_SENHA, se ela ainda
// não existir. Uma conta comum com o mesmo e-mail nunca é promovida: qualquer um
// poderia tê-la cadastrado antes.
func GarantirAdmin(ctx context.Context) error {
	if os.Getenv("ADMIN_EMAIL") == "" {
		return nil
	}
	endereco, err := validarEmail(os.Getenv("ADMIN_EMAIL"))
	if err != nil {
		return fmt.Errorf("ADMIN_EMAIL: %w", err)
	}
	var tipo string
	err = db.GetDB().QueryRowContext(ctx, `SELECT tipo::text FROM usuarios WHERE LOWER(BTRIM(email)) = $1 ORDER BY tipo = 'admin' DESC LIMIT 1`, endereco).Scan(&tipo)
	if err == nil {
		if tipo != "admin" {
			return errors.New("ADMIN_EMAIL já pertence a uma conta comum — use outro e-mail")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	senha := os.Getenv("ADMIN_SENHA")
	if len(senha) < minSenhaAdmin || len(senha) > maxSenhaBytes {
		return fmt.Errorf("ADMIN_SENHA precisa ter de %d a %d caracteres", minSenhaAdmin, maxSenhaBytes)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(senha), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err := db.GetDB().ExecContext(ctx, `INSERT INTO usuarios (nome, email, senha_hash, tipo, ativo) VALUES ('Administrador', $1, $2, 'admin', TRUE)`,
		endereco, string(hash)); err != nil && !db.ViolouUnicidade(err) {
		return err
	}
	log.Println("[INFO] conta de administrador criada a partir de ADMIN_EMAIL")
	return nil
}
