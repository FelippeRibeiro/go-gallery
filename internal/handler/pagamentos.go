package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/email"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
)

// Sincronização dos pedidos com o Mercado Pago: o webhook, a tela do pedido e a
// criação de pagamentos passam todos por sincronizarPagamentos.

const (
	statusPendente  = "pendente"
	statusPago      = "pago"
	statusFalhou    = "falhou"
	statusEstornado = "estornado"
)

// podePagar informa se o pedido ainda aceita um pagamento.
func podePagar(status string) bool { return status == statusPendente || status == statusFalhou }

// referenciaPedido devolve a external_reference do pedido: o UUID gravado em
// `referencia` ou, para pedidos antigos (pré-migração), o ID numérico.
func referenciaPedido(p *db.Pedido) string {
	if p.Referencia.Valid && p.Referencia.String != "" {
		return p.Referencia.String
	}
	return strconv.FormatInt(p.ID, 10)
}

// pagamentoConfere valida que o pagamento corresponde ao pedido: referência,
// moeda e valor exatos. Sem isso, um pagamento antigo da mesma conta MP com a
// mesma external_reference (ex.: IDs numéricos reaproveitados após reset do
// banco) marcaria o pedido errado como pago.
func pagamentoConfere(pedido *db.Pedido, pay *payment.Payment) bool {
	if pay.ID == 0 || pay.ExternalReference != referenciaPedido(pedido) {
		return false
	}
	total, err := payment.ParaCentavos(pedido.ValorTotal)
	if err != nil {
		return false
	}
	if pay.CurrencyID != "BRL" || pay.TransactionAmount != total {
		fmt.Printf("[WARN] pagamento %d ignorado: %s %s difere do pedido %d (BRL %s)\n",
			pay.ID, pay.CurrencyID, pay.TransactionAmount, pedido.ID, total)
		return false
	}
	return true
}

// calcularStatus decide o status do pedido a partir de todos os seus
// pagamentos e devolve também o ID do que o quitou. Regras:
//   - qualquer pagamento quitado deixa o pedido pago;
//   - um pedido pago só vira estornado se o pagamento que o quitou voltou ao
//     comprador e nenhum outro o cobre; recusas e cancelamentos não o rebaixam.
func calcularStatus(pedido *db.Pedido, pagamentos []db.Pagamento, agora time.Time) (status, pagador string) {
	atualID := pedido.MpPaymentID.String
	var atual, quitado, estornado *db.Pagamento
	aberto := false
	for i := range pagamentos {
		pg := &pagamentos[i]
		if pg.MpPaymentID == atualID {
			atual = pg
		}
		switch {
		case payment.Quitado(pg.Status, pg.StatusDetalhe):
			if quitado == nil || pg.MpPaymentID == atualID {
				quitado = pg
			}
		case payment.Estornado(pg.Status, pg.StatusDetalhe):
			estornado = pg
		case payment.EmAberto(pg.Status):
			aberto = aberto || !pg.ExpiraEm.Valid || pg.ExpiraEm.Time.After(agora)
		}
	}

	if quitado != nil {
		return statusPago, quitado.MpPaymentID
	}
	switch pedido.Status {
	case statusPago:
		if atual != nil && payment.Estornado(atual.Status, atual.StatusDetalhe) {
			return statusEstornado, atual.MpPaymentID
		}
		return statusPago, ""
	case statusEstornado:
		return statusEstornado, ""
	}
	if aberto {
		return statusPendente, ""
	}
	if estornado != nil {
		return statusEstornado, estornado.MpPaymentID
	}
	if n := len(pagamentos); n > 0 {
		if s := pagamentos[n-1].Status; s == "rejected" || s == "cancelled" {
			return statusFalhou, ""
		}
	}
	return pedido.Status, ""
}

func dataOpcional(t time.Time) sql.NullTime { return sql.NullTime{Time: t, Valid: !t.IsZero()} }

