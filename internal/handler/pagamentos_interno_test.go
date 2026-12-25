package handler

import (
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
)

func TestCalcularStatus(t *testing.T) {
	agora := time.Now()
	pg := func(id, status string) db.Pagamento { return db.Pagamento{MpPaymentID: id, Status: status} }
	vencido := pg("1", "pending")
	vencido.ExpiraEm = sql.NullTime{Time: agora.Add(-time.Minute), Valid: true}
	cbGanho := pg("1", "charged_back")
	cbGanho.StatusDetalhe = "reimbursed"

	casos := []struct {
		nome, status, pagador string
		pagamentos            []db.Pagamento
		quer, querPagador     string
	}{
		{"pix pendente", "pendente", "", []db.Pagamento{pg("1", "pending")}, "pendente", ""},
		{"recusado", "pendente", "", []db.Pagamento{pg("1", "rejected")}, "falhou", ""},
		{"recusado e depois aprovado", "falhou", "", []db.Pagamento{pg("1", "rejected"), pg("2", "approved")}, "pago", "2"},
		{"aprovado e depois recusado", "pendente", "", []db.Pagamento{pg("1", "approved"), pg("2", "rejected")}, "pago", "1"},
		{"novo pix após recusa", "falhou", "", []db.Pagamento{pg("1", "rejected"), pg("2", "pending")}, "pendente", ""},
		{"pix vencido", "pendente", "", []db.Pagamento{vencido}, "pendente", ""},
		{"pago não cai por cancelamento", "pago", "1", []db.Pagamento{pg("1", "approved"), pg("2", "cancelled")}, "pago", "1"},
		{"pago legado sem registro", "pago", "9", []db.Pagamento{pg("2", "rejected")}, "pago", ""},
		{"estorno do pagador", "pago", "1", []db.Pagamento{pg("1", "refunded")}, "estornado", "1"},
		{"chargeback do pagador", "pago", "1", []db.Pagamento{pg("1", "charged_back")}, "estornado", "1"},
		{"chargeback ganho", "estornado", "1", []db.Pagamento{cbGanho}, "pago", "1"},
		{"disputa mantém pago", "pago", "1", []db.Pagamento{pg("1", "in_mediation")}, "pago", "1"},
		{"estorno do duplicado", "pago", "1", []db.Pagamento{pg("1", "approved"), pg("2", "refunded")}, "pago", "1"},
		{"estorno do pagador com outro aprovado", "pago", "1", []db.Pagamento{pg("1", "refunded"), pg("2", "approved")}, "pago", "2"},
		{"estornado não volta a pendente", "estornado", "1", []db.Pagamento{pg("1", "refunded"), pg("2", "pending")}, "estornado", ""},
		{"estornado antes de vermos a aprovação", "pendente", "", []db.Pagamento{pg("1", "refunded")}, "estornado", "1"},
	}
	for _, c := range casos {
		p := &db.Pedido{Status: c.status, MpPaymentID: sql.NullString{String: c.pagador, Valid: c.pagador != ""}}
		if s, pag := calcularStatus(p, c.pagamentos, agora); s != c.quer || pag != c.querPagador {
			t.Errorf("%s: %s/%q, esperado %s/%q", c.nome, s, pag, c.quer, c.querPagador)
		}
	}
}

func TestCelulaCSV(t *testing.T) {
	for in, quer := range map[string]string{
		"Ana": "Ana", "": "", "=1+1": "'=1+1", "+55": "'+55", "-2": "'-2", "@SUM(A1)": "'@SUM(A1)", " =1": "' =1", "\t=1": "'\t=1", "a=1": "a=1",
	} {
		if v := celulaCSV(in); v != quer {
			t.Errorf("%q = %q, esperado %q", in, v, quer)
		}
	}
}

func TestPreencherMeses(t *testing.T) {
	m := preencherMeses([]db.VendasPorMesRow{{Mes: "2025-11", Bruto: "1.00"}, {Mes: "2026-02", Bruto: "2.00"}})
	if len(m) != 4 || m[1].Mes != "2025-12" || m[2].Mes != "2026-01" || m[2].Bruto != "0.00" {
		t.Errorf("%+v", m)
	}
}

func TestFiltroVendas(t *testing.T) {
	for _, q := range []string{"de=2026-13-01", "de=ontem", "status=x", "de=2026-02-01&ate=2026-01-01", "de=0001-01-01"} {
		v, _ := url.ParseQuery(q)
		if _, err := lerFiltroVendas(v); err == nil {
			t.Errorf("%q deveria falhar", q)
		}
	}
}
