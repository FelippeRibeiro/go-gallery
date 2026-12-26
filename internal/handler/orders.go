package handler

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/email"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

// appBaseURL devolve a URL pública do frontend (APP_URL), usada nas back_urls.
func appBaseURL() string {
	if u := strings.TrimRight(os.Getenv("APP_URL"), "/"); u != "" {
		return u
	}
	return "http://localhost:5173"
}

// apiBaseURL devolve a URL pública do backend (API_URL), usada na notification_url
// do webhook do Mercado Pago. Em produção deve ser um domínio acessível externamente.
func apiBaseURL() string {
	if u := os.Getenv("API_URL"); u != "" {
		return u
	}
	return "http://localhost:8080"
}

func urlPedido(id int64) string { return fmt.Sprintf("%s/orders/%d", appBaseURL(), id) }

// erroInterno registra a causa no log e responde com uma mensagem genérica.
func erroInterno(w http.ResponseWriter, msg string, err error) {
	fmt.Printf("[ERRO] %s: %v\n", msg, err)
	writeError(w, http.StatusInternalServerError, msg)
}

// pedidoDTO expõe só o que as telas usam: as referências do Mercado Pago ficam
// no servidor.
type pedidoDTO struct {
	ID         int64
	IDCliente  int64
	IDAlbum    int64
	Status     string
	ValorTotal string
	CriadoEm   time.Time
	PagoEm     *time.Time
}

func paraPedidoDTO(p *db.Pedido) pedidoDTO {
	d := pedidoDTO{ID: p.ID, IDCliente: p.IDCliente, IDAlbum: p.IDAlbum, Status: p.Status, ValorTotal: p.ValorTotal, CriadoEm: p.CriadoEm}
	if p.PagoEm.Valid {
		d.PagoEm = &p.PagoEm.Time
	}
	return d
}

// pedidoFotoDTO omite a url_alta, a chave privada do original no storage.
type pedidoFotoDTO struct {
	ID            int64
	IDPedido      int64
	IDFotografia  int64
	ValorUnitario string
	UrlBaixa      string
}

func paraFotosDTO(fotos []db.PedidoFotoInfo) []pedidoFotoDTO {
	out := make([]pedidoFotoDTO, 0, len(fotos))
	for _, f := range fotos {
		out = append(out, pedidoFotoDTO{ID: f.ID, IDPedido: f.IDPedido, IDFotografia: f.IDFotografia,
			ValorUnitario: f.ValorUnitario, UrlBaixa: s3client.PublicURL(f.UrlBaixa)})
	}
	return out
}

