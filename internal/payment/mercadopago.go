// Package payment integra com o Mercado Pago. Suporta dois fluxos:
//
//   - Checkout Pro (redirect): CreatePreference cria uma "preference" e devolve
//     o init_point; o cliente é redirecionado ao site do MP, que mostra os
//     métodos e o QR do PIX.
//   - PIX transparente (embutido): CreatePixPayment cria um pagamento PIX e
//     devolve o QR Code (copia-e-cola + imagem base64) para renderizar na
//     própria UI.
//
// Em ambos, o MP notifica o webhook, que consulta o pagamento (GetPayment) e
// atualiza o status do pedido.
//
// Configuração via env: MP_ACCESS_TOKEN (token privado da conta), API_URL (base
// pública do backend, usada na notification_url) e APP_URL (retorno do
// checkout). MP_API_BASE troca o endereço da API pelo simulador local.
package payment

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	apiBasePadrao = "https://api.mercadopago.com"
	preferencePth = "/checkout/preferences"
	paymentsPth   = "/v1/payments"

	maxResposta = 4 << 20 // 4 MB: a resposta do PIX traz a imagem do QR
)

var httpClient = &http.Client{Timeout: 15 * time.Second}

// ─── Configuração ─────────────────────────────────────────────────────────────

// apiBase devolve o endereço da API. MP_API_BASE existe só para testes e para o
// simulador (cmd/mpfake) e por isso só aceita a própria máquina: um valor errado
// não pode desviar o token nem os pagamentos para outro servidor.
func apiBase() (string, error) {
	v := strings.TrimSpace(os.Getenv("MP_API_BASE"))
	if v == "" {
		return apiBasePadrao, nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("MP_API_BASE inválida")
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	if host != "localhost" && host != "host.docker.internal" && (ip == nil || !ip.IsLoopback()) {
		return "", errors.New("MP_API_BASE só aceita localhost ou host.docker.internal")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Simulado informa se o gateway é o simulador local.
func Simulado() bool {
	b, err := apiBase()
	return err == nil && b != apiBasePadrao
}

// Configured informa se o Mercado Pago está habilitado (token presente).
func Configured() bool {
	if os.Getenv("MP_ACCESS_TOKEN") == "" {
		return false
	}
	if _, err := apiBase(); err != nil {
		fmt.Printf("[WARN] pagamentos desativados: %v\n", err)
		return false
	}
	return true
}

func accessToken() string { return os.Getenv("MP_ACCESS_TOKEN") }

type chaveConta struct{}

// ComConta faz as chamadas com este contexto usarem o token de outra conta (a do
// fotógrafo que recebe a venda). Vazio volta para a conta da plataforma.
func ComConta(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, chaveConta{}, token)
}

func tokenDe(ctx context.Context) string {
	if t, _ := ctx.Value(chaveConta{}).(string); t != "" {
		return t
	}
	return accessToken()
}

// IsTest indica se devemos usar o ambiente de teste (sandbox). Controlado pela
// env MP_SANDBOX=true. Mantém também o fallback pelo prefixo "TEST-" (formato
// antigo) — nas credenciais novas do MP, tanto teste quanto produção usam o
// prefixo "APP_USR-", então o prefixo sozinho não é confiável.
func IsTest() bool {
	if v := strings.ToLower(os.Getenv("MP_SANDBOX")); v == "true" || v == "1" {
		return true
	}
	return strings.HasPrefix(accessToken(), "TEST-")
}

// hostLocal informa se o host só existe na máquina ou na rede local.
func hostLocal(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal")
}

// NotificationURL monta a notification_url do webhook, ou "" quando apiURL não
// é um endereço https público: o MP recusa a requisição inteira nesse caso.
// Sem ela, a confirmação vem da consulta feita pela tela do pedido (ou do
// webhook cadastrado no painel do MP). conta identifica, na volta, com qual token
// consultar o pagamento; 0 = conta da plataforma.
func NotificationURL(apiURL string, conta int64) string {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(apiURL), "/"))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || hostLocal(u.Hostname()) {
		return ""
	}
	// source_news=webhooks: só o formato novo, que vem assinado.
	s := u.String() + "/api/webhooks/mercadopago?source_news=webhooks"
	if conta > 0 {
		s += "&conta=" + strconv.FormatInt(conta, 10)
	}
	if len(s) > 248 { // limite do MP
		return ""
	}
	return s
}

