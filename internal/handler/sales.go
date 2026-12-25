package handler

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
)

// O painel considera apenas álbuns dos quais o fotógrafo é dono — não há
// divisão de receita com colaboradores.

const vendasPorPagina = 50

// filtroVendas são os filtros da query: período (dias em horário de Brasília,
// inclusivos) e status. Vazio não restringe.
type filtroVendas struct{ de, ate, status string }

func lerFiltroVendas(q url.Values) (f filtroVendas, err error) {
	f = filtroVendas{de: q.Get("de"), ate: q.Get("ate"), status: q.Get("status")}
	for _, d := range []string{f.de, f.ate} {
		if d == "" {
			continue
		}
		if t, err := time.Parse("2006-01-02", d); err != nil || t.Year() < 2000 {
			return f, errors.New("data inválida, use o formato AAAA-MM-DD")
		}
	}
	if f.de != "" && f.ate != "" && f.de > f.ate {
		return f, errors.New("a data inicial deve ser anterior à final")
	}
	switch f.status {
	case "", statusPendente, statusPago, statusFalhou, statusEstornado:
		return f, nil
	}
	return f, errors.New("status inválido")
}

// filtroDoFotografo valida o acesso e os filtros. Em caso de erro já responde.
func filtroDoFotografo(w http.ResponseWriter, r *http.Request) (userID int64, f filtroVendas, ok bool) {
	userID = r.Context().Value(middleware.UserIDKey).(int64)
	tipo, _ := r.Context().Value(middleware.UserTipoKey).(string)
	if tipo != "fotografo" && tipo != "admin" {
		writeError(w, http.StatusForbidden, "apenas fotógrafos têm vendas")
		return 0, f, false
	}
	f, err := lerFiltroVendas(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return 0, f, false
	}
	return userID, f, true
}

// GET /api/sales?de=&ate=&status=&offset= — pedidos feitos nos álbuns do
// fotógrafo e o resumo financeiro do período. O filtro de status vale só para a
// lista.
func ListSales(w http.ResponseWriter, r *http.Request) {
	userID, f, ok := filtroDoFotografo(w, r)
	if !ok {
		return
	}
	var offset int64
	if s := r.URL.Query().Get("offset"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset inválido")
			return
		}
		offset = n
	}

	ctx, queries := r.Context(), db.GetQueries()
	vendas, err := queries.ListarVendas(ctx, db.ListarVendasParams{
		IDFotografo: userID, De: f.de, Ate: f.ate, Status: f.status, Limite: vendasPorPagina, Deslocamento: offset,
	})
	if err != nil {
		erroInterno(w, "erro ao listar vendas", err)
		return
	}
	for i := range vendas {
		if vendas[i].CapaUrl.Valid {
			vendas[i].CapaUrl.String = s3client.PublicURL(vendas[i].CapaUrl.String)
		}
	}
	if vendas == nil {
		vendas = []db.VendaInfo{}
	}
	total, err := queries.ContarVendas(ctx, db.ContarVendasParams{IDFotografo: userID, De: f.de, Ate: f.ate, Status: f.status})
	if err != nil {
		erroInterno(w, "erro ao listar vendas", err)
		return
	}
	resumo, err := queries.ResumoVendas(ctx, db.ResumoVendasParams{IDFotografo: userID, De: f.de, Ate: f.ate})
	if err != nil {
		erroInterno(w, "erro ao calcular o resumo", err)
		return
	}
	meses, err := queries.VendasPorMes(ctx, db.VendasPorMesParams{IDFotografo: userID, De: f.de, Ate: f.ate})
	if err != nil {
		erroInterno(w, "erro ao calcular a receita mensal", err)
		return
	}
	albuns, err := queries.AlbunsMaisVendidos(ctx, db.AlbunsMaisVendidosParams{IDFotografo: userID, De: f.de, Ate: f.ate})
	if err != nil {
		erroInterno(w, "erro ao calcular os álbuns mais vendidos", err)
		return
	}
	if albuns == nil {
		albuns = []db.AlbunsMaisVendidosRow{}
	}
	duplicados, err := queries.PagamentosDuplicados(ctx, userID)
	if err != nil {
		erroInterno(w, "erro ao buscar pagamentos duplicados", err)
		return
	}

	repetidas, err := queries.VendasSobrepostas(ctx, userID)
	if err != nil {
		erroInterno(w, "erro ao buscar vendas repetidas", err)
		return
	}
	sobrepostos := sobrepostosDTO{Pedidos: []int64{}, Total: "0.00"}
	for _, v := range repetidas {
		sobrepostos.Pedidos = append(sobrepostos.Pedidos, v.IDPedido)
		sobrepostos.Total = v.Total
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"resumo":     resumo,
		"pedidos":    vendas,
		"total":      total,
		"por_mes":    preencherMeses(meses),
		"top_albuns": albuns,
		"duplicados": duplicados,
		// Pedidos que repetem fotos já pagas em outro; ao contrário dos duplicados,
		// entram nos totais.
		"sobrepostos": sobrepostos,
	})
}