// POST /api/albums/{id}/orders — cliente cria pedido
func CreateOrder(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID, autenticado := middleware.UserID(r.Context())
	_, limitada := middleware.PedidoScope(r.Context())
	// "guest": precisa de um pedido novo e de uma sessão LIMITADA a ele. Vale para
	// o visitante (sem sessão) e para quem já está numa sessão limitada (compra
	// sem conta) e compra de novo. Só a sessão plena (conta com senha) reaproveita
	// pedidos e não recria sessão.
	logadoPleno := autenticado && !limitada

	var req struct {
		FotoIDs []int64 `json:"foto_ids"`
		Token   string  `json:"token"` // prova do unlock, em álbuns liberados por rosto
		Email   string  `json:"email"` // compra sem conta (visitante)
	}
	if !lerJSON(w, r, &req) {
		return
	}

	// Resolve a conta-sombra do comprador sem conta. Saber o e-mail NUNCA dá acesso
	// aos pedidos já existentes da conta: a sessão é aberta só depois e fica limitada
	// ao pedido criado agora (ver iniciarSessaoPedido mais abaixo). E-mails que já
	// têm conta com senha exigem login.
	guest := false
	var sombra db.Usuario
	switch {
	case logadoPleno:
		// fluxo normal de cliente/fotógrafo logado
	case limitada:
		// Já numa sessão limitada: compra outro pedido da mesma conta-sombra sem
		// reinformar o e-mail; recebe nova sessão limitada ao novo pedido.
		conta, err := db.GetQueries().ObterUsuarioPorID(r.Context(), userID)
		if err != nil {
			erroInterno(w, "erro ao criar pedido", err)
			return
		}
		sombra, guest = conta, true
	default:
		// Visitante sem sessão: informa o e-mail.
		email, err := validarEmail(req.Email)
		if err != nil {
			writeError(w, http.StatusBadRequest, "informe um e-mail válido para comprar sem conta")
			return
		}
		if !limitePedidoVisitante.permitir(middleware.IP(r)) {
			writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
			return
		}
		conta, err := resolverContaSombra(r.Context(), email)
		if errors.Is(err, errContaComSenha) {
			writeError(w, http.StatusConflict, "este e-mail já tem conta — entre para comprar")
			return
		}
		if err != nil {
			erroInterno(w, "erro ao criar pedido", err)
			return
		}
		userID, sombra, guest = conta.ID, conta, true
	}

	// Pedido + itens numa transação: o total cobrado nunca fica sem os itens
	// correspondentes. As travas fazem dois cliques simultâneos resultarem num
	// só pedido e impedem que o preço mude no meio da criação.
	tx, err := db.GetDB().BeginTx(r.Context(), nil)
	if err != nil {
		erroInterno(w, "erro ao criar pedido", err)
		return
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	qtx := db.GetQueries().WithTx(tx)
	if err := qtx.TravarPedidosClienteAlbum(r.Context(), userID, albumID); err != nil {
		erroInterno(w, "erro ao criar pedido", err)
		return
	}

	album, err := qtx.ObterAlbumParaPedido(r.Context(), albumID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "álbum não encontrado")
		return
	}
	if err != nil {
		erroInterno(w, "erro ao buscar álbum", err)
		return
	}

	// Dono e colaboradores não compram o próprio álbum.
	if album.IDFotografo == userID {
		writeError(w, http.StatusForbidden, "você não pode comprar o seu próprio álbum")
		return
	}
	colaborador, err := qtx.VerificarFotografoAlbum(r.Context(), userID, albumID)
	if err != nil {
		erroInterno(w, "erro ao criar pedido", err)
		return
	}
	if colaborador {
		writeError(w, http.StatusForbidden, "colaboradores não podem comprar fotos do álbum em que trabalham")
		return
	}
	if album.PrivadoRosto {
		// Álbum liberado por rosto: o acesso é provado pelo token do unlock, que
		// lista as fotos em que a pessoa foi reconhecida. A compra se restringe a
		// elas — nunca ao álbum inteiro.
		tokAlbum, tokFotos, err := middleware.ValidarTokenRosto(req.Token)
		if err != nil || tokAlbum != albumID {
			writeError(w, http.StatusForbidden, "este álbum é liberado por rosto — refaça o reconhecimento para comprar")
			return
		}
		if album.Lote {
			writeError(w, http.StatusBadRequest, "este álbum é liberado por rosto e vendido por foto")
			return
		}
		liberadas := make(map[int64]bool, len(tokFotos))
		for _, id := range tokFotos {
			liberadas[id] = true
		}
		for _, id := range req.FotoIDs {
			if !liberadas[id] {
				writeError(w, http.StatusForbidden, "você só pode comprar as fotos em que foi reconhecido")
				return
			}
		}
	} else if !album.Publico {
		// Guest (visitante ou sessão limitada a um pedido) só compra álbum público
		// ou liberado por rosto — nunca pelo vínculo de cliente da conta. Assim um
		// link/código antigo de uma conta (que depois virou cliente de um álbum
		// privado) não dá acesso a esse álbum.
		if guest {
			writeError(w, http.StatusForbidden, "acesso negado")
			return
		}
		temAcesso, err := qtx.VerificarAcessoClienteAlbum(r.Context(), userID, albumID)
		if err != nil {
			erroInterno(w, "erro ao criar pedido", err)
			return
		}
		if !temAcesso {
			writeError(w, http.StatusForbidden, "acesso negado")
			return
		}
	}

	// Só fotos ativas estão à venda.
	ativas, err := qtx.ListarFotografiasPorAlbum(r.Context(), albumID)
	if err != nil {
		erroInterno(w, "erro ao buscar fotos", err)
		return
	}
	fotos := ativas
	if album.Lote {
		// Venda completa: comprou uma vez, é dono do álbum inteiro — inclusive
		// das fotos adicionadas depois. Não existe recompra.
		comprou, err := qtx.ClienteComprouAlbum(r.Context(), userID, albumID)
		if err != nil {
			erroInterno(w, "erro ao criar pedido", err)
			return
		}
		if comprou {
			writeError(w, http.StatusConflict, "você já comprou este álbum — todas as fotos estão disponíveis nos seus pedidos")
			return
		}
	} else {
		if len(req.FotoIDs) == 0 {
			writeError(w, http.StatusBadRequest, "selecione ao menos uma foto")
			return
		}
		pedidas := make(map[int64]bool, len(req.FotoIDs))
		for _, id := range req.FotoIDs {
			pedidas[id] = true
		}
		fotos = slices.DeleteFunc(ativas, func(f db.Fotografia) bool { return !pedidas[f.ID] })
		// Cobrar por menos fotos do que o cliente escolheu, sem avisar, seria
		// pior do que pedir para ele refazer a seleção.
		if len(fotos) != len(pedidas) {
			writeError(w, http.StatusConflict, "uma ou mais fotos escolhidas não estão mais à venda — atualize a página e selecione de novo")
			return
		}
		// Remove as que o cliente já comprou neste álbum (rede de segurança; o
		// frontend já as bloqueia). Só para sessão plena: para um guest, revelar pelo
		// erro o que aquele e-mail já comprou seria um vazamento de privacidade —
		// quem sabe só o e-mail não deve descobrir as compras. O guest pode, no pior
		// caso, comprar de novo uma foto (pagando por escolha própria).
		if !guest {
			compradas, err := qtx.ListarFotoIDsCompradas(r.Context(), userID, albumID)
			if err != nil {
				erroInterno(w, "erro ao criar pedido", err)
				return
			}
			fotos = slices.DeleteFunc(fotos, func(f db.Fotografia) bool { return slices.Contains(compradas, f.ID) })
			if len(fotos) == 0 {
				writeError(w, http.StatusConflict, "você já comprou essas fotos")
				return
			}
		}
	}
	if len(fotos) == 0 {
		writeError(w, http.StatusBadRequest, "este álbum ainda não tem fotos à venda")
		return
	}

	total, err := totalDoPedido(&album, fotos)
	if err != nil {
		erroInterno(w, "erro ao calcular o total do pedido", err)
		return
	}

	// Sem conta para receber, o pedido nasceria sem poder ser pago.
	var quem recebedor
	if total > 0 {
		var b *bloqueio
		if quem, b, err = recebedorDoAlbum(r.Context(), &album, total); err != nil {
			erroInterno(w, "erro ao criar pedido", err)
			return
		}
		if b != nil {
			writeError(w, b.status, b.msg)
			return
		}
	}

	// Logado pleno: voltar ao álbum e finalizar de novo reaproveita o pedido em
	// aberto. Guest (visitante/sessão limitada) SEMPRE cria um pedido novo: assim
	// ninguém "pega carona" no pedido de outra pessoa repetindo a mesma seleção com
	// o e-mail dela — a sessão fica limitada a este pedido recém-criado.
	novoPedido := false
	var acessoToken, codigo string
	var pedido db.Pedido
	if !guest {
		pedido, err = qtx.ObterPedidoEquivalente(r.Context(), userID, albumID, total.String(), chaveFotos(fotos), quem.conta)
	} else {
		err = sql.ErrNoRows
	}
	if errors.Is(err, sql.ErrNoRows) {
		novoPedido = true
		pedido, err = qtx.CriarPedido(r.Context(), userID, albumID, total.String(), uuid.NewString())
		for i := 0; err == nil && i < len(fotos); i++ {
			v := fotos[i].ValorUnitario
			if album.Lote {
				v = "0.00" // o preço é do álbum fechado
			}
			err = qtx.CriarPedidoFoto(r.Context(), pedido.ID, fotos[i].ID, v)
		}
		// Pedido de visitante ganha token (link mágico) e código (consulta) para
		// reacesso sem login.
		if err == nil && guest {
			acessoToken, codigo = uuid.NewString(), gerarCodigo()
			err = qtx.DefinirAcessoPedido(r.Context(), db.DefinirAcessoPedidoParams{
				ID:          pedido.ID,
				AcessoToken: sql.NullString{String: acessoToken, Valid: true},
				Codigo:      sql.NullString{String: codigo, Valid: true},
			})
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		erroInterno(w, "erro ao criar pedido", err)
		return
	}

	// Sessão de visitante limitada a este pedido (não à conta inteira).
	if guest {
		if !iniciarSessaoPedido(w, sombra, pedido.ID) {
			return
		}
	}

	// Envia ao visitante o link mágico e o código para voltar e acessar depois.
	if guest && novoPedido && acessoToken != "" {
		go enviarAcessoPedido(sombra.Email, album.Titulo, acessoToken, codigo)
	}

	// Pedido gratuito não passa pelo gateway. Se falhar aqui, a tela do pedido
	// tenta de novo ao abrir.
	if pedidoGratuito(&pedido) {
		if err := concluirGratuito(r.Context(), &pedido); err != nil {
			fmt.Printf("[WARN] pedido gratuito %d não concluído: %v\n", pedido.ID, err)
		}
	}

	// O pagamento é iniciado em seguida pelo frontend, na tela do pedido, onde o
	// cliente escolhe o método: Checkout Pro (POST /api/orders/{id}/checkout) ou
	// PIX embutido (POST /api/orders/{id}/pix). O e-mail de confirmação só sai
	// quando o pagamento é aprovado.
	writeJSON(w, http.StatusCreated, map[string]any{
		"pedido_id":   pedido.ID,
		"valor_total": pedido.ValorTotal,
		"fotos":       len(fotos),
		"status":      pedido.Status,
	})
}

// totalDoPedido soma em centavos os mesmos valores gravados nos itens. Em lote
// o total é o preço fechado do álbum.
func totalDoPedido(album *db.Albun, fotos []db.Fotografia) (payment.Centavos, error) {
	var total payment.Centavos
	valores := []string{album.ValorAlbum}
	if !album.Lote {
		valores = valores[:0]
		for _, f := range fotos {
			valores = append(valores, f.ValorUnitario)
		}
	}
	for _, s := range valores {
		v, err := payment.ParaCentavos(s)
		if err != nil {
			return 0, err
		}
		if v < 0 {
			return 0, fmt.Errorf("preço negativo no álbum %d", album.ID)
		}
		total += v
	}
	return total, nil
}

// chaveFotos lista os IDs em ordem crescente, como ObterPedidoEquivalente espera.
func chaveFotos(fotos []db.Fotografia) string {
	ids := make([]int64, len(fotos))
	for i, f := range fotos {
		ids[i] = f.ID
	}
	slices.Sort(ids)
	partes := make([]string, len(ids))
	for i, id := range ids {
		partes[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(partes, ",")
}

// pedidoDoUsuario busca o pedido da rota e valida que pertence ao usuário. Em
// caso de erro já responde.
func pedidoDoUsuario(w http.ResponseWriter, r *http.Request) (*db.Pedido, bool) {
	orderID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return nil, false
	}
	pedido, err := db.GetQueries().ObterPedidoPorID(r.Context(), orderID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "pedido não encontrado")
		return nil, false
	}
	if err != nil {
		erroInterno(w, "erro ao buscar pedido", err)
		return nil, false
	}
	if pedido.IDCliente != r.Context().Value(middleware.UserIDKey).(int64) {
		writeError(w, http.StatusForbidden, "acesso negado")
		return nil, false
	}
	// Sessão de visitante/link/código só enxerga o pedido ao qual está limitada.
	if escopo, ok := middleware.PedidoScope(r.Context()); ok && escopo != pedido.ID {
		writeError(w, http.StatusForbidden, "acesso negado")
		return nil, false
	}
	return &pedido, true
}

const (
	msgPagamentoFora  = "não foi possível falar com o Mercado Pago agora — tente de novo em instantes"
	msgPagamentoErro  = "não foi possível iniciar o pagamento — tente de novo ou escolha outra forma de pagar"
	msgSemConfigurado = "os pagamentos ainda não estão disponíveis neste site"
)

// carregarPedidoParaPagar valida que o pedido pode ser pago agora. Centraliza a
// validação dos endpoints de checkout.
func carregarPedidoParaPagar(w http.ResponseWriter, r *http.Request) (*db.Pedido, bool) {
	pedido, ok := pedidoDoUsuario(w, r)
	if !ok {
		return nil, false
	}
	if !payment.Configured() && !pedidoGratuito(pedido) {
		writeError(w, http.StatusServiceUnavailable, msgSemConfigurado)
		return nil, false
	}
	// Sincroniza com o MP antes de aceitar um novo pagamento: se o pedido já
	// foi pago e o webhook ainda não chegou, evita uma cobrança duplicada.
	if err := reconciliarPagamento(r.Context(), pedido, true); err != nil {
		fmt.Printf("[WARN] pedido %d: falha ao consultar o Mercado Pago: %v\n", pedido.ID, err)
		writeError(w, http.StatusBadGateway, msgPagamentoFora)
		return nil, false
	}
	switch pedido.Status {
	case statusPago:
		writeError(w, http.StatusConflict, "este pedido já foi pago")
		return nil, false
	case statusEstornado:
		writeError(w, http.StatusConflict, "este pedido foi estornado — faça um novo pedido para comprar de novo")
		return nil, false
	}

	b, err := bloqueioDoPedido(r.Context(), pedido)
	if err != nil {
		erroInterno(w, "erro ao verificar o pedido", err)
		return nil, false
	}
	if b != nil {
		writeError(w, b.status, b.msg)
		return nil, false
	}
	if !pedidoGratuito(pedido) {
		album, err := db.GetQueries().ObterAlbumPorIDIncluindoInativo(r.Context(), pedido.IDAlbum)
		if err == nil {
			b, err = definirRecebedor(r.Context(), pedido, &album)
		}
		if err != nil {
			erroInterno(w, "erro ao verificar o pedido", err)
			return nil, false
		}
		if b != nil {
			writeError(w, b.status, b.msg)
			return nil, false
		}
	}
	return pedido, true
}

// erroAoReservar responde quando o pagamento não pôde começar por causa do
// estado do pedido ou de outro pedido do cliente. false = é outro tipo de erro.
func erroAoReservar(w http.ResponseWriter, err error) bool {
	var outro *errOutroPedido
	switch {
	case errors.As(err, &outro):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": fmt.Sprintf("fotos deste pedido também estão no pedido #%d, que tem um pagamento em aberto — "+
				"pague por lá ou espere aquele pagamento expirar", outro.id),
			"pedido_em_aberto": outro.id,
		})
	case errors.Is(err, errJaComprada):
		writeError(w, http.StatusConflict, msgJaComprada)
	case errors.Is(err, errPedidoFinalizado):
		writeError(w, http.StatusConflict, "este pedido não aceita mais pagamento")
	default:
		return false
	}
	return true
}