// Retorno monta back_urls e auto_return. O MP não aceita domínios locais nas
// back_urls (o comprador vê uma tela de erro), então elas são omitidas — exceto
// com o simulador. auto_return exige uma URL de sucesso https.
func Retorno(destino string) (*BackURLs, string) {
	u, err := url.Parse(destino)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, ""
	}
	if hostLocal(u.Hostname()) && !Simulado() {
		return nil, ""
	}
	auto := ""
	if u.Scheme == "https" {
		auto = "approved"
	}
	return &BackURLs{Success: destino, Failure: destino, Pending: destino}, auto
}

// ─── HTTP ─────────────────────────────────────────────────────────────────────

// APIError é uma resposta de erro do Mercado Pago. O texto é para o log do
// servidor; não o envie ao cliente.
type APIError struct {
	Op     string
	Status int
	Corpo  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("mercadopago %s falhou (%d): %s", e.Op, e.Status, e.Corpo)
}

// NaoEncontrado informa se o MP respondeu 404.
func NaoEncontrado(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// Recusado informa se o MP rejeitou a requisição em definitivo: repetir com o
// mesmo conteúdo daria o mesmo erro.
func Recusado(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status >= 400 && e.Status < 500 &&
		e.Status != http.StatusTooManyRequests && e.Status != http.StatusRequestTimeout && e.Status != http.StatusConflict
}

func chamar(ctx context.Context, op, metodo, caminho, idempotencia string, corpo, destino any) error {
	return chamarModo(ctx, false, op, metodo, caminho, idempotencia, corpo, destino)
}

// chamarModo aceita o modo de teste do MP. Com as credenciais de teste novas
// (APP_USR- de usuário de teste), criar um PIX sem o cabeçalho X-Test-Token dá
// 401 "Unauthorized use of live credentials", e o pagamento criado só é visível
// em consultas que também o enviam (sem ele, 404). Observado no sandbox: a
// documentação só cita o cabeçalho em /v1/payouts.
func chamarModo(ctx context.Context, teste bool, op, metodo, caminho, idempotencia string, corpo, destino any) error {
	base, err := apiBase()
	if err != nil {
		return err
	}
	var leitor io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return err
		}
		leitor = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, base+caminho, leitor)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tokenDe(ctx))
	if teste {
		req.Header.Set("X-Test-Token", "true")
	}
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if idempotencia != "" {
		req.Header.Set("X-Idempotency-Key", idempotencia)
	}

	res, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("mercadopago %s: %w", op, err)
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		return &APIError{Op: op, Status: res.StatusCode, Corpo: string(b)}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxResposta)).Decode(destino); err != nil {
		return fmt.Errorf("mercadopago %s: resposta inválida: %w", op, err)
	}
	return nil
}

// ─── Preference (checkout) ────────────────────────────────────────────────────

type Item struct {
	Title      string   `json:"title"`
	Quantity   int      `json:"quantity"`
	UnitPrice  Centavos `json:"unit_price"`
	CurrencyID string   `json:"currency_id"`
}

type BackURLs struct {
	Success string `json:"success"`
	Failure string `json:"failure"`
	Pending string `json:"pending"`
}

type PreferenceRequest struct {
	Items             []Item    `json:"items"`
	ExternalReference string    `json:"external_reference"`
	BackURLs          *BackURLs `json:"back_urls,omitempty"`
	AutoReturn        string    `json:"auto_return,omitempty"`
	NotificationURL   string    `json:"notification_url,omitempty"`
	// Depois do prazo o MP recusa o pagamento nesse checkout.
	Expires          bool  `json:"expires,omitempty"`
	ExpirationDateTo *Data `json:"expiration_date_to,omitempty"`
	// Comissão da plataforma, descontada da parte do vendedor (split).
	MarketplaceFee Centavos `json:"marketplace_fee,omitempty"`
}

type PreferenceResponse struct {
	PreferenceRequest
	ID          string `json:"id"`
	InitPoint   string `json:"init_point"`
	SandboxInit string `json:"sandbox_init_point"`
}

