package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
)

// Quem recebe cada pedido. No modo SaaS é a conta do Mercado Pago do dono do
// álbum, e a comissão da plataforma é separada no próprio pagamento (split). Nos
// álbuns do administrador e no modo de uso único, é a conta da plataforma.

type recebedor struct {
	conta sql.NullInt64 // vazio = conta da plataforma
	taxa  payment.Centavos
}

const (
	msgSemRecebimento   = "o fotógrafo ainda não está recebendo pagamentos — fale com ele para combinar a compra"
	msgRecebedorMudou   = "a forma de recebimento deste álbum mudou — volte ao álbum e faça um novo pedido"
	msgFotografoSuspens = "este álbum não está disponível para compras no momento"
)

// recebedorDoAlbum decide quem receberia uma venda feita agora.
func recebedorDoAlbum(ctx context.Context, album *db.Albun, total payment.Centavos) (recebedor, *bloqueio, error) {
	_, err := db.GetQueries().ObterUsuarioPorID(ctx, album.IDFotografo)
	if errors.Is(err, sql.ErrNoRows) {
		return recebedor{}, &bloqueio{http.StatusConflict, msgFotografoSuspens}, nil
	}
	if err != nil {
		return recebedor{}, nil, err
	}
	d, err := plataforma.DireitosDe(ctx, album.IDFotografo)
	if err != nil || d.Ilimitado {
		return recebedor{}, nil, err
	}
	conta, err := plataforma.ContaAtiva(ctx, album.IDFotografo)
	if err != nil {
		return recebedor{}, nil, err
	}
	if conta == nil || conta.Erro != "" {
		return recebedor{}, &bloqueio{http.StatusConflict, msgSemRecebimento}, nil
	}
	return recebedor{conta: sql.NullInt64{Int64: conta.ID, Valid: true}, taxa: payment.Centavos(d.Plano.Taxa(int64(total)))}, nil, nil
}

// bloqueioDoRecebedor informa por que o pedido não pode ser pago por causa da
// conta que receberia. Um pedido já amarrado a uma conta não troca de conta.
func bloqueioDoRecebedor(ctx context.Context, pedido *db.Pedido, album *db.Albun) (recebedor, *bloqueio, error) {
	total, err := payment.ParaCentavos(pedido.ValorTotal)
	if err != nil || total == 0 {
		return recebedor{}, nil, err
	}
	r, b, err := recebedorDoAlbum(ctx, album, total)
	if err != nil || b != nil {
		return r, b, err
	}
	if pedido.RecebedorDefinido && pedido.IDContaMp != r.conta {
		return r, &bloqueio{http.StatusConflict, msgRecebedorMudou}, nil
	}
	return r, nil, nil
}

// definirRecebedor grava no pedido a conta e a comissão antes do primeiro
// pagamento. Depois disso elas não mudam: é nessa conta que os pagamentos do
// pedido são consultados.
func definirRecebedor(ctx context.Context, pedido *db.Pedido, album *db.Albun) (*bloqueio, error) {
	r, b, err := bloqueioDoRecebedor(ctx, pedido, album)
	if err != nil || b != nil || pedido.RecebedorDefinido {
		return b, err
	}
	if _, err := db.GetDB().ExecContext(ctx, `UPDATE pedidos SET recebedor_definido = TRUE, id_conta_mp = $2, taxa_plataforma = $3
		WHERE id = $1 AND NOT recebedor_definido`, pedido.ID, r.conta, r.taxa.String()); err != nil {
		return nil, err
	}
	atual, err := db.GetQueries().ObterPedidoPorID(ctx, pedido.ID)
	if err != nil {
		return nil, err
	}
	*pedido = atual
	if pedido.IDContaMp != r.conta { // outra requisição definiu antes
		return &bloqueio{http.StatusConflict, msgRecebedorMudou}, nil
	}
	return nil, nil
}

// ctxDoPedido faz as chamadas ao Mercado Pago usarem a conta que recebe o pedido.
func ctxDoPedido(ctx context.Context, pedido *db.Pedido) (context.Context, error) {
	if !pedido.IDContaMp.Valid {
		return payment.ComConta(ctx, ""), nil
	}
	token, _, err := plataforma.TokenDaConta(ctx, pedido.IDContaMp.Int64)
	if err != nil {
		return ctx, err
	}
	return payment.ComConta(ctx, token), nil
}

// donoDaConta devolve o ID no Mercado Pago de quem recebe o pedido; "" = plataforma.
func donoDaConta(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, pedido *db.Pedido) (id string, err error) {
	if !pedido.IDContaMp.Valid {
		return "", nil
	}
	err = q.QueryRowContext(ctx, `SELECT mp_user_id FROM contas_mp WHERE id = $1`, pedido.IDContaMp.Int64).Scan(&id)
	return id, err
}

// recebidoPor confere que o pagamento caiu na conta certa: o fotógrafo de um
// álbum não pode quitar o pedido de outro com um pagamento da própria conta.
func recebidoPor(pay *payment.Payment, dono string) bool {
	return dono == "" || pay.CollectorID == 0 || strconv.FormatInt(pay.CollectorID, 10) == dono
}

// vendaDisponivel informa às telas do álbum se dá para comprar agora.
func vendaDisponivel(ctx context.Context, album *db.Albun) bool {
	_, b, err := recebedorDoAlbum(ctx, album, 0)
	return err != nil || b == nil // na dúvida, deixa a compra responder
}