// erroGateway registra o erro do MP e responde sem expor o texto dele.
func erroGateway(w http.ResponseWriter, pedidoID int64, err error) {
	fmt.Printf("[WARN] pedido %d: falha ao iniciar pagamento: %v\n", pedidoID, err)
	if payment.Recusado(err) {
		writeError(w, http.StatusBadGateway, msgPagamentoErro)
		return
	}
	writeError(w, http.StatusBadGateway, msgPagamentoFora)
}

// tituloCobranca é o texto que o cliente vê no Mercado Pago.
func tituloCobranca(pedido *db.Pedido, album *db.Albun) string {
	t := []rune(fmt.Sprintf("Pedido #%d — %s", pedido.ID, album.Titulo))
	return string(t[:min(len(t), 200)])
}

// POST /api/orders/{id}/checkout — cria a preference do Checkout Pro (redirect)
// e devolve o init_point.
func CreateCheckout(w http.ResponseWriter, r *http.Request) {
	pedido, ok := carregarPedidoParaPagar(w, r)
	if !ok {
		return
	}
	queries := db.GetQueries()
	album, err := queries.ObterAlbumPorIDIncluindoInativo(r.Context(), pedido.IDAlbum)
	if err != nil {
		erroInterno(w, "erro ao buscar álbum", err)
		return
	}
	total, err := payment.ParaCentavos(pedido.ValorTotal)
	if err != nil {
		erroInterno(w, "erro ao iniciar checkout", err)
		return
	}
	comissao, err := payment.ParaCentavos(pedido.TaxaPlataforma)
	if err != nil {
		erroInterno(w, "erro ao iniciar o pagamento", err)
		return
	}

	retorno, auto := payment.Retorno(urlPedido(pedido.ID))
	req := payment.PreferenceRequest{
		Items: []payment.Item{{
			Title:      tituloCobranca(pedido, &album),
			Quantity:   1,
			UnitPrice:  total,
			CurrencyID: "BRL",
		}},
		ExternalReference: referenciaPedido(pedido),
		BackURLs:          retorno,
		AutoReturn:        auto,
		MarketplaceFee:    comissao,
		NotificationURL:   payment.NotificationURL(apiBaseURL(), pedido.IDContaMp.Int64),
	}

	link, err := abrirCheckout(r.Context(), pedido, req)
	if err != nil {
		if !erroAoReservar(w, err) {
			erroGateway(w, pedido.ID, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"init_point": link})
}

const (
	validadeCheckout = time.Hour
	// Com menos que isso o cliente não teria tempo de pagar: abre outro.
	sobraMinimaCheckout = 15 * time.Minute
)

// abrirCheckout devolve o link do checkout já aberto do pedido, se ainda serve,
// ou cria outro com prazo e encerra o anterior.
func abrirCheckout(ctx context.Context, pedido *db.Pedido, req payment.PreferenceRequest) (string, error) {
	queries := db.GetQueries()
	ctx, err := ctxDoPedido(ctx, pedido)
	if err != nil {
		return "", err
	}
	anterior := pedido.MpPreferenceID
	if anterior.Valid && pedido.MpPreferenceExpiraEm.Valid && time.Until(pedido.MpPreferenceExpiraEm.Time) > sobraMinimaCheckout {
		if pref, err := payment.GetPreference(ctx, anterior.String); err == nil && pref.Equivale(req) {
			return pref.CheckoutURL(), nil
		}
	}

	expira := time.Now().Add(validadeCheckout).Truncate(time.Second)
	err = reservarPagamento(ctx, pedido, func(q *db.Queries, atual *db.Pedido) error {
		anterior = atual.MpPreferenceID
		return q.ReservarPreferencia(ctx, db.ReservarPreferenciaParams{ID: pedido.ID, MpPreferenceExpiraEm: dataOpcional(expira)})
	})
	if err != nil {
		return "", err
	}
	if anterior.Valid {
		if err := payment.ExpirarPreference(ctx, anterior.String); err != nil {
			fmt.Printf("[WARN] pedido %d: checkout anterior não encerrado: %v\n", pedido.ID, err)
		}
	}
	req.Expires, req.ExpirationDateTo = true, &payment.Data{Time: expira}
	pref, err := payment.CreatePreference(ctx, req)
	if err != nil {
		// Ninguém recebeu o link: libera a reserva.
		if e := queries.FecharPreferenciaPedido(context.WithoutCancel(ctx), pedido.ID, anterior); e != nil {
			fmt.Printf("[WARN] pedido %d: %v\n", pedido.ID, e)
		}
		return "", err
	}
	gravou, err := queries.AtualizarPreferenciaPedido(ctx, pedido.ID, anterior, pref.ID, expira)
	if err != nil {
		// Sem o registro, a reconciliação não procuraria o pagamento: não entrega o link.
		return "", err
	}
	if gravou {
		return pref.CheckoutURL(), nil
	}
	// Um clique simultâneo gravou antes: usa o dele e encerra este.
	if err := payment.ExpirarPreference(ctx, pref.ID); err != nil {
		fmt.Printf("[WARN] pedido %d: checkout repetido não encerrado: %v\n", pedido.ID, err)
	}
	atual, err := queries.ObterPedidoPorID(ctx, pedido.ID)
	if err != nil {
		return "", err
	}
	if pref, err = payment.GetPreference(ctx, atual.MpPreferenceID.String); err != nil {
		return "", err
	}
	return pref.CheckoutURL(), nil
}

// POST /api/orders/{id}/pix — devolve o QR Code do PIX do pedido, criando um
// pagamento só se não houver outro ainda válido.
func CreatePix(w http.ResponseWriter, r *http.Request) {
	pedido, ok := carregarPedidoParaPagar(w, r)
	if !ok {
		return
	}
	queries := db.GetQueries()
	album, err := queries.ObterAlbumPorIDIncluindoInativo(r.Context(), pedido.IDAlbum)
	if err != nil {
		erroInterno(w, "erro ao buscar álbum", err)
		return
	}
	usuario, err := queries.ObterUsuarioPorID(r.Context(), pedido.IDCliente)
	if err != nil {
		erroInterno(w, "erro ao buscar usuário", err)
		return
	}
	total, err := payment.ParaCentavos(pedido.ValorTotal)
	if err != nil {
		erroInterno(w, "erro ao gerar PIX", err)
		return
	}
	comissao, err := payment.ParaCentavos(pedido.TaxaPlataforma)
	if err != nil {
		erroInterno(w, "erro ao iniciar o pagamento", err)
		return
	}

	pix, err := obterPix(r.Context(), pedido, payment.PixRequest{
		TransactionAmount: total,
		Description:       tituloCobranca(pedido, &album),
		ApplicationFee:    comissao,
		Payer:             payment.PixPayer{Email: usuario.Email, FirstName: usuario.Nome},
		ExternalReference: referenciaPedido(pedido),
		NotificationURL:   payment.NotificationURL(apiBaseURL(), pedido.IDContaMp.Int64),
	})
	if err != nil {
		if !erroAoReservar(w, err) {
			erroGateway(w, pedido.ID, err)
		}
		return
	}

	dados := pix.PointOfInteraction.TransactionData
	writeJSON(w, http.StatusOK, map[string]any{
		"qr_code":            dados.QRCode,
		"qr_code_base64":     dados.QRCodeBase64,
		"ticket_url":         dados.TicketURL,
		"status":             pedido.Status,
		"expira_em":          pix.DateOfExpiration.Time,
		"segundos_restantes": segundosAte(pix.DateOfExpiration.Time),
	})
}

// GET /api/orders — lista todos os pedidos do usuário autenticado
func ListMyOrders(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	pedidos, err := db.GetQueries().ListarPedidosResumoPorCliente(r.Context(), userID)
	if err != nil {
		erroInterno(w, "erro ao listar pedidos", err)
		return
	}
	// Sessão limitada (visitante/link/código): mostra só o pedido liberado.
	if escopo, ok := middleware.PedidoScope(r.Context()); ok {
		apenas := pedidos[:0]
		for _, p := range pedidos {
			if p.ID == escopo {
				apenas = append(apenas, p)
			}
		}
		pedidos = apenas
	}
	for i := range pedidos {
		if pedidos[i].CapaUrl.Valid {
			pedidos[i].CapaUrl.String = s3client.PublicURL(pedidos[i].CapaUrl.String)
		}
	}
	if pedidos == nil {
		pedidos = []db.PedidoResumo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pedidos": pedidos})
}

// fotosDoPedido devolve as fotos cobertas pelo pedido. Em álbuns de venda
// completa (lote) o cliente comprou o álbum inteiro: fotos adicionadas depois
// da compra também entram, unindo as fotos ativas do álbum aos itens do pedido
// (os itens preservam fotos desativadas que já foram compradas). Em venda por
// foto, são exatamente os itens do pedido.
func fotosDoPedido(ctx context.Context, pedido *db.Pedido) ([]db.PedidoFotoInfo, error) {
	queries := db.GetQueries()
	itens, err := queries.ListarFotosPedido(ctx, pedido.ID)
	if err != nil {
		return nil, err
	}
	album, err := queries.ObterAlbumPorIDIncluindoInativo(ctx, pedido.IDAlbum)
	if err != nil {
		return nil, err
	}
	if !album.Lote {
		return itens, nil
	}
	fotosAtuais, err := queries.ListarFotografiasPorAlbum(ctx, pedido.IDAlbum)
	if err != nil {
		return nil, err
	}
	noPedido := make(map[int64]bool, len(itens))
	for _, it := range itens {
		noPedido[it.IDFotografia] = true
	}
	for _, f := range fotosAtuais {
		if noPedido[f.ID] {
			continue
		}
		itens = append(itens, db.PedidoFotoInfo{
			IDPedido:      pedido.ID,
			IDFotografia:  f.ID,
			ValorUnitario: "0.00",
			UrlAlta:       f.UrlAlta,
			UrlBaixa:      f.UrlBaixa,
		})
	}
	return itens, nil
}

// GET /api/orders/{id} — cliente vê pedido
func GetOrder(w http.ResponseWriter, r *http.Request) {
	pedido, ok := pedidoDoUsuario(w, r)
	if !ok {
		return
	}
	// Confere o status direto no Mercado Pago (o frontend faz polling desta rota
	// enquanto espera a confirmação).
	reconciliarOuAvisar(r.Context(), pedido, false)

	queries := db.GetQueries()
	fotos, err := fotosDoPedido(r.Context(), pedido)
	if err != nil {
		erroInterno(w, "erro ao listar fotos", err)
		return
	}
	album, err := queries.ObterAlbumPorIDIncluindoInativo(r.Context(), pedido.IDAlbum)
	if err != nil {
		erroInterno(w, "erro ao buscar álbum", err)
		return
	}
	pagamentos, err := queries.ListarPagamentosPedido(r.Context(), pedido.ID)
	if err != nil {
		erroInterno(w, "erro ao buscar pagamentos", err)
		return
	}
	info := infoDoPagamento(pedido, pagamentos)
	if podePagar(pedido.Status) {
		b, err := bloqueioDoPedido(r.Context(), pedido)
		if err != nil {
			erroInterno(w, "erro ao verificar o pedido", err)
			return
		}
		if b != nil {
			info.Bloqueio = b.msg
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pedido":    paraPedidoDTO(pedido),
		"album":     comURLAlbum(album),
		"fotos":     paraFotosDTO(fotos),
		"pagamento": info,
	})
}

// carregarPedidoPago busca o pedido, valida que pertence ao usuário e exige
// status 'pago' — sincronizando com o Mercado Pago antes de negar (o webhook
// pode não ter chegado). Centraliza a validação dos endpoints de download.
func carregarPedidoPago(w http.ResponseWriter, r *http.Request) (*db.Pedido, bool) {
	pedido, ok := pedidoDoUsuario(w, r)
	if !ok {
		return nil, false
	}
	reconciliarOuAvisar(r.Context(), pedido, false)
	switch pedido.Status {
	case statusPago:
		return pedido, true
	case statusEstornado:
		writeError(w, http.StatusForbidden, "o pagamento deste pedido foi estornado — as fotos não estão mais disponíveis")
	default:
		writeError(w, http.StatusForbidden, "pagamento ainda não confirmado")
	}
	return nil, false
}

// Curta de propósito: o link continua valendo mesmo se o pedido for estornado.
const validadeLinkDownload = 15 * time.Minute

// GET /api/orders/{id}/downloads — gera URLs pré-assinadas para download
func GetDownloadLinks(w http.ResponseWriter, r *http.Request) {
	pedido, ok := carregarPedidoPago(w, r)
	if !ok {
		return
	}

	fotos, err := fotosDoPedido(r.Context(), pedido)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar fotos")
		return
	}

	type DownloadLink struct {
		FotoID      int64  `json:"foto_id"`
		UrlBaixa    string `json:"url_baixa"`
		UrlDownload string `json:"url_download"`
	}

	links := make([]DownloadLink, 0, len(fotos))
	for _, f := range fotos {
		// url_alta guarda apenas a key (path) — usada direto para gerar o presign.
		presignedURL, err := s3client.PresignGetObject(r.Context(), s3client.KeyFromURL(f.UrlAlta), validadeLinkDownload)
		if err != nil {
			erroInterno(w, "erro ao gerar os links de download", err)
			return
		}
		links = append(links, DownloadLink{
			FotoID:      f.IDFotografia,
			UrlBaixa:    s3client.PublicURL(f.UrlBaixa),
			UrlDownload: presignedURL,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"downloads": links})
}

// nomeArquivoSeguro reduz um texto a um nome de arquivo ASCII seguro para o
// header Content-Disposition (minúsculas, alfanumérico e hífens).
func nomeArquivoSeguro(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

const msgOriginalAusente = "não foi possível ler todas as fotos do pedido agora — tente de novo em instantes; se continuar, fale com o fotógrafo"

// tamanhosDosOriginais confere no storage cada original do pedido e devolve o
// tamanho de cada um, na mesma ordem.
func tamanhosDosOriginais(ctx context.Context, fotos []db.PedidoFotoInfo) ([]int64, error) {
	tamanhos := make([]int64, len(fotos))
	erros := make([]error, len(fotos))
	vagas := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i := range fotos {
		wg.Add(1)
		vagas <- struct{}{}
		go func() {
			defer func() { <-vagas; wg.Done() }()
			key := s3client.KeyFromURL(fotos[i].UrlAlta)
			out, err := s3client.ObterS3Client().HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s3client.BucketName), Key: aws.String(key)})
			if err != nil {
				erros[i] = fmt.Errorf("foto %d (%s): %w", fotos[i].IDFotografia, key, err)
				return
			}
			tamanhos[i] = aws.ToInt64(out.ContentLength)
		}()
	}
	wg.Wait()
	return tamanhos, errors.Join(erros...)
}