// CheckoutURL devolve o endereço do checkout. O sandbox_init_point só vale para
// as credenciais antigas (TEST-). Com as novas (APP_USR- de usuário de teste) o
// MP manda usar sempre o init_point: o que define o teste é a credencial.
func (p *PreferenceResponse) CheckoutURL() string {
	if strings.HasPrefix(accessToken(), "TEST-") && p.SandboxInit != "" {
		return p.SandboxInit
	}
	return p.InitPoint
}

// Equivale informa se a preference já criada serve para a mesma requisição.
func (p *PreferenceResponse) Equivale(req PreferenceRequest) bool {
	sucesso := func(b *BackURLs) string {
		if b == nil {
			return ""
		}
		return b.Success
	}
	return p.CheckoutURL() != "" &&
		p.ExternalReference == req.ExternalReference &&
		p.NotificationURL == req.NotificationURL &&
		sucesso(p.BackURLs) == sucesso(req.BackURLs) &&
		len(p.Items) == 1 && len(req.Items) == 1 &&
		p.Items[0].UnitPrice == req.Items[0].UnitPrice &&
		p.Items[0].Quantity == req.Items[0].Quantity &&
		p.MarketplaceFee == req.MarketplaceFee
}

// CreatePreference cria uma preference de checkout e devolve o init_point.
func CreatePreference(ctx context.Context, req PreferenceRequest) (*PreferenceResponse, error) {
	var pref PreferenceResponse
	if err := chamar(ctx, "preference", http.MethodPost, preferencePth, "", req, &pref); err != nil {
		return nil, err
	}
	if pref.ID == "" || pref.CheckoutURL() == "" {
		return nil, errors.New("mercadopago preference: resposta sem init_point")
	}
	return &pref, nil
}

// GetPreference consulta uma preference existente.
func GetPreference(ctx context.Context, id string) (*PreferenceResponse, error) {
	var pref PreferenceResponse
	if err := chamar(ctx, "preference", http.MethodGet, preferencePth+"/"+url.PathEscape(id), "", nil, &pref); err != nil {
		return nil, err
	}
	return &pref, nil
}

// ExpirarPreference encerra um checkout aberto: a partir de agora ele não aceita
// pagamento. Um checkout que o MP não conhece mais conta como encerrado.
func ExpirarPreference(ctx context.Context, id string) error {
	corpo := struct {
		Expires bool `json:"expires"`
		Ate     Data `json:"expiration_date_to"`
	}{true, Data{time.Now()}}
	var pref PreferenceResponse
	err := chamar(ctx, "preference", http.MethodPut, preferencePth+"/"+url.PathEscape(id), "", corpo, &pref)
	if NaoEncontrado(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !pref.Expires || pref.ExpirationDateTo == nil || time.Until(pref.ExpirationDateTo.Time) > time.Minute {
		return errors.New("mercadopago preference: o prazo não foi aplicado")
	}
	return nil
}

// ─── Payment ──────────────────────────────────────────────────────────────────

// Data aceita os formatos de data do MP; vazia ou ilegível vira zero.
type Data struct{ time.Time }

func (d *Data) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700"} {
		if t, err := time.Parse(f, s); err == nil {
			d.Time = t
			return nil
		}
	}
	d.Time = time.Time{}
	return nil
}

func (d Data) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.Format(formatoData) + `"`), nil
}

// formatoData é o formato que o MP documenta em date_of_expiration.
const formatoData = "2006-01-02T15:04:05.000-07:00"

type Taxa struct {
	Type     string   `json:"type"`
	Amount   Centavos `json:"amount"`
	FeePayer string   `json:"fee_payer"`
}

