package payment

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// O sandbox separa os pagamentos de teste: só aparecem com X-Test-Token. O
// cabeçalho nunca pode sair com MP_SANDBOX desligado.
func TestModoDeTesteDoMP(t *testing.T) {
	var cabecalhos []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		teste := r.Header.Get("X-Test-Token")
		cabecalhos = append(cabecalhos, teste)
		switch {
		case r.URL.Path == "/v1/payments/search" && teste == "true":
			w.Write([]byte(`{"results":[{"id":1},{"id":2}]}`)) //nolint:errcheck
		case r.URL.Path == "/v1/payments/search":
			w.Write([]byte(`{"results":[{"id":2},{"id":3}]}`)) //nolint:errcheck
		case r.URL.Path == "/v1/payments/3" && teste == "true":
			w.WriteHeader(http.StatusNotFound) // cartão do Checkout Pro
		default:
			w.Write([]byte(`{"id":1}`)) //nolint:errcheck
		}
	}))
	defer srv.Close()
	t.Setenv("MP_API_BASE", srv.URL)
	t.Setenv("MP_ACCESS_TOKEN", "APP_USR-ficticio")
	ctx := context.Background()
	chamar := func() (n int) {
		t.Helper()
		cabecalhos = nil
		if _, err := CreatePixPayment(ctx, PixRequest{}, "chave"); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"1", "3"} {
			if _, err := GetPayment(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		achados, err := SearchPayments(ctx, "ref")
		if err != nil {
			t.Fatal(err)
		}
		return len(achados)
	}

	t.Setenv("MP_SANDBOX", "true")
	if n := chamar(); n != 3 {
		t.Errorf("busca no sandbox: %d pagamentos, esperado 3 sem repetição", n)
	}
	if cabecalhos[0] != "true" {
		t.Error("PIX de teste criado sem X-Test-Token")
	}
	for _, v := range []string{"", "false"} {
		t.Setenv("MP_SANDBOX", v)
		chamar()
		for i, h := range cabecalhos {
			if h != "" {
				t.Errorf("MP_SANDBOX=%q: chamada %d enviou X-Test-Token", v, i)
			}
		}
	}
}

func TestEnderecoDoCheckout(t *testing.T) {
	p := PreferenceResponse{InitPoint: "normal", SandboxInit: "sandbox"}
	t.Setenv("MP_SANDBOX", "true")
	for token, esperado := range map[string]string{"APP_USR-x": "normal", "TEST-x": "sandbox"} {
		t.Setenv("MP_ACCESS_TOKEN", token)
		if u := p.CheckoutURL(); u != esperado {
			t.Errorf("%s: %s, esperado %s", token, u, esperado)
		}
	}
}