// copiarOriginal copia o original para dst e exige que ele venha inteiro.
func copiarOriginal(ctx context.Context, dst io.Writer, key string, tamanho int64) error {
	body, _, _, err := s3client.GetObject(ctx, key)
	if err != nil {
		return err
	}
	defer body.Close()
	n, err := io.Copy(dst, body)
	if err == nil && n != tamanho {
		err = fmt.Errorf("%d de %d bytes", n, tamanho)
	}
	return err
}

// GET /api/orders/{id}/download — baixa todas as fotos do pedido num único ZIP,
// transmitido pelo backend (o link do bucket nunca chega ao navegador).
func DownloadOrderZip(w http.ResponseWriter, r *http.Request) {
	pedido, ok := carregarPedidoPago(w, r)
	if !ok {
		return
	}

	fotos, err := fotosDoPedido(r.Context(), pedido)
	if err != nil {
		erroInterno(w, "erro ao listar fotos", err)
		return
	}
	if len(fotos) == 0 {
		writeError(w, http.StatusNotFound, "nenhuma foto disponível para download")
		return
	}
	// Antes de começar a resposta: depois disso não há como avisar que falta uma
	// foto.
	tamanhos, err := tamanhosDosOriginais(r.Context(), fotos)
	if err != nil {
		fmt.Printf("[ERRO] zip do pedido %d: %v\n", pedido.ID, err)
		writeError(w, http.StatusBadGateway, msgOriginalAusente)
		return
	}
	// A tela do pedido confere primeiro, para mostrar o erro nela mesma.
	if r.URL.Query().Get("verificar") != "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	album, _ := db.GetQueries().ObterAlbumPorIDIncluindoInativo(r.Context(), pedido.IDAlbum)
	nomeZip := fmt.Sprintf("pedido-%d.zip", pedido.ID)
	if slug := nomeArquivoSeguro(album.Titulo); slug != "" {
		nomeZip = fmt.Sprintf("%s-pedido-%d.zip", slug, pedido.ID)
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+nomeZip+`"`)

	// Zip em streaming: cada original é copiado do S3 direto para a resposta.
	// JPEG já é comprimido, então as entradas usam Store (sem deflate).
	zw := zip.NewWriter(w)
	for i, f := range fotos {
		key := s3client.KeyFromURL(f.UrlAlta)
		entry, err := zw.CreateHeader(&zip.FileHeader{
			Name:     fmt.Sprintf("foto-%d%s", f.IDFotografia, path.Ext(key)),
			Method:   zip.Store,
			Modified: time.Now(),
		})
		if err == nil {
			err = copiarOriginal(r.Context(), entry, key, tamanhos[i])
		}
		if err != nil {
			abortarDownload(pedido.ID, err)
		}
	}
	if err := zw.Close(); err != nil {
		abortarDownload(pedido.ID, err)
	}
}