type Payment struct {
	ID                int64    `json:"id"`
	Status            string   `json:"status"` // approved, pending, in_process, rejected, cancelled, refunded...
	StatusDetail      string   `json:"status_detail"`
	ExternalReference string   `json:"external_reference"`
	TransactionAmount Centavos `json:"transaction_amount"`
	AmountRefunded    Centavos `json:"transaction_amount_refunded"`
	CurrencyID        string   `json:"currency_id"`
	CollectorID       int64    `json:"collector_id"` // conta que recebe
	PaymentMethodID   string   `json:"payment_method_id"`
	PaymentTypeID     string   `json:"payment_type_id"`
	DateCreated       Data     `json:"date_created"`
	DateApproved      Data     `json:"date_approved"`
	DateLastUpdated   Data     `json:"date_last_updated"`
	DateOfExpiration  Data     `json:"date_of_expiration"`
	FeeDetails        []Taxa   `json:"fee_details"`
	Details           struct {
		NetReceived Centavos `json:"net_received_amount"`
	} `json:"transaction_details"`
	PointOfInteraction struct {
		TransactionData struct {
			QRCode       string `json:"qr_code"`        // copia-e-cola (EMV)
			QRCodeBase64 string `json:"qr_code_base64"` // imagem PNG do QR em base64
			TicketURL    string `json:"ticket_url"`     // página do MP com o QR
		} `json:"transaction_data"`
	} `json:"point_of_interaction"`
}

// TaxaELiquido devolve a taxa cobrada do vendedor e o valor líquido. ok=false
// quando o MP ainda não informou: desconhecida é diferente de zero.
func (p *Payment) TaxaELiquido() (taxa, liquido Centavos, ok bool) {
	if p.DateApproved.IsZero() {
		return 0, 0, false
	}
	achou := false
	for _, t := range p.FeeDetails {
		if t.FeePayer == "collector" {
			taxa += t.Amount
			achou = true
		}
	}
	// O líquido informado desconta tudo, mas deixa de refletir a venda original
	// depois de um estorno. Se a soma das taxas for maior (a comissão do split fora
	// do líquido), vale a soma.
	if p.AmountRefunded == 0 && p.Status == "approved" && p.Details.NetReceived > 0 && p.Details.NetReceived <= p.TransactionAmount {
		taxa, achou = max(taxa, p.TransactionAmount-p.Details.NetReceived), true
	}
	return taxa, p.TransactionAmount - taxa, achou
}

var formatoIDPagamento = regexp.MustCompile(`^[0-9]{1,19}$`)

// IDPagamentoValido confere que o ID é numérico antes de ele entrar numa URL.
func IDPagamentoValido(id string) bool { return formatoIDPagamento.MatchString(id) }