// sobrepostosDTO: pedidos que repetem fotos já pagas em outro e o valor repetido.
type sobrepostosDTO struct {
	Pedidos []int64
	Total   string
}

// preencherMeses inclui os meses sem venda entre o primeiro e o último, para o
// gráfico não esconder os vazios.
func preencherMeses(meses []db.VendasPorMesRow) []db.VendasPorMesRow {
	out := []db.VendasPorMesRow{}
	for _, m := range meses {
		for len(out) > 0 {
			ult, err := time.Parse("2006-01", out[len(out)-1].Mes)
			if err != nil {
				break
			}
			prox := ult.AddDate(0, 1, 0).Format("2006-01")
			if prox >= m.Mes {
				break
			}
			out = append(out, db.VendasPorMesRow{Mes: prox, Bruto: "0.00", Estornado: "0.00"})
		}
		out = append(out, m)
	}
	return out
}

// celulaCSV neutraliza textos que Excel e Sheets executariam como fórmula: o
// nome do cliente é escolhido por ele, e a planilha é aberta pelo fotógrafo.
func celulaCSV(s string) string {
	if t := strings.TrimLeft(s, " \t\r\n\u00a0"); s != t || (t != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(t)[0])) {
		return "'" + s
	}
	return s
}

func valorCSV(s string) string { return strings.Replace(s, ".", ",", 1) }

