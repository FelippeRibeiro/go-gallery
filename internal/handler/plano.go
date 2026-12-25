package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	"github.com/google/uuid"
)

// Plano do fotógrafo: limites, conta que recebe as vendas e assinatura premium.

// fotografoDoSaaS valida o acesso às rotas de plano. Em caso de erro já responde.
func fotografoDoSaaS(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if tipo, _ := r.Context().Value(middleware.UserTipoKey).(string); tipo != "fotografo" {
		writeError(w, http.StatusForbidden, "apenas fotógrafos têm plano")
		return 0, false
	}
	if !plataforma.Atual(r.Context()).SaaS() {
		writeError(w, http.StatusNotFound, "esta plataforma não usa planos")
		return 0, false
	}
	return r.Context().Value(middleware.UserIDKey).(int64), true
}

type assinaturaDTO struct {
	Status          string     `json:"status"`
	Valor           string     `json:"valor"`
	Link            string     `json:"link,omitempty"` // só enquanto falta autorizar
	PagaAte         *time.Time `json:"paga_ate"`
	ProximaCobranca *time.Time `json:"proxima_cobranca"`
}

func ponteiro(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

// GET /api/plan
func GetPlan(w http.ResponseWriter, r *http.Request) {
	userID, ok := fotografoDoSaaS(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	assinatura, err := plataforma.AssinaturaVigente(ctx, userID)
	if err != nil {
		erroInterno(w, "erro ao buscar o plano", err)
		return
	}
	// Quem volta do Mercado Pago vê o plano ativo sem depender do webhook.
	if assinatura != nil && (assinatura.Status == "pending" || assinatura.Status == "authorized") && time.Since(assinatura.ConsultadaEm) > 5*time.Second {
		if err := sincronizarAssinatura(ctx, *assinatura); err != nil {
			fmt.Printf("[WARN] assinatura %d não consultada: %v\n", assinatura.ID, err)
		} else if assinatura, err = plataforma.AssinaturaVigente(ctx, userID); err != nil {
			erroInterno(w, "erro ao buscar o plano", err)
			return
		}
	}
	direitos, err := plataforma.DireitosDe(ctx, userID)
	if err != nil {
		erroInterno(w, "erro ao buscar o plano", err)
		return
	}
	uso, err := plataforma.UsoDe(ctx, userID)
	if err != nil {
		erroInterno(w, "erro ao buscar o plano", err)
		return
	}
	conta, err := plataforma.ContaAtiva(ctx, userID)
	if err != nil {
		erroInterno(w, "erro ao buscar o plano", err)
		return
	}

	cfg := plataforma.Atual(ctx)
	res := map[string]any{
		"premium":           direitos.Premium,
		"plano":             direitos.Plano,
		"gratis":            cfg.Gratis,
		"plano_premium":     cfg.Premium,
		"premium_preco":     payment.Centavos(cfg.PremiumPreco).String(),
		"premium_a_venda":   cfg.PremiumPreco > 0 && payment.Configured(),
		"uso":               uso,
		"conexao_permitida": payment.OAuthConfigurado(),
		"conta":             nil,
		"assinatura":        nil,
	}
	if conta != nil {
		res["conta"] = map[string]any{"mp_user_id": conta.MpUserID, "erro": conta.Erro, "conectada_em": conta.CriadoEm}
	}
	if assinatura != nil {
		d := assinaturaDTO{Status: assinatura.Status, Valor: assinatura.Valor, PagaAte: ponteiro(assinatura.PagaAte), ProximaCobranca: ponteiro(assinatura.ProximaCobranca)}
		if assinatura.Status == "pending" {
			d.Link = assinatura.Link
		}
		res["assinatura"] = d
	}
	writeJSON(w, http.StatusOK, res)
}

// ─── Conta que recebe ─────────────────────────────────────────────────────────

func retornoConexao() string { return apiBaseURL() + "/api/mp/callback" }

// POST /api/mp/connect — devolve o endereço da autorização no Mercado Pago.
func ConnectMP(w http.ResponseWriter, r *http.Request) {
	userID, ok := fotografoDoSaaS(w, r)
	if !ok {
		return
	}
	if !payment.OAuthConfigurado() {
		writeError(w, http.StatusServiceUnavailable, "a conexão com o Mercado Pago ainda não foi configurada nesta plataforma")
		return
	}
	if !limitePlano.permitir(fmt.Sprint(userID)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	link, err := plataforma.IniciarConexao(r.Context(), userID, retornoConexao())
	if err != nil {
		erroInterno(w, "erro ao iniciar a conexão", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": link})
}

// GET /api/mp/callback — o Mercado Pago traz o fotógrafo de volta com o código.
// É uma navegação: responde sempre com um redirecionamento para a tela do plano.
func CallbackMP(w http.ResponseWriter, r *http.Request) {
	voltar := func(resultado string) {
		http.Redirect(w, r, appBaseURL()+"/plan?conexao="+resultado, http.StatusSeeOther)
	}
	userID := usuarioDaSessao(r)
	if userID == 0 {
		http.Redirect(w, r, appBaseURL()+"/login?redirect="+url.QueryEscape("/plan"), http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	state, codigo := q.Get("state"), q.Get("code")
	if state == "" || codigo == "" || len(state) > 200 || len(codigo) > 500 {
		voltar("cancelada")
		return
	}
	err := plataforma.ConcluirConexao(r.Context(), userID, state, codigo, retornoConexao())
	switch {
	case errors.Is(err, plataforma.ErrAutorizacao):
		voltar("vencida")
	case err != nil:
		fmt.Printf("[WARN] conexão do Mercado Pago do usuário %d: %v\n", userID, err)
		voltar("erro")
	default:
		voltar("ok")
	}
}

// DELETE /api/mp/connect
func DisconnectMP(w http.ResponseWriter, r *http.Request) {
	userID, ok := fotografoDoSaaS(w, r)
	if !ok {
		return
	}
	if err := plataforma.Desconectar(r.Context(), userID); err != nil {
		erroInterno(w, "erro ao desconectar a conta", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ─── Assinatura premium ───────────────────────────────────────────────────────

// POST /api/plan/subscribe — devolve o link em que o fotógrafo autoriza a
// cobrança mensal. O e-mail precisa ser o da conta dele no Mercado Pago.
func Subscribe(w http.ResponseWriter, r *http.Request) {
	userID, ok := fotografoDoSaaS(w, r)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	endereco, err := validarEmail(req.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	cfg := plataforma.Atual(ctx)
	if cfg.PremiumPreco <= 0 || !payment.Configured() {
		writeError(w, http.StatusServiceUnavailable, "o plano premium não está à venda no momento")
		return
	}
	if !limitePlano.permitir(fmt.Sprint(userID)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}
	atual, err := plataforma.AssinaturaVigente(ctx, userID)
	if err == nil && atual != nil {
		if err = sincronizarAssinatura(ctx, *atual); err == nil {
			atual, err = plataforma.AssinaturaVigente(ctx, userID)
		}
	}
	if err != nil {
		fmt.Printf("[WARN] assinatura do usuário %d: %v\n", userID, err)
		writeError(w, http.StatusBadGateway, msgPagamentoFora)
		return
	}
	if atual != nil && (atual.Status == "authorized" || atual.Status == "paused") {
		writeError(w, http.StatusConflict, "você já tem uma assinatura")
		return
	}

	preco := payment.Centavos(cfg.PremiumPreco)
	referencia := "assinatura-" + uuid.NewString()
	id, err := plataforma.NovaAssinatura(ctx, userID, referencia, preco.String())
	if err != nil {
		erroInterno(w, "erro ao criar a assinatura", err)
		return
	}
	motivo := []rune(cfg.Nome + " - plano premium")
	a, err := payment.CriarAssinatura(ctx, payment.AssinaturaRequest{
		Reason: string(motivo[:min(len(motivo), 60)]), ExternalReference: referencia, PayerEmail: endereco,
		BackURL: appBaseURL() + "/plan", AutoRecurring: payment.Recorrencia{TransactionAmount: preco},
	})
	if err != nil {
		fmt.Printf("[WARN] assinatura do usuário %d não criada: %v\n", userID, err)
		if payment.Recusado(err) {
			writeError(w, http.StatusBadGateway, "o Mercado Pago não aceitou a assinatura — confira se o e-mail é o da sua conta do Mercado Pago")
			return
		}
		writeError(w, http.StatusBadGateway, msgPagamentoFora)
		return
	}
	if err := plataforma.VincularAssinatura(ctx, id, a.ID, a.InitPoint); err != nil {
		erroInterno(w, "erro ao criar a assinatura", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"init_point": a.InitPoint})
}

// POST /api/plan/cancel — encerra a cobrança. O premium continua até o fim do
// mês já pago.
func CancelSubscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := fotografoDoSaaS(w, r)
	if !ok {
		return
	}
	a, err := plataforma.AssinaturaVigente(r.Context(), userID)
	if err != nil {
		erroInterno(w, "erro ao cancelar a assinatura", err)
		return
	}
	if a == nil || a.Status == "cancelled" {
		writeError(w, http.StatusConflict, "você não tem uma assinatura ativa")
		return
	}
	if _, err = payment.CancelarAssinatura(r.Context(), a.PreapprovalID.String); err == nil {
		err = sincronizarAssinatura(r.Context(), *a)
	}
	if err != nil {
		fmt.Printf("[WARN] assinatura %d não cancelada: %v\n", a.ID, err)
		writeError(w, http.StatusBadGateway, msgPagamentoFora)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sincronizarAssinatura grava o estado que está no Mercado Pago, a única fonte
// que libera o premium.
func sincronizarAssinatura(ctx context.Context, local plataforma.Assinatura) error {
	a, err := payment.ObterAssinatura(ctx, local.PreapprovalID.String)
	if err != nil {
		return err
	}
	valor, err := payment.ParaCentavos(local.Valor)
	if err != nil {
		return err
	}
	if a.ExternalReference != local.Referencia || a.AutoRecurring.TransactionAmount != valor || a.AutoRecurring.CurrencyID != "BRL" ||
		a.AutoRecurring.Frequency != 1 || a.AutoRecurring.FrequencyType != "months" {
		return fmt.Errorf("assinatura %s difere da registrada", a.ID)
	}
	estado := plataforma.EstadoAssinatura{
		Status: a.Status, Cobrancas: a.Resumo.Quantidade, TotalCobrado: a.Resumo.Total.String(),
		ProximaCobranca: a.NextPaymentDate.Time,
	}
	if a.Resumo.Quantidade > 0 {
		estado.UltimaCobranca = a.Resumo.UltimaData.Time
	}
	if err := plataforma.AtualizarAssinatura(ctx, local.ID, estado); err != nil {
		return err
	}
	if a.Status == "authorized" {
		cancelarOutrasAssinaturas(ctx, local)
	}
	return nil
}

// cancelarOutrasAssinaturas encerra as que o usuário começou e não autorizou:
// o link delas ainda funcionaria e geraria uma segunda mensalidade.
func cancelarOutrasAssinaturas(ctx context.Context, vigente plataforma.Assinatura) {
	rows, err := db.GetDB().QueryContext(ctx, `SELECT id, mp_preapproval_id FROM assinaturas
		WHERE id_usuario = $1 AND id <> $2 AND status = 'pending' AND mp_preapproval_id IS NOT NULL LIMIT 20`, vigente.IDUsuario, vigente.ID)
	if err != nil {
		fmt.Printf("[WARN] assinaturas do usuário %d: %v\n", vigente.IDUsuario, err)
		return
	}
	outras := map[int64]string{}
	for rows.Next() {
		var id int64
		var mp string
		if rows.Scan(&id, &mp) == nil {
			outras[id] = mp
		}
	}
	rows.Close()
	for id, mp := range outras {
		if _, err := payment.CancelarAssinatura(ctx, mp); err != nil && !payment.NaoEncontrado(err) {
			fmt.Printf("[WARN] assinatura %d não encerrada: %v\n", id, err)
			continue
		}
		if _, err := db.GetDB().ExecContext(ctx, `UPDATE assinaturas SET status = 'cancelled' WHERE id = $1`, id); err != nil {
			fmt.Printf("[WARN] assinatura %d: %v\n", id, err)
		}
	}
}

// webhookAssinatura trata os avisos de assinatura e de cobrança mensal.
func webhookAssinatura(w http.ResponseWriter, r *http.Request, tipo, id string) {
	if !payment.Configured() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	var err error
	if tipo == "subscription_authorized_payment" {
		if !payment.IDPagamentoValido(id) {
			w.WriteHeader(http.StatusOK)
			return
		}
		id, err = payment.AssinaturaDaCobranca(r.Context(), id)
	}
	if err == nil && payment.IDAssinaturaValido(id) {
		var a plataforma.Assinatura
		if a, err = plataforma.AssinaturaPorPreapproval(r.Context(), id); err == nil {
			err = sincronizarAssinatura(r.Context(), a)
		}
	}
	if err != nil && !payment.NaoEncontrado(err) && !errors.Is(err, sql.ErrNoRows) {
		fmt.Printf("[WARN] webhook MP: assinatura %s: %v\n", id, err)
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// ConferirAssinaturas consulta as que não têm notícia recente, para o caso de um
// webhook perdido.
func ConferirAssinaturas(ctx context.Context) {
	if !payment.Configured() {
		return
	}
	lista, err := plataforma.AssinaturasParaConferir(ctx, time.Now().Add(-6*time.Hour), 200)
	if err != nil {
		fmt.Printf("[WARN] assinaturas: %v\n", err)
		return
	}
	for _, a := range lista {
		if err := sincronizarAssinatura(ctx, a); err != nil && ctx.Err() == nil {
			fmt.Printf("[WARN] assinatura %d não consultada: %v\n", a.ID, err)
		}
	}
}
