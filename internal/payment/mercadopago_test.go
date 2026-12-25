package payment

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParaCentavos(t *testing.T) {
	for s, quer := range map[string]Centavos{
		"0.00": 0, "10": 1000, "10.1": 1010, "19.99": 1999, "0.29": 29, "1.005": 101, "1e2": 10000, "-3.50": -350, "99999999.99": 9999999999,
	} {
		if v, err := ParaCentavos(s); err != nil || v != quer {
			t.Errorf("%q = %d (%v), esperado %d", s, v, err, quer)
		}
	}
	for _, s := range []string{"", "abc", "1/3", "0x10", "1e999999999", "NaN", strings.Repeat("9", 40)} {
		if v, err := ParaCentavos(s); err == nil {
			t.Errorf("%q deveria falhar, deu %d", s, v)
		}
	}
	b, _ := json.Marshal(map[string]Centavos{"v": 1905})
	if string(b) != `{"v":19.05}` {
		t.Errorf("JSON %s", b)
	}
}

func TestNotificationURLSoHTTPSPublico(t *testing.T) {
	t.Setenv("MP_API_BASE", "")
	for _, u := range []string{"", "http://localhost:8080", "https://localhost", "http://loja.com", "https://127.0.0.1", "https://192.168.0.5", "https://api.internal", "https://servidor"} {
		if v := NotificationURL(u, 0); v != "" {
			t.Errorf("%q gerou %q", u, v)
		}
	}
	if v := NotificationURL("https://loja.com/", 0); !strings.HasPrefix(v, "https://loja.com/api/webhooks/mercadopago") {
		t.Errorf("URL pública gerou %q", v)
	}
}

func TestRetorno(t *testing.T) {
	t.Setenv("MP_API_BASE", "")
	if b, auto := Retorno("http://localhost:8080/orders/1"); b != nil || auto != "" {
		t.Error("o MP não aceita back_urls locais")
	}
	if b, auto := Retorno("http://loja.com/orders/1"); b == nil || auto != "" {
		t.Error("http público: back_urls sem auto_return")
	}
	if b, auto := Retorno("https://loja.com/orders/1"); b == nil || auto != "approved" {
		t.Error("https público: back_urls com auto_return")
	}
	t.Setenv("MP_API_BASE", "http://127.0.0.1:8099")
	if b, auto := Retorno("http://localhost:8080/orders/1"); b == nil || auto != "" {
		t.Error("com o simulador o retorno local vale, sem auto_return")
	}
}

func TestMPAPIBaseSoLocal(t *testing.T) {
	t.Setenv("MP_ACCESS_TOKEN", "x")
	for _, u := range []string{"http://127.0.0.1:1", "http://localhost:8099", "http://host.docker.internal:8099", "http://[::1]:8099", ""} {
		t.Setenv("MP_API_BASE", u)
		if !Configured() {
			t.Errorf("%q deveria ser aceita", u)
		}
	}
	for _, u := range []string{"https://evil.com", "http://localhost.evil.com", "http://localhost@evil.com", "http://10.0.0.1", "ftp://localhost", "localhost:8099"} {
		t.Setenv("MP_API_BASE", u)
		if Configured() {
			t.Errorf("%q deveria ser recusada", u)
		}
	}
}

func TestAssinaturaWebhook(t *testing.T) {
	t.Setenv("MP_WEBHOOK_SECRET", "segredo")
	sig := "ts=1742505638683,v1=" + AssinarWebhook("segredo", "123", "req", "1742505638683")
	if !VerifyWebhookSignature(sig, "req", "123") {
		t.Error("assinatura válida recusada")
	}
	if VerifyWebhookSignature(sig, "req", "124") || VerifyWebhookSignature(sig, "outro", "123") || VerifyWebhookSignature("", "req", "123") {
		t.Error("assinatura inválida aceita")
	}
	// HMAC-SHA256 calculado à parte com openssl.
	const externo = "fad3846a9e72bc3d28182b47fca2238208b3355d1999dbcfd382be390a273757"
	if v := AssinarWebhook("segredo", "123", "req", "1742505638683"); v != externo {
		t.Errorf("manifesto mudou: %s", v)
	}
}

func TestTaxaELiquido(t *testing.T) {
	ler := func(s string) *Payment {
		var p Payment
		if err := json.Unmarshal([]byte(s), &p); err != nil {
			t.Fatal(err)
		}
		return &p
	}
	base := `"transaction_amount":100,"date_approved":"2026-01-02T10:00:00.000-04:00"`
	if tx, l, ok := ler(`{"status":"approved",` + base + `,"transaction_details":{"net_received_amount":95.02}}`).TaxaELiquido(); !ok || tx != 498 || l != 9502 {
		t.Errorf("líquido informado: %v %v %v", tx, l, ok)
	}
	if tx, l, ok := ler(`{"status":"refunded",` + base + `,"transaction_amount_refunded":100,"fee_details":[{"amount":4.98,"fee_payer":"collector"},{"amount":9,"fee_payer":"payer"}]}`).TaxaELiquido(); !ok || tx != 498 || l != 9502 {
		t.Errorf("fee_details: %v %v %v", tx, l, ok)
	}
	if _, _, ok := ler(`{"status":"approved",` + base + `}`).TaxaELiquido(); ok {
		t.Error("taxa ausente não é zero")
	}
}

func TestDataDoMP(t *testing.T) {
	var d Data
	for _, s := range []string{`"2022-11-17T09:37:52.000-04:00"`, `"2022-11-17T09:37:52.000-0400"`} {
		if err := d.UnmarshalJSON([]byte(s)); err != nil || !d.Equal(time.Date(2022, 11, 17, 13, 37, 52, 0, time.UTC)) {
			t.Errorf("%s = %v", s, d)
		}
	}
	if b, _ := d.MarshalJSON(); !strings.Contains(string(b), ".000") {
		t.Errorf("formato %s", b)
	}
}