// GetPayment consulta um pagamento pelo ID.
func GetPayment(ctx context.Context, paymentID string) (*Payment, error) {
	if !IDPagamentoValido(paymentID) {
		return nil, errors.New("ID de pagamento inválido")
	}
	var p Payment
	consultar := func(teste bool) error {
		return chamarModo(ctx, teste, "payment", http.MethodGet, paymentsPth+"/"+paymentID, "", nil, &p)
	}
	err := consultar(IsTest())
	if IsTest() && NaoEncontrado(err) {
		err = consultar(false) // pagamentos do Checkout Pro podem estar fora do modo de teste
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// CancelPayment cancela um pagamento ainda em aberto (ex.: um PIX não pago). O
// MP recusa se ele já tiver sido concluído.
func CancelPayment(ctx context.Context, paymentID string) (*Payment, error) {
	if !IDPagamentoValido(paymentID) {
		return nil, errors.New("ID de pagamento inválido")
	}
	var p Payment
	cancelar := func(teste bool) error {
		return chamarModo(ctx, teste, "cancelamento", http.MethodPut, paymentsPth+"/"+paymentID, "cancelar-"+paymentID,
			map[string]string{"status": "cancelled"}, &p)
	}
	err := cancelar(IsTest())
	if IsTest() && NaoEncontrado(err) {
		err = cancelar(false)
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// SearchPayments devolve os pagamentos de uma external_reference, do mais
// recente para o mais antigo.
func SearchPayments(ctx context.Context, externalRef string) ([]Payment, error) {
	q := url.Values{
		"sort":               {"date_created"},
		"criteria":           {"desc"},
		"external_reference": {externalRef},
	}
	buscar := func(teste bool) ([]Payment, error) {
		var out struct {
			Results []Payment `json:"results"`
		}
		err := chamarModo(ctx, teste, "search", http.MethodGet, paymentsPth+"/search?"+q.Encode(), "", nil, &out)
		return out.Results, err
	}
	achados, err := buscar(false)
	if err != nil || !IsTest() {
		return achados, err
	}
	deTeste, err := buscar(true)
	if err != nil {
		return nil, err
	}
	vistos := map[int64]bool{}
	for _, p := range achados {
		vistos[p.ID] = true
	}
	for _, p := range deTeste {
		if !vistos[p.ID] {
			achados = append(achados, p)
		}
	}
	return achados, nil
}

// ─── Assinatura do webhook ────────────────────────────────────────────────────

// VerifyWebhookSignature valida o header x-signature das notificações do
// Mercado Pago (HMAC-SHA256 do manifesto "id:...;request-id:...;ts:...;" com a
// chave secreta do webhook). Sem MP_WEBHOOK_SECRET, aceita apenas em ambiente de
// teste (sandbox); em produção recusa, para um deploy sem o segredo não liberar
// confirmações de pagamento forjadas.
func VerifyWebhookSignature(xSignature, xRequestID, dataID string) bool {
	secret := os.Getenv("MP_WEBHOOK_SECRET")
	if secret == "" {
		return IsTest()
	}

	var ts, v1 string
	for _, part := range strings.Split(xSignature, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "ts":
			ts = strings.TrimSpace(v)
		case "v1":
			v1 = strings.TrimSpace(v)
		}
	}
	if ts == "" || v1 == "" {
		return false
	}
	return hmac.Equal([]byte(AssinarWebhook(secret, dataID, xRequestID, ts)), []byte(v1))
}

// AssinarWebhook calcula o v1 da x-signature. Manifesto conforme a documentação
// do MP: data.id vem da query string e segmentos ausentes são omitidos.
func AssinarWebhook(secret, dataID, requestID, ts string) string {
	manifest := ""
	if dataID != "" {
		manifest += "id:" + strings.ToLower(dataID) + ";"
	}
	if requestID != "" {
		manifest += "request-id:" + requestID + ";"
	}
	manifest += "ts:" + ts + ";"

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(manifest))
	return hex.EncodeToString(mac.Sum(nil))
}

// ─── Pagamento PIX (checkout transparente) ───────────────────────────────────

type PixPayer struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name,omitempty"`
}

type PixRequest struct {
	TransactionAmount Centavos `json:"transaction_amount"`
	Description       string   `json:"description"`
	PaymentMethodID   string   `json:"payment_method_id"` // sempre "pix"
	Payer             PixPayer `json:"payer"`
	ExternalReference string   `json:"external_reference"`
	NotificationURL   string   `json:"notification_url,omitempty"`
	DateOfExpiration  Data     `json:"date_of_expiration"`
	// Comissão da plataforma, descontada da parte do vendedor (split).
	ApplicationFee Centavos `json:"application_fee,omitempty"`
}

// CreatePixPayment cria um pagamento PIX. Repetir a chamada com a mesma chave
// de idempotência devolve o mesmo pagamento em vez de criar outro.
func CreatePixPayment(ctx context.Context, req PixRequest, idempotencia string) (*Payment, error) {
	req.PaymentMethodID = "pix"
	var p Payment
	if err := chamarModo(ctx, IsTest(), "pix", http.MethodPost, paymentsPth, idempotencia, req, &p); err != nil {
		return nil, err
	}
	if p.ID == 0 {
		return nil, errors.New("mercadopago pix: resposta sem id")
	}
	return &p, nil
}

// ─── Status ───────────────────────────────────────────────────────────────────

// Quitado informa se o dinheiro do pagamento está com o vendedor. Uma disputa
// (in_mediation) ainda não é estorno, e um chargeback "reimbursed" foi decidido
// a favor do vendedor.
func Quitado(status, detalhe string) bool {
	return status == "approved" || status == "in_mediation" ||
		(status == "charged_back" && detalhe == "reimbursed")
}

// Estornado informa se o dinheiro voltou (ou está voltando) ao comprador.
func Estornado(status, detalhe string) bool {
	return status == "refunded" || (status == "charged_back" && detalhe != "reimbursed")
}

// EmAberto informa se o pagamento ainda pode ser concluído.
func EmAberto(status string) bool {
	return status == "pending" || status == "in_process" || status == "authorized"
}