// abortarDownload derruba a conexão no meio da resposta: o navegador acusa a
// falha em vez de guardar um arquivo incompleto que parece inteiro.
func abortarDownload(pedidoID int64, err error) {
	fmt.Printf("[WARN] download do pedido %d interrompido: %v\n", pedidoID, err)
	panic(http.ErrAbortHandler)
}

// GET /api/orders/{id}/download/{fotoId} — baixa uma foto original do pedido,
// transmitida pelo backend com Content-Disposition: attachment.
func DownloadOrderPhoto(w http.ResponseWriter, r *http.Request) {
	pedido, ok := carregarPedidoPago(w, r)
	if !ok {
		return
	}
	fotoID, err := strconv.ParseInt(r.PathValue("fotoId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id de foto inválido")
		return
	}

	// A foto precisa estar coberta pelo pedido (itens ou, em álbum lote, fotos
	// atuais do álbum — mesma regra de fotosDoPedido).
	fotos, err := fotosDoPedido(r.Context(), pedido)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar fotos")
		return
	}
	var alvo *db.PedidoFotoInfo
	for i := range fotos {
		if fotos[i].IDFotografia == fotoID {
			alvo = &fotos[i]
			break
		}
	}
	if alvo == nil {
		writeError(w, http.StatusNotFound, "foto não pertence a este pedido")
		return
	}

	key := s3client.KeyFromURL(alvo.UrlAlta)
	body, contentType, contentLength, err := s3client.GetObject(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusBadGateway, "erro ao buscar arquivo")
		return
	}
	defer body.Close()

	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="foto-%d%s"`, fotoID, path.Ext(key)))
	if contentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
	}
	if n, err := io.Copy(w, body); err != nil || (contentLength > 0 && n != contentLength) {
		abortarDownload(pedido.ID, fmt.Errorf("foto %d: %d de %d bytes: %v", fotoID, n, contentLength, err))
	}
}

// ─── Compra sem conta (conta-sombra) ────────────────────────────────────────────

// limitePedidoVisitante limita pedidos de visitante por IP (anti-abuso).
var limitePedidoVisitante = novoLimitador(10, 10*time.Minute)

// errContaComSenha indica que o e-mail já tem conta com senha: o visitante deve
// entrar, pois não dá para abrir uma sessão só com o e-mail.
var errContaComSenha = errors.New("conta com senha")

// resolverContaSombra acha a conta-sombra do e-mail (cliente sem senha) ou cria
// uma. Se o e-mail já tem conta com senha, recusa com errContaComSenha.
func resolverContaSombra(ctx context.Context, email string) (db.Usuario, error) {
	q := db.GetQueries()
	u, err := q.ObterUsuarioPorEmail(ctx, email)
	if err == nil {
		if u.SenhaHash.Valid {
			return db.Usuario{}, errContaComSenha
		}
		return u, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return db.Usuario{}, err
	}
	return q.CriarCliente(ctx, db.CriarClienteParams{Nome: nomeDoEmail(email), Email: email, SenhaHash: sql.NullString{}})
}

// nomeDoEmail usa a parte antes do @ como nome provisório da conta-sombra.
func nomeDoEmail(endereco string) string {
	nome := endereco
	if i := strings.IndexByte(endereco, '@'); i > 0 {
		nome = endereco[:i]
	}
	if nome = strings.TrimSpace(nome); nome == "" {
		return "Cliente"
	}
	return nome
}

// alfabetoCodigo evita caracteres ambíguos (0/O, 1/I).
const alfabetoCodigo = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// gerarCodigo cria um código curto e legível para a consulta de pedido.
func gerarCodigo() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return uuid.NewString()[:8]
	}
	for i := range b {
		b[i] = alfabetoCodigo[int(b[i])%len(alfabetoCodigo)]
	}
	return string(b)
}

// enviarAcessoPedido manda ao visitante o link mágico e o código de consulta.
func enviarAcessoPedido(toEmail, albumTitulo, token, codigo string) {
	if !email.Configurado() {
		return
	}
	if err := email.EnviarAcessoPedido(toEmail, albumTitulo, token, codigo); err != nil {
		log.Printf("[WARN] e-mail de acesso ao pedido para %s: %v", toEmail, err)
	}
}