func salvarPagamento(ctx context.Context, q *db.Queries, pedidoID int64, pay *payment.Payment) error {
	agora := time.Now()
	criado, atualizado := pay.DateCreated.Time, pay.DateLastUpdated.Time
	if criado.IsZero() {
		criado = agora
	}
	if atualizado.IsZero() {
		atualizado = agora
	}
	estornado := pay.AmountRefunded
	var estornadoEm sql.NullTime
	if payment.Estornado(pay.Status, pay.StatusDetail) {
		estornado = pay.TransactionAmount
	}
	if estornado > 0 {
		estornadoEm = dataOpcional(atualizado)
	}
	var taxa, liquido sql.NullString
	if t, l, ok := pay.TaxaELiquido(); ok {
		taxa = sql.NullString{String: t.String(), Valid: true}
		liquido = sql.NullString{String: l.String(), Valid: true}
	}
	return q.SalvarPagamento(ctx, db.SalvarPagamentoParams{
		IDPedido:       pedidoID,
		MpPaymentID:    strconv.FormatInt(pay.ID, 10),
		Metodo:         pay.PaymentMethodID,
		Tipo:           pay.PaymentTypeID,
		Status:         pay.Status,
		StatusDetalhe:  pay.StatusDetail,
		ValorBruto:     pay.TransactionAmount.String(),
		ValorTaxa:      taxa,
		ValorLiquido:   liquido,
		ValorEstornado: estornado.String(),
		CriadoEm:       criado,
		AprovadoEm:     dataOpcional(pay.DateApproved.Time),
		EstornadoEm:    estornadoEm,
		ExpiraEm:       dataOpcional(pay.DateOfExpiration.Time),
		AtualizadoEm:   atualizado,
	})
}

