package payment

import "testing"

// Sem MP_WEBHOOK_SECRET, a assinatura do webhook deve ser aceita só em teste
// (sandbox) e recusada em produção, para não liberar confirmação forjada.
func TestWebhookSemSegredoRecusaEmProducao(t *testing.T) {
	t.Setenv("MP_WEBHOOK_SECRET", "")

	t.Setenv("MP_SANDBOX", "true")
	t.Setenv("MP_ACCESS_TOKEN", "TEST-abc")
	if !VerifyWebhookSignature("", "", "123") {
		t.Error("em sandbox sem segredo, deveria aceitar")
	}

	t.Setenv("MP_SANDBOX", "false")
	t.Setenv("MP_ACCESS_TOKEN", "APP_USR-abc")
	if VerifyWebhookSignature("", "", "123") {
		t.Error("em produção sem segredo, deveria RECUSAR")
	}
}
