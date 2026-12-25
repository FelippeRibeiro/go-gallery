// Package mpfake simula, em memória, a parte da API do Mercado Pago usada pelo
// Go-Gallery, para desenvolver e testar pagamentos sem credenciais. Nenhum
// dinheiro é movimentado. Só para desenvolvimento: o servidor da aplicação não
// importa este pacote. As taxas são fictícias.
package mpfake

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	"github.com/google/uuid"
)

type Config struct {
	PublicURL     string // endereço que o navegador usa para abrir o checkout
	WebhookURL    string // vazio = não envia notificações
	WebhookSecret string // vazio = notificações sem assinatura
}

type registro struct {
	payment.Payment
	email    string
	comissao payment.Centavos
}

type Servidor struct {
	cfg  Config
	http *http.Client

	mu          sync.Mutex
	proximoID   int64
	pagamentos  map[int64]*registro
	preferences map[string]*preferencia
	chaves      map[string]int64 // chave de idempotência → pagamento
	assinaturas map[string]*payment.Assinatura
	voltas      map[string]string // para onde a assinatura volta
	codigos     map[string]int64  // código de autorização ou refresh token → usuário
	envios      sync.WaitGroup
}

func Novo(cfg Config) *Servidor {
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	return &Servidor{
		cfg:  cfg,
		http: &http.Client{Timeout: 10 * time.Second},
		// IDs a partir do relógio: não se repetem quando o simulador reinicia.
		proximoID:   time.Now().UnixMilli(),
		pagamentos:  map[int64]*registro{},
		preferences: map[string]*preferencia{},
		chaves:      map[string]int64{},
		assinaturas: map[string]*payment.Assinatura{},
		voltas:      map[string]string{},
		codigos:     map[string]int64{},
	}
}

func (s *Servidor) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /checkout/preferences", s.autenticado(s.criarPreference))
	mux.HandleFunc("GET /checkout/preferences/{id}", s.autenticado(s.obterPreference))
	mux.HandleFunc("PUT /checkout/preferences/{id}", s.autenticado(s.alterarPreference))
	mux.HandleFunc("POST /v1/payments", s.autenticado(s.criarPagamento))
	mux.HandleFunc("GET /v1/payments/search", s.autenticado(s.buscarPagamentos))
	mux.HandleFunc("GET /v1/payments/{id}", s.autenticado(s.obterPagamento))
	mux.HandleFunc("PUT /v1/payments/{id}", s.autenticado(s.cancelarPagamento))

	mux.HandleFunc("GET /authorization", s.paginaAutorizacao)
	mux.HandleFunc("POST /oauth/token", s.token)
	mux.HandleFunc("POST /preapproval", s.autenticado(s.criarAssinatura))
	mux.HandleFunc("GET /preapproval/{id}", s.autenticado(s.obterAssinatura))
	mux.HandleFunc("PUT /preapproval/{id}", s.autenticado(s.cancelarAssinatura))
	mux.HandleFunc("GET /simulador/assinatura/{id}", s.paginaAssinatura)
	mux.HandleFunc("POST /simulador/assinatura/{id}", s.autorizarAssinatura)

	// Páginas e controles do simulador — não existem no Mercado Pago.
	mux.HandleFunc("GET /{$}", s.paginaInicial)
	mux.HandleFunc("GET /simulador/checkout/{id}", s.paginaCheckout)
	mux.HandleFunc("POST /simulador/checkout/{id}", s.pagarCheckout)
	mux.HandleFunc("POST /simulador/payments/{id}/{acao}", s.acao)
	return mux
}

// Aguardar espera a entrega das notificações em andamento (para os testes).
func (s *Servidor) Aguardar() { s.envios.Wait() }

// ─── API ──────────────────────────────────────────────────────────────────────

func responder(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func erro(w http.ResponseWriter, status int, msg string) {
	responder(w, status, map[string]any{"message": msg, "error": "bad_request", "status": status, "cause": []any{}})
}

func (s *Servidor) autenticado(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); !ok || t == "" {
			erro(w, http.StatusUnauthorized, "invalid access token")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		h(w, r)
	}
}