// GET /api/sales/export?de=&ate=&status= — vendas em CSV no formato que o Excel
// em português abre direto: UTF-8 com BOM, ponto e vírgula e vírgula decimal.
func ExportSales(w http.ResponseWriter, r *http.Request) {
	userID, f, ok := filtroDoFotografo(w, r)
	if !ok {
		return
	}
	vendas, err := db.GetQueries().ListarVendas(r.Context(), db.ListarVendasParams{
		IDFotografo: userID, De: f.de, Ate: f.ate, Status: f.status, Limite: 100_000,
	})
	if err != nil {
		erroInterno(w, "erro ao exportar vendas", err)
		return
	}

	// Brasília não tem horário de verão desde 2019; o offset fixo dispensa o
	// tzdata no servidor.
	brasilia := time.FixedZone("BRT", -3*60*60)
	data := func(t time.Time) string { return t.In(brasilia).Format("02/01/2006 15:04") }

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="vendas-%s.csv"`, time.Now().In(brasilia).Format("2006-01-02")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\xEF\xBB\xBF"))

	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.UseCRLF = true
	_ = cw.Write([]string{"Pedido", "Criado em", "Pago em", "Álbum", "Cliente", "E-mail", "Fotos", "Status", "Método",
		"Valor bruto", "Taxa MP (vazio = não informada)", "Valor líquido (vazio = não informado)", "Valor estornado"})
	for _, v := range vendas {
		pago := ""
		if v.PagoEm.Valid {
			pago = data(v.PagoEm.Time)
		}
		_ = cw.Write([]string{
			strconv.FormatInt(v.ID, 10), data(v.CriadoEm), pago,
			celulaCSV(v.AlbumTitulo), celulaCSV(v.ClienteNome), celulaCSV(v.ClienteEmail),
			strconv.FormatInt(v.TotalFotos, 10), v.Status, celulaCSV(v.Metodo),
			valorCSV(v.ValorTotal), valorCSV(v.ValorTaxa), valorCSV(v.ValorLiquido), valorCSV(v.ValorEstornado),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		fmt.Printf("[WARN] exportação de vendas interrompida: %v\n", err)
	}
}

// pagamentoDTO é um pagamento visto pelo fotógrafo, sem o ID do Mercado Pago.
type pagamentoDTO struct {
	Metodo         string     `json:"metodo"`
	Status         string     `json:"status"`
	ValorBruto     string     `json:"valor_bruto"`
	ValorTaxa      *string    `json:"valor_taxa"`    // null = não informada pelo MP
	ValorLiquido   *string    `json:"valor_liquido"` // null = não informado pelo MP
	ValorEstornado string     `json:"valor_estornado"`
	CriadoEm       time.Time  `json:"criado_em"`
	AprovadoEm     *time.Time `json:"aprovado_em"`
	EstornadoEm    *time.Time `json:"estornado_em"`
	// Duplicado: aprovado além do que quitou o pedido; deve ser devolvido.
	Duplicado bool `json:"duplicado"`
}

func paraPagamentosDTO(pedido *db.Pedido, pagamentos []db.Pagamento) []pagamentoDTO {
	texto := func(s sql.NullString) *string {
		if !s.Valid {
			return nil
		}
		return &s.String
	}
	data := func(t sql.NullTime) *time.Time {
		if !t.Valid {
			return nil
		}
		return &t.Time
	}
	out := make([]pagamentoDTO, 0, len(pagamentos))
	for _, p := range pagamentos {
		out = append(out, pagamentoDTO{
			Metodo: p.Metodo, Status: p.Status, ValorBruto: p.ValorBruto, ValorEstornado: p.ValorEstornado,
			ValorTaxa: texto(p.ValorTaxa), ValorLiquido: texto(p.ValorLiquido),
			CriadoEm: p.CriadoEm, AprovadoEm: data(p.AprovadoEm), EstornadoEm: data(p.EstornadoEm),
			Duplicado: pedido.Status == statusPago && payment.Quitado(p.Status, p.StatusDetalhe) && p.MpPaymentID != pedido.MpPaymentID.String,
		})
	}
	return out
}

// GET /api/sales/{id} — detalhe de uma venda: comprador, pagamentos e fotos do
// pedido. Apenas o dono do álbum do pedido pode ver.
func GetSale(w http.ResponseWriter, r *http.Request) {
	orderID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	queries := db.GetQueries()
	pedido, err := queries.ObterPedidoPorID(r.Context(), orderID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "pedido não encontrado")
		return
	}
	if err != nil {
		erroInterno(w, "erro ao buscar pedido", err)
		return
	}
	album, err := queries.ObterAlbumPorIDIncluindoInativo(r.Context(), pedido.IDAlbum)
	if err != nil {
		erroInterno(w, "erro ao buscar álbum", err)
		return
	}
	if album.IDFotografo != userID {
		writeError(w, http.StatusForbidden, "acesso negado")
		return
	}
	cliente, err := queries.ObterUsuarioPorID(r.Context(), pedido.IDCliente)
	if errors.Is(err, sql.ErrNoRows) { // conta desativada: a venda continua existindo
		cliente, err = db.Usuario{ID: pedido.IDCliente, Nome: "Conta desativada"}, nil
	}
	if err != nil {
		erroInterno(w, "erro ao buscar comprador", err)
		return
	}
	// Itens do pedido (o que foi comprado), sem a união de fotos posteriores
	// dos álbuns lote — aqui interessa a venda registrada, não o download.
	fotos, err := queries.ListarFotosPedido(r.Context(), pedido.ID)
	if err != nil {
		erroInterno(w, "erro ao listar fotos", err)
		return
	}
	pagamentos, err := queries.ListarPagamentosPedido(r.Context(), pedido.ID)
	if err != nil {
		erroInterno(w, "erro ao listar pagamentos", err)
		return
	}

	sobreposto, err := queries.ValorSobrepostoVenda(r.Context(), pedido.ID)
	if err != nil {
		erroInterno(w, "erro ao verificar vendas repetidas", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"pedido": paraPedidoDTO(&pedido),
		"album":  comURLAlbum(album),
		// Usuario completo tem SenhaHash — expõe só o necessário.
		"cliente": map[string]any{
			"id":    cliente.ID,
			"nome":  cliente.Nome,
			"email": cliente.Email,
		},
		"fotos":      paraFotosDTO(fotos),
		"pagamentos": paraPagamentosDTO(&pedido, pagamentos),
		// Parte do pedido que o cliente já tinha pago em outro ("0.00" = nada).
		"valor_sobreposto": sobreposto,
		// Comissão da plataforma, já incluída nas taxas do pagamento.
		"taxa_plataforma": pedido.TaxaPlataforma,
	})
}
