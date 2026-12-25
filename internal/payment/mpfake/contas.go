package mpfake

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	"github.com/google/uuid"
)

// Contas de vendedores (OAuth e split) e assinaturas do simulador.

type preferencia struct {
	payment.PreferenceResponse
	coletor int64
}

const prefixoVendedor = "SIM-VENDEDOR-"

// coletor devolve a conta dona do token: 0 é a da plataforma. Como no Mercado
// Pago, uma conta não vê os pagamentos da outra.
func coletor(r *http.Request) int64 {
	t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	resto, ok := strings.CutPrefix(t, prefixoVendedor)
	if !ok {
		return 0
	}
	id, _, _ := strings.Cut(resto, "-")
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

func comissaoInvalida(comissao, total payment.Centavos, coletor int64) string {
	switch {
	case comissao == 0:
		return ""
	case coletor == 0:
		return "marketplace_fee needs a seller token"
	case comissao < 0 || comissao >= total:
		return "marketplace_fee invalid"
	}
	return ""
}

func (s *Servidor) novoCodigo(usuario int64) string {
	c := "SIM-" + uuid.NewString()
	s.mu.Lock()
	s.codigos[c] = usuario
	s.mu.Unlock()
	return c
}

var paginaOAuth = template.Must(template.Must(paginas.Clone()).Parse(`{{define "conteudo"}}<div class="cartao"><h1>Conectar conta simulada</h1>
<p>A plataforma quer receber vendas em nome desta conta fictícia.</p>
<p><a href="{{.Autorizar}}">Autorizar</a></p><p><a href="{{.Cancelar}}">Cancelar</a></p></div>{{end}}`))

func (s *Servidor) paginaAutorizacao(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	u, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || q.Get("client_id") == "" || q.Get("response_type") != "code" {
		http.Error(w, "autorização inválida", http.StatusBadRequest)
		return
	}
	// O mesmo client de teste gera sempre uma conta nova, como outro vendedor.
	usuario := time.Now().UnixNano() / 1000 % 1_000_000_000
	destino := func(k, v string) string {
		d := *u
		p := d.Query()
		p.Set(k, v)
		p.Set("state", q.Get("state"))
		d.RawQuery = p.Encode()
		return d.String()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = paginaOAuth.Execute(w, map[string]string{"Autorizar": destino("code", s.novoCodigo(usuario)), "Cancelar": destino("error", "access_denied")})
}

// Autorizar devolve um código para a conta indicada (para os testes).
func (s *Servidor) Autorizar(usuario int64) string { return s.novoCodigo(usuario) }

func (s *Servidor) token(w http.ResponseWriter, r *http.Request) {
	var req map[string]string
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		erro(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req["client_id"] == "" || req["client_secret"] == "" {
		erro(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	chave := req["code"]
	if req["grant_type"] == "refresh_token" {
		chave = req["refresh_token"]
	} else if req["redirect_uri"] == "" {
		erro(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	s.mu.Lock()
	usuario, ok := s.codigos[chave]
	delete(s.codigos, chave) // só vale uma vez
	s.mu.Unlock()
	if !ok {
		erro(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	responder(w, http.StatusOK, map[string]any{
		"access_token": fmt.Sprintf("%s%d-%s", prefixoVendedor, usuario, uuid.NewString()), "refresh_token": s.novoCodigo(usuario),
		"user_id": usuario, "expires_in": 15552000, "token_type": "bearer", "live_mode": false,
	})
}

// ─── Assinaturas ──────────────────────────────────────────────────────────────

func (s *Servidor) criarAssinatura(w http.ResponseWriter, r *http.Request) {
	var req payment.AssinaturaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		erro(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Reason == "" || len([]rune(req.Reason)) > 60 || req.BackURL == "" || !strings.Contains(req.PayerEmail, "@") ||
		req.Status != "pending" || req.AutoRecurring.TransactionAmount <= 0 {
		erro(w, http.StatusBadRequest, "invalid preapproval")
		return
	}
	id := strings.ReplaceAll(uuid.NewString(), "-", "")
	a := &payment.Assinatura{ID: id, Status: "pending", ExternalReference: req.ExternalReference,
		InitPoint: s.cfg.PublicURL + "/simulador/assinatura/" + id, AutoRecurring: req.AutoRecurring}
	s.mu.Lock()
	s.assinaturas[id] = a
	s.voltas[id] = req.BackURL
	s.mu.Unlock()
	responder(w, http.StatusCreated, a)
}

func (s *Servidor) obterAssinatura(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.assinaturas[r.PathValue("id")]
	if a == nil {
		erro(w, http.StatusNotFound, "preapproval not found")
		return
	}
	responder(w, http.StatusOK, a)
}

func (s *Servidor) cancelarAssinatura(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if a := s.assinaturas[r.PathValue("id")]; a != nil {
		a.Status = "cancelled"
	}
	s.mu.Unlock()
	s.obterAssinatura(w, r)
}

// Cobrar autoriza a assinatura e simula uma cobrança mensal feita em quando.
func (s *Servidor) Cobrar(id string, quando time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.assinaturas[id]
	if a == nil || a.Status == "cancelled" {
		return fmt.Errorf("assinatura %s não pode ser cobrada", id)
	}
	a.Status = "authorized"
	a.Resumo.Quantidade++
	a.Resumo.Total += a.AutoRecurring.TransactionAmount
	a.Resumo.UltimaData = payment.Data{Time: quando}
	a.NextPaymentDate = payment.Data{Time: quando.AddDate(0, 1, 0)}
	return nil
}

var paginaAssina = template.Must(template.Must(paginas.Clone()).Parse(`{{define "conteudo"}}<div class="cartao"><h1>Assinatura simulada</h1>
<p><strong>R$ {{.AutoRecurring.TransactionAmount}}</strong> por mês</p>
<form method="post"><button>Autorizar e cobrar o primeiro mês</button></form></div>{{end}}`))

func (s *Servidor) paginaAssinatura(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	a := s.assinaturas[r.PathValue("id")]
	s.mu.Unlock()
	if a == nil {
		http.Error(w, "assinatura inexistente", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = paginaAssina.Execute(w, a)
}

func (s *Servidor) autorizarAssinatura(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Cobrar(id, time.Now()); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	s.mu.Lock()
	volta := s.voltas[id]
	s.mu.Unlock()
	if u, err := url.Parse(volta); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		volta = "/"
	}
	http.Redirect(w, r, volta, http.StatusSeeOther)
}