// sincronizarPagamentos grava os pagamentos recebidos do MP e recalcula o
// status do pedido numa única transação, com a linha do pedido travada: webhook
// e tela do pedido simultâneos não se atropelam, e o e-mail de confirmação sai
// uma única vez. Atualiza *pedido.
func sincronizarPagamentos(ctx context.Context, pedido *db.Pedido, pagamentos []payment.Payment) error {
	tx, err := db.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	q := db.GetQueries().WithTx(tx)

	atual, err := q.ObterPedidoParaAtualizar(ctx, pedido.ID)
	if err != nil {
		return err
	}
	dono, err := donoDaConta(ctx, tx, &atual)
	if err != nil {
		return err
	}
	for i := range pagamentos {
		if !pagamentoConfere(&atual, &pagamentos[i]) || !recebidoPor(&pagamentos[i], dono) {
			continue
		}
		if err := salvarPagamento(ctx, q, atual.ID, &pagamentos[i]); err != nil {
			return err
		}
	}
	if err := q.EncerrarTentativaPixTerminada(ctx, atual.ID); err != nil {
		return err
	}
	registrados, err := q.ListarPagamentosPedido(ctx, atual.ID)
	if err != nil {
		return err
	}

	novo, pagador := calcularStatus(&atual, registrados, time.Now())
	virouPago := novo == statusPago && atual.Status != statusPago
	if novo != atual.Status || (pagador != "" && pagador != atual.MpPaymentID.String) {
		var pagoEm sql.NullTime
		if novo == statusPago || novo == statusEstornado {
			pagoEm = dataOpcional(time.Now())
			for _, pg := range registrados {
				if pg.MpPaymentID == pagador && pg.AprovadoEm.Valid {
					pagoEm = pg.AprovadoEm
				}
			}
		}
		if err := q.AtualizarStatusPedido(ctx, atual.ID, novo, pagador, pagoEm); err != nil {
			return err
		}
	}
	if virouPago {
		if err := vincularComprador(ctx, q, &atual); err != nil {
			return err
		}
	}
	if atual, err = q.ObterPedidoPorID(ctx, atual.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if atual.Status == statusEstornado && pedido.Status != statusEstornado {
		fmt.Printf("[INFO] pedido %d estornado: downloads bloqueados\n", atual.ID)
	}
	*pedido = atual
	if virouPago {
		avisarPagamento(ctx, pedido)
		fecharSobrasEmSegundoPlano(ctx, atual)
	}
	return nil
}

// vincularComprador dá ao comprador acesso ao álbum (idempotente): ele aparece
// no painel dele como os álbuns de convite.
func vincularComprador(ctx context.Context, q *db.Queries, pedido *db.Pedido) error {
	_, err := q.AssociarClienteAlbum(ctx, pedido.IDCliente, pedido.IDAlbum)
	if errors.Is(err, sql.ErrNoRows) { // vínculo já existia
		return nil
	}
	return err
}

// avisarPagamento envia o e-mail de confirmação sem atrasar a resposta.
func avisarPagamento(ctx context.Context, pedido *db.Pedido) {
	queries := db.GetQueries()
	usuario, err := queries.ObterUsuarioPorID(ctx, pedido.IDCliente)
	if err != nil {
		fmt.Printf("[WARN] pedido %d pago, mas sem e-mail de confirmação: %v\n", pedido.ID, err)
		return
	}
	album, err := queries.ObterAlbumPorIDIncluindoInativo(ctx, pedido.IDAlbum)
	if err != nil {
		fmt.Printf("[WARN] pedido %d pago, mas sem e-mail de confirmação: %v\n", pedido.ID, err)
		return
	}
	downloadURL := fmt.Sprintf("%s/orders/%d", appBaseURL(), pedido.ID)
	// Compra sem conta: o link mágico abre a sessão, pois não há senha para logar.
	if pedido.AcessoToken.Valid && !usuario.SenhaHash.Valid {
		downloadURL = email.LinkAcessoPedido(pedido.AcessoToken.String)
	}
	go func() {
		if err := email.EnviarConfirmacaoPedido(usuario.Email, album.Titulo, downloadURL); err != nil {
			fmt.Printf("[WARN] falha ao enviar email de pagamento: %v\n", err)
		}
	}()
}

// pedidoGratuito informa se não há nada a cobrar (o MP recusa valor zero).
func pedidoGratuito(pedido *db.Pedido) bool {
	total, err := payment.ParaCentavos(pedido.ValorTotal)
	return err == nil && total == 0
}

// concluirGratuito marca como pago um pedido de valor zero, sem o gateway.
func concluirGratuito(ctx context.Context, pedido *db.Pedido) error {
	tx, err := db.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	q := db.GetQueries().WithTx(tx)
	n, err := q.ConcluirPedidoGratuito(ctx, pedido.ID)
	if err != nil {
		return err
	}
	if n > 0 {
		if err := vincularComprador(ctx, q, pedido); err != nil {
			return err
		}
	}
	atual, err := q.ObterPedidoPorID(ctx, pedido.ID)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*pedido = atual
	if n > 0 {
		avisarPagamento(ctx, pedido)
	}
	return nil
}

// ─── Reconciliação ────────────────────────────────────────────────────────────

const (
	intervaloPendente = 3 * time.Second  // a tela do pedido consulta a cada 4s
	intervaloPago     = 10 * time.Minute // procura estornos quando o webhook não chega
)

// consultas guarda a última consulta ao MP por pedido, para o polling de várias
// abas e o download de muitas fotos não virarem uma chamada ao MP cada.
var consultas = struct {
	sync.Mutex
	ultima map[int64]time.Time
}{ultima: map[int64]time.Time{}}

func consultaLiberada(pedidoID int64, intervalo time.Duration) bool {
	agora := time.Now()
	consultas.Lock()
	defer consultas.Unlock()
	if agora.Sub(consultas.ultima[pedidoID]) < intervalo {
		return false
	}
	if len(consultas.ultima) > 5000 {
		for id, t := range consultas.ultima {
			if agora.Sub(t) > intervaloPago {
				delete(consultas.ultima, id)
			}
		}
	}
	consultas.ultima[pedidoID] = agora
	return true
}

// reconciliarPagamento consulta o Mercado Pago e sincroniza o pedido. Confirma
// o pagamento mesmo quando o webhook não alcança o servidor (ex.: dev em
// localhost, sem túnel público). forcar ignora o intervalo mínimo entre
// consultas.
func reconciliarPagamento(ctx context.Context, pedido *db.Pedido, forcar bool) error {
	if podePagar(pedido.Status) && pedidoGratuito(pedido) {
		b, err := bloqueioDoPedido(ctx, pedido)
		if err != nil || b != nil {
			return err
		}
		return concluirGratuito(ctx, pedido)
	}
	if !payment.Configured() {
		return nil
	}

	ctx, err := ctxDoPedido(ctx, pedido)
	if err != nil {
		return err
	}
	if pedido.Status == statusPago {
		if !payment.IDPagamentoValido(pedido.MpPaymentID.String) || !consultaLiberada(pedido.ID, intervaloPago) {
			return nil
		}
		fecharSobrasEmSegundoPlano(ctx, *pedido) // caso não tenha dado certo na hora
		pay, err := payment.GetPayment(ctx, pedido.MpPaymentID.String)
		if payment.NaoEncontrado(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return sincronizarPagamentos(ctx, pedido, []payment.Payment{*pay})
	}
	if !podePagar(pedido.Status) {
		return nil
	}
	if !pedido.MpPreferenceID.Valid && !pedido.MpPaymentID.Valid && pedido.PixTentativa == 0 {
		return nil // nenhum pagamento foi iniciado
	}
	if !forcar && !consultaLiberada(pedido.ID, intervaloPendente) {
		return nil
	}

	var encontrados []payment.Payment
	vistos := map[string]bool{}
	// A busca pela referência acha qualquer pagamento do pedido: PIX, cartão ou
	// tentativas anteriores. Pedidos legados sem UUID não a usam: o ID numérico
	// colide com pagamentos antigos da conta.
	if pedido.Referencia.Valid && pedido.Referencia.String != "" {
		var err error
		if encontrados, err = payment.SearchPayments(ctx, pedido.Referencia.String); err != nil {
			return err
		}
		for _, p := range encontrados {
			vistos[strconv.FormatInt(p.ID, 10)] = true
		}
	}
	// A busca do MP pode demorar a indexar: consulta direto os que já conhecemos.
	registrados, err := db.GetQueries().ListarPagamentosPedido(ctx, pedido.ID)
	if err != nil {
		return err
	}
	var conhecidos []string
	if payment.IDPagamentoValido(pedido.MpPaymentID.String) {
		conhecidos = append(conhecidos, pedido.MpPaymentID.String)
	}
	for _, pg := range registrados {
		if payment.EmAberto(pg.Status) {
			conhecidos = append(conhecidos, pg.MpPaymentID)
		}
	}
	for _, id := range conhecidos {
		if vistos[id] {
			continue
		}
		vistos[id] = true
		pay, err := payment.GetPayment(ctx, id)
		if payment.NaoEncontrado(err) {
			if err := db.GetQueries().DescartarPagamentoPendente(ctx, id); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		encontrados = append(encontrados, *pay)
	}
	return sincronizarPagamentos(ctx, pedido, encontrados)
}

// reconciliarOuAvisar é a versão das telas de consulta: se o MP estiver fora do
// ar, elas mostram o que está gravado.
func reconciliarOuAvisar(ctx context.Context, pedido *db.Pedido, forcar bool) {
	if err := reconciliarPagamento(ctx, pedido, forcar); err != nil && ctx.Err() == nil {
		fmt.Printf("[WARN] pedido %d: falha ao consultar o Mercado Pago: %v\n", pedido.ID, err)
	}
}

// ─── PIX ──────────────────────────────────────────────────────────────────────

const (
	// O MP aceita expiração entre 30 minutos e 30 dias.
	validadePix   = time.Hour
	validadeMinMP = 31 * time.Minute
)

var (
	errPedidoFinalizado = errors.New("pedido não aceita mais pagamento")
	errPixIndisponivel  = errors.New("tentativa de PIX encerrada")
)

func pixAberto(pg *db.Pagamento) bool {
	return pg.Metodo == "pix" && pg.Status == "pending" && pg.ExpiraEm.Valid && pg.ExpiraEm.Time.After(time.Now())
}

// obterPix devolve o PIX ainda válido do pedido ou cria um. Um QR por vez: o
// cliente que clica de novo (ou recarrega a página) recebe o mesmo, e não corre
// o risco de pagar dois.
func obterPix(ctx context.Context, pedido *db.Pedido, req payment.PixRequest) (*payment.Payment, error) {
	queries := db.GetQueries()
	ctx, err := ctxDoPedido(ctx, pedido)
	if err != nil {
		return nil, err
	}
	registrados, err := queries.ListarPagamentosPedido(ctx, pedido.ID)
	if err != nil {
		return nil, err
	}
	for i := range registrados {
		pg := &registrados[i]
		if pixAberto(pg) {
			pay, err := payment.GetPayment(ctx, pg.MpPaymentID)
			if err != nil {
				return nil, err
			}
			if err := sincronizarPagamentos(ctx, pedido, []payment.Payment{*pay}); err != nil {
				return nil, err
			}
			if !podePagar(pedido.Status) {
				return nil, errPedidoFinalizado
			}
			if pay.Status == "pending" && pay.PointOfInteraction.TransactionData.QRCode != "" {
				return pay, nil
			}
		}
	}

	agora := time.Now().Truncate(time.Second)
	var tentativa int64
	var expira time.Time
	err = reservarPagamento(ctx, pedido, func(q *db.Queries, _ *db.Pedido) (err error) {
		tentativa, expira, err = q.ReservarTentativaPix(ctx, pedido.ID, agora.Add(validadeMinMP), agora.Add(validadePix))
		return err
	})
	if err != nil {
		return nil, err
	}
	req.DateOfExpiration = payment.Data{Time: expira.UTC()}
	pay, err := payment.CreatePixPayment(ctx, req, fmt.Sprintf("pix-%s-%d", referenciaPedido(pedido), tentativa))
	if err != nil {
		// Recusa definitiva: a próxima tentativa não pode repetir a chave. Em
		// timeout ela é mantida, porque o PIX pode ter sido criado.
		if payment.Recusado(err) {
			if e := queries.EncerrarTentativaPix(ctx, pedido.ID, tentativa); e != nil {
				fmt.Printf("[WARN] pedido %d: %v\n", pedido.ID, e)
			}
		}
		return nil, err
	}
	if !pagamentoConfere(pedido, pay) {
		return nil, fmt.Errorf("pagamento %d criado com dados diferentes do pedido %d", pay.ID, pedido.ID)
	}
	if pay.DateOfExpiration.IsZero() {
		pay.DateOfExpiration = req.DateOfExpiration
	}
	if err := sincronizarPagamentos(ctx, pedido, []payment.Payment{*pay}); err != nil {
		return nil, err
	}
	if !podePagar(pedido.Status) {
		fecharSobrasEmSegundoPlano(ctx, *pedido) // o pedido foi pago enquanto o PIX era criado
		return nil, errPedidoFinalizado
	}
	if pay.Status != "pending" || pay.PointOfInteraction.TransactionData.QRCode == "" {
		if err := queries.EncerrarTentativaPix(ctx, pedido.ID, tentativa); err != nil {
			return nil, err
		}
		return nil, errPixIndisponivel
	}
	return pay, nil
}

// ─── Quem pode pagar ──────────────────────────────────────────────────────────

// bloqueio explica por que um pedido em aberto não pode mais ser pago.
type bloqueio struct {
	status int
	msg    string
}

// bloqueioDoPedido confere de novo, na hora de pagar, o que valia quando o
// pedido foi criado; nil = liberado. Só impede começar um pagamento: o que o MP
// já aprovou é sempre reconhecido.
func bloqueioDoPedido(ctx context.Context, pedido *db.Pedido) (*bloqueio, error) {
	queries := db.GetQueries()
	album, err := queries.ObterAlbumPorIDIncluindoInativo(ctx, pedido.IDAlbum)
	if err != nil {
		return nil, err
	}
	if !album.Ativo {
		return &bloqueio{http.StatusConflict, "este álbum não está mais disponível, e o pedido não pode ser pago"}, nil
	}
	if !album.Publico {
		temAcesso, err := queries.VerificarAcessoClienteAlbum(ctx, pedido.IDCliente, pedido.IDAlbum)
		if err != nil {
			return nil, err
		}
		if !temAcesso {
			return &bloqueio{http.StatusForbidden, "você não tem mais acesso a este álbum — fale com o fotógrafo"}, nil
		}
	}
	removida, err := queries.PedidoTemFotoRemovida(ctx, pedido.ID)
	if err != nil {
		return nil, err
	}
	if removida {
		return &bloqueio{http.StatusConflict, "uma ou mais fotos deste pedido saíram do álbum — volte ao álbum e faça um novo pedido"}, nil
	}
	var comprada bool
	if album.Lote {
		comprada, err = queries.ClienteComprouAlbum(ctx, pedido.IDCliente, pedido.IDAlbum)
	} else {
		comprada, err = queries.PedidoTemFotoJaComprada(ctx, pedido.ID)
	}
	if err != nil {
		return nil, err
	}
	if comprada {
		return &bloqueio{http.StatusConflict, msgJaComprada}, nil
	}
	_, b, err := bloqueioDoRecebedor(ctx, pedido, &album)
	return b, err
}

const msgJaComprada = "você já comprou fotos deste pedido em outra compra — volte ao álbum e faça um novo pedido só com as que faltam"

var errJaComprada = errors.New("fotos já compradas em outro pedido")

// errOutroPedido: outro pedido com as mesmas fotos ainda pode ser pago.
type errOutroPedido struct{ id int64 }

func (e *errOutroPedido) Error() string { return fmt.Sprintf("pagamento em aberto no pedido %d", e.id) }

// checkoutAberto informa se o checkout do pedido ainda pode receber pagamento.
// Sem prazo gravado é um checkout antigo, que não expira.
func checkoutAberto(p *db.Pedido) bool {
	if !p.MpPreferenceExpiraEm.Valid {
		return p.MpPreferenceID.Valid
	}
	return p.MpPreferenceExpiraEm.Time.After(time.Now())
}

// reservarPagamento executa reservar, que deve gravar no pedido o prazo do
// pagamento a ser criado, só se nenhum outro pedido do cliente com as mesmas
// fotos puder ser pago. A trava por cliente e álbum faz com que, de dois
// pedidos concorrentes, só um passe.
func reservarPagamento(ctx context.Context, pedido *db.Pedido, reservar func(*db.Queries, *db.Pedido) error) error {
	tentar := func() ([]db.Pedido, error) {
		tx, err := db.GetDB().BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
		q := db.GetQueries().WithTx(tx)
		if err := q.TravarPedidosClienteAlbum(ctx, pedido.IDCliente, pedido.IDAlbum); err != nil {
			return nil, err
		}
		concorrentes, err := q.PedidosConcorrentes(ctx, pedido.ID)
		if err != nil || len(concorrentes) > 0 {
			return concorrentes, err
		}
		atual, err := q.ObterPedidoParaAtualizar(ctx, pedido.ID)
		if err != nil {
			return nil, err
		}
		if !podePagar(atual.Status) {
			return nil, errPedidoFinalizado
		}
		if err := reservar(q, &atual); err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	}

	var ultimo int64
	for range 3 {
		concorrentes, err := tentar()
		if err != nil || len(concorrentes) == 0 {
			return err
		}
		for i := range concorrentes {
			ultimo = concorrentes[i].ID
			if err := liberarConcorrente(ctx, &concorrentes[i]); err != nil {
				return err
			}
		}
	}
	return &errOutroPedido{ultimo}
}

// liberarConcorrente confere no MP se o outro pedido ainda pode ser pago. Um
// checkout apenas aberto é encerrado, para o cliente que desistiu dele não ficar
// preso; já um PIX gerado ou um cartão em análise impedem o novo pagamento.
func liberarConcorrente(ctx context.Context, outro *db.Pedido) error {
	if err := reconciliarPagamento(ctx, outro, true); err != nil {
		return err
	}
	if outro.Status == statusPago {
		return errJaComprada
	}
	if !podePagar(outro.Status) {
		return nil
	}
	pagamentos, err := db.GetQueries().ListarPagamentosPedido(ctx, outro.ID)
	if err != nil {
		return err
	}
	for i := range pagamentos {
		if emAbertoNoPrazo(&pagamentos[i]) {
			return &errOutroPedido{outro.ID}
		}
	}
	if outro.PixExpiraEm.Valid && outro.PixExpiraEm.Time.After(time.Now()) {
		return &errOutroPedido{outro.ID} // PIX sendo criado
	}
	if checkoutAberto(outro) {
		if !outro.MpPreferenceID.Valid {
			return &errOutroPedido{outro.ID} // checkout sendo criado
		}
		if err := fecharCheckout(ctx, outro); err != nil {
			fmt.Printf("[WARN] pedido %d: checkout não encerrado: %v\n", outro.ID, err)
			return &errOutroPedido{outro.ID}
		}
		// Ele pode ter sido pago entre a consulta e o encerramento.
		if err := reconciliarPagamento(ctx, outro, true); err != nil {
			return err
		}
		if outro.Status == statusPago {
			return errJaComprada
		}
	}
	return nil
}

func emAbertoNoPrazo(pg *db.Pagamento) bool {
	return payment.EmAberto(pg.Status) && (!pg.ExpiraEm.Valid || pg.ExpiraEm.Time.After(time.Now()))
}

func fecharCheckout(ctx context.Context, pedido *db.Pedido) error {
	ctx, err := ctxDoPedido(ctx, pedido)
	if err != nil {
		return err
	}
	if err := payment.ExpirarPreference(ctx, pedido.MpPreferenceID.String); err != nil {
		return err
	}
	return db.GetQueries().FecharPreferenciaPedido(ctx, pedido.ID, pedido.MpPreferenceID)
}

// sobras conta os encerramentos em andamento; os testes esperam por eles.
var sobras sync.WaitGroup

// fecharSobrasEmSegundoPlano encerra o que ainda poderia ser pago num pedido já
// pago: o checkout aberto e outros pagamentos pendentes. É só prevenção: uma
// falha não muda o pedido, e um pagamento a mais aparece no financeiro como
// duplicado.
func fecharSobrasEmSegundoPlano(ctx context.Context, pedido db.Pedido) {
	if !payment.Configured() || pedido.Status != statusPago {
		return
	}
	ctx, cancelar := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	sobras.Add(1)
	go func() {
		defer sobras.Done()
		defer cancelar()
		ctx, err := ctxDoPedido(ctx, &pedido)
		if err != nil {
			fmt.Printf("[WARN] pedido %d: %v\n", pedido.ID, err)
			return
		}
		if pedido.MpPreferenceID.Valid && checkoutAberto(&pedido) {
			if err := fecharCheckout(ctx, &pedido); err != nil {
				fmt.Printf("[WARN] pedido %d pago, mas o checkout continua aberto: %v\n", pedido.ID, err)
			}
		}
		pagamentos, err := db.GetQueries().ListarPagamentosPedido(ctx, pedido.ID)
		if err != nil {
			fmt.Printf("[WARN] pedido %d: %v\n", pedido.ID, err)
			return
		}
		for i := range pagamentos {
			pg := &pagamentos[i]
			if pg.MpPaymentID == pedido.MpPaymentID.String || !emAbertoNoPrazo(pg) {
				continue
			}
			pay, err := payment.CancelPayment(ctx, pg.MpPaymentID)
			if err == nil {
				err = sincronizarPagamentos(ctx, &pedido, []payment.Payment{*pay})
			}
			if err != nil {
				fmt.Printf("[WARN] pedido %d pago, mas o pagamento %s continua aberto: %v\n", pedido.ID, pg.MpPaymentID, err)
			}
		}
	}()
}

// ─── Dados de pagamento para a tela do pedido ─────────────────────────────────

type pagamentoAberto struct {
	Metodo           string     `json:"metodo"`
	ExpiraEm         *time.Time `json:"expira_em"`
	SegundosRestante *int64     `json:"segundos_restantes"`
}

type infoPagamento struct {
	Configurado bool `json:"configurado"`
	// Simulado: o gateway é o simulador local, nenhum dinheiro é cobrado.
	Simulado bool `json:"simulado"`
	// RetornoAoSite: o checkout consegue trazer o cliente de volta ao pedido.
	RetornoAoSite bool             `json:"retorno_ao_site"`
	EmAberto      *pagamentoAberto `json:"em_aberto"`
	MotivoRecusa  string           `json:"motivo_recusa,omitempty"`
	// Bloqueio: por que o pedido não pode mais ser pago (ex.: álbum excluído).
	Bloqueio string `json:"bloqueio,omitempty"`
}

func segundosAte(t time.Time) int64 { return max(0, int64(time.Until(t).Seconds())) }

func infoDoPagamento(pedido *db.Pedido, pagamentos []db.Pagamento) infoPagamento {
	retorno, _ := payment.Retorno(urlPedido(pedido.ID))
	info := infoPagamento{
		Configurado:   payment.Configured(),
		Simulado:      payment.Simulado(),
		RetornoAoSite: retorno != nil,
	}
	if !podePagar(pedido.Status) {
		return info
	}
	for i := range pagamentos {
		pg := &pagamentos[i]
		if !payment.EmAberto(pg.Status) || (pg.ExpiraEm.Valid && pg.ExpiraEm.Time.Before(time.Now())) {
			continue
		}
		info.EmAberto = &pagamentoAberto{Metodo: pg.Metodo}
		if pg.ExpiraEm.Valid {
			t, s := pg.ExpiraEm.Time, segundosAte(pg.ExpiraEm.Time)
			info.EmAberto.ExpiraEm, info.EmAberto.SegundosRestante = &t, &s
		}
	}
	if pedido.Status == statusFalhou && len(pagamentos) > 0 {
		info.MotivoRecusa = motivoRecusa(pagamentos[len(pagamentos)-1])
	}
	return info
}

// motivoRecusa traduz o status_detail do MP numa orientação para o cliente.
func motivoRecusa(pg db.Pagamento) string {
	switch d := pg.StatusDetalhe; {
	case pg.Status == "cancelled":
		return "O pagamento anterior expirou ou foi cancelado."
	case d == "cc_rejected_insufficient_amount":
		return "O cartão não tem limite suficiente."
	case strings.HasPrefix(d, "cc_rejected_bad_filled"):
		return "Algum dado do cartão foi digitado incorretamente."
	case d == "cc_rejected_call_for_authorize":
		return "O banco pede que você autorize a compra antes de tentar de novo."
	case d == "cc_rejected_card_disabled":
		return "O cartão está desabilitado. Fale com o banco para ativá-lo."
	case d == "cc_rejected_duplicated_payment":
		return "O banco recusou por já haver um pagamento igual recente."
	default:
		return "O pagamento foi recusado. Tente outro cartão ou pague com PIX."
	}
}

// ─── Webhook ──────────────────────────────────────────────────────────────────

const maxCorpoWebhook = 64 << 10

// MercadoPagoWebhook — POST /api/webhooks/mercadopago. Endpoint público (sem
// autenticação). O MP envia o tipo e o ID do recurso na query e/ou no corpo; o
// status vem sempre de GetPayment na API do MP, nunca da notificação.
//
// Respostas: 200 = processada ou irrelevante; 401 = assinatura inválida; 5xx =
// falha temporária, o MP reenvia.
func MercadoPagoWebhook(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if !payment.VerifyWebhookSignature(r.Header.Get("x-signature"), r.Header.Get("x-request-id"), query.Get("data.id")) {
		fmt.Println("[WARN] webhook MP: assinatura inválida — notificação recusada")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	tipo := query.Get("type")
	if tipo == "" {
		tipo = query.Get("topic")
	}
	paymentID := query.Get("data.id")
	if paymentID == "" {
		paymentID = query.Get("id")
	}
	var mpUser string
	{
		corpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCorpoWebhook))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var body struct {
			Type   string          `json:"type"`
			Action string          `json:"action"`
			UserID json.RawMessage `json:"user_id"` // conta em que aconteceu
			Data   struct {
				ID json.RawMessage `json:"id"` // texto ou número
			} `json:"data"`
		}
		if json.Unmarshal(corpo, &body) == nil {
			if tipo == "" {
				tipo = body.Type
			}
			if tipo == "" && strings.HasPrefix(body.Action, "payment") {
				tipo = "payment"
			}
			if paymentID == "" {
				paymentID = strings.Trim(string(body.Data.ID), `"`)
			}
			mpUser = strings.Trim(string(body.UserID), `"`)
		}
	}
	if tipo == "subscription_preapproval" || tipo == "subscription_authorized_payment" {
		webhookAssinatura(w, r, tipo, paymentID)
		return
	}
	if tipo != "payment" || !payment.IDPagamentoValido(paymentID) {
		w.WriteHeader(http.StatusOK)
		return
	}
	if !payment.Configured() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}

	ctx, dono, err := contaDaNotificacao(r.Context(), query.Get("conta"), mpUser)
	if err != nil {
		fmt.Printf("[WARN] webhook MP: %v\n", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	pay, err := payment.GetPayment(ctx, paymentID)
	if payment.NaoEncontrado(err) { // ex.: notificação de teste do painel do MP
		w.WriteHeader(http.StatusOK)
		return
	}
	if err != nil {
		fmt.Printf("[WARN] webhook MP: falha ao consultar pagamento %s: %v\n", paymentID, err)
		w.WriteHeader(http.StatusBadGateway)
		return
	}

	pedido, err := pedidoDaReferencia(ctx, pay.ExternalReference)
	if errors.Is(err, sql.ErrNoRows) { // pagamento de outro sistema da mesma conta
		w.WriteHeader(http.StatusOK)
		return
	}
	if err == nil {
		var esperado string
		if esperado, err = donoDaConta(ctx, db.GetDB(), &pedido); err == nil && esperado != dono {
			fmt.Printf("[WARN] webhook MP: pagamento %s ignorado: não é da conta que recebe o pedido %d\n", paymentID, pedido.ID)
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	if err == nil {
		err = sincronizarPagamentos(ctx, &pedido, []payment.Payment{*pay})
	}
	if err != nil {
		fmt.Printf("[WARN] webhook MP: falha ao processar pagamento %s: %v\n", paymentID, err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// contaDaNotificacao descobre com que conta consultar o pagamento notificado: a
// indicada na URL que registramos nele ou o usuário informado pelo Mercado Pago.
// São só pistas: o pagamento vem sempre da API e precisa ser da conta do pedido.
func contaDaNotificacao(ctx context.Context, conta, mpUser string) (context.Context, string, error) {
	id, _ := strconv.ParseInt(conta, 10, 64)
	if id <= 0 && mpUser != "" {
		var err error
		if id, err = plataforma.ContaPorMpUser(ctx, mpUser); err != nil {
			return ctx, "", err
		}
	}
	if id <= 0 {
		return payment.ComConta(ctx, ""), "", nil
	}
	token, dono, err := plataforma.TokenDaConta(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return payment.ComConta(ctx, ""), "", nil
	}
	return payment.ComConta(ctx, token), dono, err
}

// pedidoDaReferencia resolve o pedido pela referência UUID; pedidos legados
// (pré-migração) usavam o ID numérico como external_reference.
func pedidoDaReferencia(ctx context.Context, ref string) (db.Pedido, error) {
	if ref == "" {
		return db.Pedido{}, sql.ErrNoRows
	}
	queries := db.GetQueries()
	pedido, err := queries.ObterPedidoPorReferencia(ctx, sql.NullString{String: ref, Valid: true})
	if !errors.Is(err, sql.ErrNoRows) {
		return pedido, err
	}
	id, perr := strconv.ParseInt(ref, 10, 64)
	if perr != nil {
		return db.Pedido{}, sql.ErrNoRows
	}
	return queries.ObterPedidoPorID(ctx, id)
}
