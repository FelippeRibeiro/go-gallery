package payment

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Conexão da conta do fotógrafo (OAuth) e assinaturas do plano premium.

// OAuthConfigurado informa se a aplicação pode conectar contas de fotógrafos.
func OAuthConfigurado() bool {
	return Configured() && os.Getenv("MP_CLIENT_ID") != "" && os.Getenv("MP_CLIENT_SECRET") != ""
}

// UsaPKCE: o Mercado Pago só aceita o PKCE se ele estiver ligado nos dados da
// aplicação, e passa a exigi-lo quando está.
func UsaPKCE() bool { return os.Getenv("MP_OAUTH_PKCE") == "true" }

// URLAutorizacao é a página do Mercado Pago em que o fotógrafo autoriza a plataforma.
func URLAutorizacao(state, redirect, desafio string) string {
	base := "https://auth.mercadopago.com.br/authorization"
	if Simulado() {
		b, _ := apiBase()
		// O navegador não resolve o nome que o container usa para a máquina.
		base = strings.Replace(b, "host.docker.internal", "localhost", 1) + "/authorization"
	}
	q := url.Values{
		"client_id": {os.Getenv("MP_CLIENT_ID")}, "response_type": {"code"}, "platform_id": {"mp"},
		"state": {state}, "redirect_uri": {redirect},
	}
	if UsaPKCE() {
		q.Set("code_challenge", desafio)
		q.Set("code_challenge_method", "S256")
	}
	return base + "?" + q.Encode()
}

// Credenciais são os tokens da conta de um fotógrafo.
type Credenciais struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	UserID       int64  `json:"user_id"`
	ExpiresIn    int64  `json:"expires_in"`
}

func (c Credenciais) ExpiraEm() time.Time {
	return time.Now().Add(time.Duration(c.ExpiresIn) * time.Second)
}

func pedirToken(ctx context.Context, corpo map[string]string) (Credenciais, error) {
	corpo["client_id"], corpo["client_secret"] = os.Getenv("MP_CLIENT_ID"), os.Getenv("MP_CLIENT_SECRET")
	var c Credenciais
	if err := chamar(ComConta(ctx, ""), "oauth", http.MethodPost, "/oauth/token", "", corpo, &c); err != nil {
		return c, err
	}
	if c.AccessToken == "" || c.RefreshToken == "" || c.UserID == 0 || c.ExpiresIn <= 0 {
		return c, errors.New("mercadopago oauth: resposta incompleta")
	}
	return c, nil
}

// TrocarCodigo conclui a autorização.
func TrocarCodigo(ctx context.Context, codigo, redirect, verifier string) (Credenciais, error) {
	corpo := map[string]string{"grant_type": "authorization_code", "code": codigo, "redirect_uri": redirect}
	if UsaPKCE() {
		corpo["code_verifier"] = verifier
	}
	if IsTest() {
		corpo["test_token"] = "true"
	}
	return pedirToken(ctx, corpo)
}

// RenovarToken troca o refresh token, que só vale uma vez, por credenciais novas.
func RenovarToken(ctx context.Context, refresh string) (Credenciais, error) {
	return pedirToken(ctx, map[string]string{"grant_type": "refresh_token", "refresh_token": refresh})
}

// ─── Assinaturas ──────────────────────────────────────────────────────────────

const preapprovalPth = "/preapproval"

type Recorrencia struct {
	Frequency         int      `json:"frequency"`
	FrequencyType     string   `json:"frequency_type"`
	TransactionAmount Centavos `json:"transaction_amount"`
	CurrencyID        string   `json:"currency_id"`
}

type AssinaturaRequest struct {
	Reason            string      `json:"reason"`
	ExternalReference string      `json:"external_reference"`
	PayerEmail        string      `json:"payer_email"`
	BackURL           string      `json:"back_url"`
	Status            string      `json:"status"`
	AutoRecurring     Recorrencia `json:"auto_recurring"`
}

type Assinatura struct {
	ID                string      `json:"id"`
	Status            string      `json:"status"`
	ExternalReference string      `json:"external_reference"`
	InitPoint         string      `json:"init_point"`
	AutoRecurring     Recorrencia `json:"auto_recurring"`
	NextPaymentDate   Data        `json:"next_payment_date"`
	Resumo            struct {
		Quantidade int64    `json:"charged_quantity"`
		Total      Centavos `json:"charged_amount"`
		UltimaData Data     `json:"last_charged_date"`
	} `json:"summarized"`
}

// CriarAssinatura cria uma cobrança mensal que o cliente autoriza no init_point.
func CriarAssinatura(ctx context.Context, req AssinaturaRequest) (*Assinatura, error) {
	req.Status = "pending"
	req.AutoRecurring.Frequency, req.AutoRecurring.FrequencyType, req.AutoRecurring.CurrencyID = 1, "months", "BRL"
	var a Assinatura
	if err := chamar(ComConta(ctx, ""), "assinatura", http.MethodPost, preapprovalPth, "", req, &a); err != nil {
		return nil, err
	}
	if a.ID == "" || a.InitPoint == "" {
		return nil, errors.New("mercadopago assinatura: resposta sem init_point")
	}
	return &a, nil
}

func IDAssinaturaValido(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsFunc(id, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '-'
	})
}

func ObterAssinatura(ctx context.Context, id string) (*Assinatura, error) {
	if !IDAssinaturaValido(id) {
		return nil, errors.New("ID de assinatura inválido")
	}
	var a Assinatura
	if err := chamar(ComConta(ctx, ""), "assinatura", http.MethodGet, preapprovalPth+"/"+id, "", nil, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

func CancelarAssinatura(ctx context.Context, id string) (*Assinatura, error) {
	if !IDAssinaturaValido(id) {
		return nil, errors.New("ID de assinatura inválido")
	}
	var a Assinatura
	if err := chamar(ComConta(ctx, ""), "assinatura", http.MethodPut, preapprovalPth+"/"+id, "", map[string]string{"status": "cancelled"}, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// AssinaturaDaCobranca descobre a que assinatura pertence uma cobrança mensal
// (webhook subscription_authorized_payment).
func AssinaturaDaCobranca(ctx context.Context, id string) (string, error) {
	if !IDPagamentoValido(id) {
		return "", errors.New("ID de cobrança inválido")
	}
	var c struct {
		PreapprovalID string `json:"preapproval_id"`
	}
	err := chamar(ComConta(ctx, ""), "cobrança", http.MethodGet, "/authorized_payments/"+id, "", nil, &c)
	return c.PreapprovalID, err
}