// urlPublicaHTTPS repete a regra do MP para a notification_url.
func urlPublicaHTTPS(v string) bool {
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || len(v) > 248 {
		return false
	}
	h := u.Hostname()
	return strings.Contains(h, ".") && h != "127.0.0.1" && !strings.HasSuffix(h, ".localhost")
}

func (s *Servidor) criarPreference(w http.ResponseWriter, r *http.Request) {
	var p preferencia
	if err := json.NewDecoder(r.Body).Decode(&p.PreferenceRequest); err != nil {
		erro(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(p.Items) == 0 {
		erro(w, http.StatusBadRequest, "items needed")
		return
	}
	for _, i := range p.Items {
		if i.UnitPrice <= 0 || i.Quantity <= 0 {
			erro(w, http.StatusBadRequest, "unit_price invalid")
			return
		}
	}
	if p.NotificationURL != "" && !urlPublicaHTTPS(p.NotificationURL) {
		erro(w, http.StatusBadRequest, "notification_url attribute must be a valid url")
		return
	}
	if p.AutoReturn != "" && (p.BackURLs == nil || !strings.HasPrefix(p.BackURLs.Success, "https://")) {
		erro(w, http.StatusBadRequest, "auto_return invalid. back_url.success must be defined")
		return
	}
	if msg := comissaoInvalida(p.MarketplaceFee, p.Items[0].UnitPrice, coletor(r)); msg != "" {
		erro(w, http.StatusBadRequest, msg)
		return
	}
	p.ID = "simulador-" + uuid.NewString()
	p.InitPoint = s.cfg.PublicURL + "/simulador/checkout/" + p.ID
	p.SandboxInit = p.InitPoint
	p.coletor = coletor(r)
	s.mu.Lock()
	s.preferences[p.ID] = &p
	s.mu.Unlock()
	responder(w, http.StatusCreated, p)
}

func (s *Servidor) obterPreference(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := s.preferences[r.PathValue("id")]
	s.mu.Unlock()
	if p == nil || p.coletor != coletor(r) {
		erro(w, http.StatusNotFound, "preference not found")
		return
	}
	responder(w, http.StatusOK, p)
}

// alterarPreference só aceita mudar o prazo, a única alteração usada pela aplicação.
func (s *Servidor) alterarPreference(w http.ResponseWriter, r *http.Request) {
	var req payment.PreferenceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		erro(w, http.StatusBadRequest, "invalid json")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.preferences[r.PathValue("id")]
	if p == nil || p.coletor != coletor(r) {
		erro(w, http.StatusNotFound, "preference not found")
		return
	}
	novo := *p
	novo.Expires, novo.ExpirationDateTo = req.Expires, req.ExpirationDateTo
	s.preferences[p.ID] = &novo
	responder(w, http.StatusOK, novo)
}

func vencida(p *preferencia) bool {
	return p.Expires && p.ExpirationDateTo != nil && time.Now().After(p.ExpirationDateTo.Time)
}

func (s *Servidor) cancelarPagamento(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Status != "cancelled" {
		erro(w, http.StatusBadRequest, "o simulador só aceita status=cancelled")
		return
	}
	s.mu.Lock()
	existe := s.pagamentos[id] != nil && s.pagamentos[id].CollectorID == coletor(r)
	s.mu.Unlock()
	if !existe {
		erro(w, http.StatusNotFound, "Payment not found")
		return
	}
	if err := s.Aplicar(id, "cancel"); err != nil {
		erro(w, http.StatusBadRequest, "The action requested is not valid for the current payment state")
		return
	}
	s.obterPagamento(w, r)
}

func (s *Servidor) criarPagamento(w http.ResponseWriter, r *http.Request) {
	chave := r.Header.Get("X-Idempotency-Key")
	if chave == "" {
		erro(w, http.StatusBadRequest, "Header X-Idempotency-Key can't be null")
		return
	}
	var req payment.PixRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		erro(w, http.StatusBadRequest, "invalid json")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.chaves[chave]; ok {
		responder(w, http.StatusCreated, s.pagamentos[id].Payment)
		return
	}
	agora := time.Now()
	expira := req.DateOfExpiration.Time
	if expira.IsZero() {
		expira = agora.Add(24 * time.Hour)
	}
	switch {
	case req.PaymentMethodID != "pix":
		erro(w, http.StatusBadRequest, "o simulador só cria pagamentos PIX pela API")
		return
	case req.TransactionAmount <= 0:
		erro(w, http.StatusBadRequest, "Invalid transaction_amount")
		return
	case !strings.Contains(req.Payer.Email, "@"):
		erro(w, http.StatusBadRequest, "payer.email must be a valid email")
		return
	case comissaoInvalida(req.ApplicationFee, req.TransactionAmount, coletor(r)) != "":
		erro(w, http.StatusBadRequest, "application_fee invalid")
		return
	case req.NotificationURL != "" && !urlPublicaHTTPS(req.NotificationURL):
		erro(w, http.StatusBadRequest, "notification_url attribute must be a valid url")
		return
	case expira.Before(agora.Add(30*time.Minute)) || expira.After(agora.Add(30*24*time.Hour)):
		erro(w, http.StatusBadRequest, "Invalid date_of_expiration")
		return
	}

	p := s.novoPagamento(req.ExternalReference, req.TransactionAmount, "pix", "bank_transfer")
	p.CollectorID, p.comissao = coletor(r), req.ApplicationFee
	p.Status, p.StatusDetail = "pending", "pending_waiting_transfer"
	p.DateOfExpiration = payment.Data{Time: expira}
	p.email = req.Payer.Email
	dados := &p.PointOfInteraction.TransactionData
	dados.QRCode = codigoPix(p.ID, p.TransactionAmount)
	if png, err := QRCodePNG(dados.QRCode); err == nil {
		dados.QRCodeBase64 = base64.StdEncoding.EncodeToString(png)
	}
	dados.TicketURL = s.cfg.PublicURL + "/"
	s.chaves[chave] = p.ID
	s.notificar(p.ID, "payment.created")
	responder(w, http.StatusCreated, p.Payment)
}

// novoPagamento exige s.mu.
func (s *Servidor) novoPagamento(ref string, valor payment.Centavos, metodo, tipo string) *registro {
	s.proximoID++
	agora := payment.Data{Time: time.Now()}
	p := &registro{Payment: payment.Payment{
		ID: s.proximoID, ExternalReference: ref, TransactionAmount: valor, CurrencyID: "BRL",
		PaymentMethodID: metodo, PaymentTypeID: tipo, DateCreated: agora, DateLastUpdated: agora,
	}}
	s.pagamentos[p.ID] = p
	return p
}

// atualizado cancela o PIX vencido, como o MP faz. Exige s.mu.
func (s *Servidor) atualizado(p *registro) *registro {
	if p != nil && p.Status == "pending" && !p.DateOfExpiration.IsZero() && time.Now().After(p.DateOfExpiration.Time) {
		p.Status, p.StatusDetail = "cancelled", "expired"
		p.DateLastUpdated = payment.Data{Time: time.Now()}
	}
	return p
}

func (s *Servidor) obterPagamento(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.atualizado(s.pagamentos[id])
	if p == nil || p.CollectorID != coletor(r) {
		erro(w, http.StatusNotFound, "Payment not found")
		return
	}
	responder(w, http.StatusOK, p.Payment)
}

func (s *Servidor) buscarPagamentos(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("external_reference")
	s.mu.Lock()
	defer s.mu.Unlock()
	achados := []payment.Payment{}
	for _, p := range s.ordenados() {
		if ref != "" && p.ExternalReference == ref && p.CollectorID == coletor(r) {
			achados = append(achados, p.Payment)
		}
	}
	responder(w, http.StatusOK, map[string]any{
		"paging":  map[string]int{"total": len(achados), "limit": 30, "offset": 0},
		"results": achados,
	})
}

// ordenados devolve os pagamentos do mais novo ao mais antigo. Exige s.mu.
func (s *Servidor) ordenados() []*registro {
	out := make([]*registro, 0, len(s.pagamentos))
	for _, p := range s.pagamentos {
		out = append(out, s.atualizado(p))
	}
	slices.SortFunc(out, func(a, b *registro) int { return int(b.ID - a.ID) })
	return out
}

// codigoPix monta um copia-e-cola no formato EMV com CRC válido, mas com uma
// chave inexistente: um app de banco lê o código e não encontra o recebedor.
func codigoPix(id int64, valor payment.Centavos) string {
	campo := func(tag, v string) string { return fmt.Sprintf("%s%02d%s", tag, len(v), v) }
	s := campo("00", "01") +
		campo("26", campo("00", "br.gov.bcb.pix")+campo("01", "simulador@invalido.test")) +
		campo("52", "0000") + campo("53", "986") + campo("54", valor.String()) + campo("58", "BR") +
		campo("59", "SIMULADOR") + campo("60", "SIMULADOR") +
		campo("62", campo("05", "SIM"+strconv.FormatInt(id, 10))) + "6304"
	crc := uint16(0xffff)
	for i := 0; i < len(s); i++ {
		crc ^= uint16(s[i]) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return s + fmt.Sprintf("%04X", crc)
}

// ─── Transições ───────────────────────────────────────────────────────────────

// Taxas fictícias, em centésimos de porcento.
func taxaSimulada(tipo string) payment.Centavos {
	if tipo == "bank_transfer" {
		return 99 // 0,99%
	}
	return 498 // 4,98%
}

// Aplicar executa uma ação num pagamento e notifica o webhook.
func (s *Servidor) Aplicar(id int64, acao string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.atualizado(s.pagamentos[id])
	if p == nil {
		return fmt.Errorf("pagamento %d não existe", id)
	}
	aberto := p.Status == "pending" || p.Status == "in_process"
	aprovado := p.Status == "approved" || p.Status == "in_mediation"
	agora := payment.Data{Time: time.Now()}
	switch {
	case acao == "approve" && aberto:
		p.Status, p.StatusDetail, p.DateApproved = "approved", "accredited", agora
		taxa := (p.TransactionAmount*taxaSimulada(p.PaymentTypeID) + 5000) / 10000
		p.FeeDetails = []payment.Taxa{{Type: "mercadopago_fee", Amount: taxa, FeePayer: "collector"}}
		if p.comissao > 0 {
			p.FeeDetails = append(p.FeeDetails, payment.Taxa{Type: "application_fee", Amount: p.comissao, FeePayer: "collector"})
		}
		p.Details.NetReceived = p.TransactionAmount - taxa - p.comissao
	case acao == "reject" && aberto:
		p.Status, p.StatusDetail = "rejected", "cc_rejected_other_reason"
	case acao == "cancel" && aberto:
		p.Status, p.StatusDetail = "cancelled", "by_collector"
	case acao == "refund" && aprovado:
		p.Status, p.StatusDetail, p.AmountRefunded = "refunded", "refunded", p.TransactionAmount
	case acao == "partial-refund" && p.Status == "approved" && p.AmountRefunded == 0 && p.TransactionAmount > 1:
		p.StatusDetail, p.AmountRefunded = "partially_refunded", p.TransactionAmount/2
	case acao == "mediation" && p.Status == "approved":
		p.Status, p.StatusDetail = "in_mediation", "pending"
	case acao == "chargeback" && aprovado:
		p.Status, p.StatusDetail = "charged_back", "in_process"
	default:
		return fmt.Errorf("ação %q não vale para um pagamento %s", acao, p.Status)
	}
	p.DateLastUpdated = agora
	s.notificar(id, "payment.updated")
	return nil
}

// notificar envia o webhook em segundo plano, assinado como o MP faz, e repete
// se a aplicação não confirmar.
func (s *Servidor) notificar(id int64, acao string) {
	if s.cfg.WebhookURL == "" {
		return
	}
	s.envios.Add(1)
	go func() {
		defer s.envios.Done()
		for tentativa := range 4 {
			time.Sleep(time.Duration(tentativa*tentativa) * time.Second)
			status, err := s.enviar(id, acao)
			if err == nil && status < 300 {
				return
			}
			log.Printf("[simulador] webhook do pagamento %d não confirmado (status %d, erro %v)", id, status, err)
		}
	}()
}

func (s *Servidor) enviar(id int64, acao string) (int, error) {
	s.mu.Lock()
	var usuario int64
	if p := s.pagamentos[id]; p != nil {
		usuario = p.CollectorID
	}
	s.mu.Unlock()
	dataID := strconv.FormatInt(id, 10)
	corpo, _ := json.Marshal(map[string]any{
		"id": time.Now().UnixNano(), "live_mode": false, "type": "payment", "action": acao,
		"user_id": usuario, "date_created": time.Now().UTC().Format(time.RFC3339), "api_version": "v1", "data": map[string]string{"id": dataID},
	})
	req, err := http.NewRequest(http.MethodPost, s.cfg.WebhookURL+"?data.id="+dataID+"&type=payment", bytes.NewReader(corpo))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.cfg.WebhookSecret != "" {
		reqID, ts := uuid.NewString(), strconv.FormatInt(time.Now().UnixMilli(), 10)
		req.Header.Set("x-request-id", reqID)
		req.Header.Set("x-signature", "ts="+ts+",v1="+payment.AssinarWebhook(s.cfg.WebhookSecret, dataID, reqID, ts))
	}
	res, err := s.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	return res.StatusCode, nil
}

// ─── Páginas ──────────────────────────────────────────────────────────────────

func (s *Servidor) acao(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.Aplicar(id, r.PathValue("acao")); err != nil {
		erro(w, http.StatusConflict, err.Error())
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Servidor) pagarCheckout(w http.ResponseWriter, r *http.Request) {
	acao := map[string]string{"aprovar": "approve", "recusar": "reject", "analise": ""}
	a, ok := acao[r.FormValue("resultado")]
	s.mu.Lock()
	pref := s.preferences[r.PathValue("id")]
	if pref == nil || !ok {
		s.mu.Unlock()
		http.Error(w, "checkout inexistente", http.StatusNotFound)
		return
	}
	if vencida(pref) {
		s.mu.Unlock()
		http.Error(w, "SIMULADOR: este checkout expirou", http.StatusGone)
		return
	}
	var total payment.Centavos
	for _, i := range pref.Items {
		total += i.UnitPrice * payment.Centavos(i.Quantity)
	}
	p := s.novoPagamento(pref.ExternalReference, total, "visa", "credit_card")
	p.CollectorID, p.comissao = pref.coletor, pref.MarketplaceFee
	p.Status, p.StatusDetail = "in_process", "pending_review_manual"
	id := p.ID
	s.mu.Unlock()
	if a != "" {
		_ = s.Aplicar(id, a)
	} else {
		s.notificar(id, "payment.created")
	}

	if pref.BackURLs == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.mu.Lock()
	status := p.Status
	s.mu.Unlock()
	destino := pref.BackURLs.Pending
	switch status {
	case "approved":
		destino = pref.BackURLs.Success
	case "rejected":
		destino = pref.BackURLs.Failure
	}
	u, err := url.Parse(destino)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	q := u.Query()
	for k, v := range map[string]string{
		"collection_id": strconv.FormatInt(id, 10), "payment_id": strconv.FormatInt(id, 10), "status": status,
		"collection_status": status, "external_reference": pref.ExternalReference, "preference_id": pref.ID, "payment_type": "credit_card",
	} {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

var paginas = template.Must(template.New("base").Parse(`<!doctype html><html lang="pt-BR"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>SIMULADOR de pagamentos</title><style>
body{font:16px system-ui,sans-serif;margin:0;background:#f4f4f5;color:#18181b}
.aviso{background:#b45309;color:#fff;padding:14px;text-align:center;font-weight:700}
main{max-width:900px;margin:24px auto;padding:0 16px}.cartao{background:#fff;border:1px solid #d4d4d8;border-radius:10px;padding:20px;max-width:420px;margin:auto}
button{font:inherit;padding:8px 12px;border-radius:6px;border:1px solid #71717a;background:#fff;cursor:pointer}
.cartao button{display:block;width:100%;margin-top:10px;padding:12px}table{width:100%;border-collapse:collapse;background:#fff}
td,th{padding:8px;border:1px solid #d4d4d8;text-align:left;font-size:14px}form{display:inline}
</style></head><body><div class="aviso">SIMULADOR — isto não é o Mercado Pago e nenhum dinheiro é cobrado</div><main>
{{block "conteudo" .}}{{end}}</main></body></html>`))

var paginaCheckout = template.Must(template.Must(paginas.Clone()).Parse(`{{define "conteudo"}}<div class="cartao"><h1>Checkout simulado</h1>
{{range .Items}}<p>{{.Title}}<br><strong>R$ {{.UnitPrice}}</strong></p>{{end}}
<p>Escolha o resultado do pagamento com cartão. Não digite dados reais.</p>
<form method="post"><button name="resultado" value="aprovar">Aprovar pagamento</button>
<button name="resultado" value="recusar">Recusar pagamento</button>
<button name="resultado" value="analise">Deixar em análise</button></form></div>{{end}}`))

var paginaLista = template.Must(template.Must(paginas.Clone()).Parse(`{{define "conteudo"}}<h1>Pagamentos simulados</h1>
{{if .}}<table><tr><th>ID</th><th>Método</th><th>Valor</th><th>Status</th><th>Ações</th></tr>
{{range .}}{{$id := .ID}}<tr><td>{{.ID}}</td><td>{{.PaymentMethodID}}</td><td>R$ {{.TransactionAmount}}</td><td>{{.Status}}<br><small>{{.StatusDetail}}</small></td>
<td>{{range .Acoes}}<form method="post" action="/simulador/payments/{{$id}}/{{index . 0}}"><button>{{index . 1}}</button></form> {{end}}</td></tr>{{end}}</table>
{{else}}<p>Nenhum pagamento ainda. Gere um PIX ou abra o checkout por um pedido.</p>{{end}}{{end}}`))

type linha struct {
	payment.Payment
	Acoes [][2]string
}

func (s *Servidor) paginaInicial(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	var linhas []linha
	for _, p := range s.ordenados() {
		l := linha{Payment: p.Payment}
		switch p.Status {
		case "pending", "in_process":
			l.Acoes = [][2]string{{"approve", "Aprovar"}, {"reject", "Recusar"}, {"cancel", "Cancelar"}}
		case "approved":
			l.Acoes = [][2]string{{"refund", "Estornar"}, {"chargeback", "Chargeback"}, {"mediation", "Abrir disputa"}}
			if p.AmountRefunded == 0 {
				l.Acoes = append(l.Acoes, [2]string{"partial-refund", "Estornar metade"})
			}
		case "in_mediation":
			l.Acoes = [][2]string{{"refund", "Estornar"}, {"chargeback", "Chargeback"}}
		}
		linhas = append(linhas, l)
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = paginaLista.Execute(w, linhas)
}

func (s *Servidor) paginaCheckout(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	pref := s.preferences[r.PathValue("id")]
	s.mu.Unlock()
	if pref == nil {
		http.Error(w, "checkout inexistente", http.StatusNotFound)
		return
	}
	if vencida(pref) {
		http.Error(w, "SIMULADOR: este checkout expirou", http.StatusGone)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = paginaCheckout.Execute(w, pref)
}
