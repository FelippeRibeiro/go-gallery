package db

// Este arquivo NÃO é gerado pelo sqlc — é código manual que complementa o código gerado.
// Contém:
//  1. Type aliases para os Row types de JOINs (mantém compatibilidade com os handlers).
//  2. Wrappers exportados com a assinatura posicional original, delegando aos helpers
//     internos (minúsculos) gerados pelo sqlc que recebem params struct.
//
// Execute "sqlc generate" para regenerar os demais arquivos deste pacote.

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ─── Type aliases para resultados de JOIN ─────────────────────────────────────
// Criados após "sqlc generate", estes tipos existirão nos arquivos gerados.

type ClienteAlbumInfo = ListarClientesAlbumRow
type FotografoAlbumInfo = ListarFotografosAlbumRow
type PedidoFotoInfo = ListarFotosPedidoRow
type PedidoResumo = ListarPedidosResumoPorClienteRow
type FotografoPublico = ListarFotografosComAlbumPublicoRow
type VendaInfo = ListarVendasRow
type VendasResumo = ResumoVendasRow

// ─── Wrappers com args posicionais ────────────────────────────────────────────

// VerificarFotografoAlbum retorna true se o fotógrafo é colaborador do álbum.
func (q *Queries) VerificarFotografoAlbum(ctx context.Context, idFotografo, idAlbum int64) (bool, error) {
	return q.verificarFotografoAlbum(ctx, verificarFotografoAlbumParams{
		IDFotografo: idFotografo,
		IDAlbum:     idAlbum,
	})
}

// VerificarAcessoClienteAlbum retorna true se o cliente tem acesso ao álbum.
func (q *Queries) VerificarAcessoClienteAlbum(ctx context.Context, idCliente, idAlbum int64) (bool, error) {
	return q.verificarAcessoClienteAlbum(ctx, verificarAcessoClienteAlbumParams{
		IDCliente: idCliente,
		IDAlbum:   idAlbum,
	})
}

// VerificarConvitePendente retorna true se existe convite válido e não utilizado.
func (q *Queries) VerificarConvitePendente(ctx context.Context, email string, idAlbum int64) (bool, error) {
	return q.verificarConvitePendente(ctx, verificarConvitePendenteParams{
		Email:   email,
		IDAlbum: idAlbum,
	})
}

// AssociarClienteAlbum insere o vínculo cliente↔álbum (ON CONFLICT DO NOTHING).
func (q *Queries) AssociarClienteAlbum(ctx context.Context, idCliente, idAlbum int64) (ClientesAlbun, error) {
	return q.associarClienteAlbum(ctx, associarClienteAlbumParams{
		IDCliente: idCliente,
		IDAlbum:   idAlbum,
	})
}

// AssociarFotografoAlbum insere o vínculo fotógrafo↔álbum (ON CONFLICT DO NOTHING).
func (q *Queries) AssociarFotografoAlbum(ctx context.Context, idFotografo, idAlbum int64) (FotografosAlbun, error) {
	return q.associarFotografoAlbum(ctx, associarFotografoAlbumParams{
		IDFotografo: idFotografo,
		IDAlbum:     idAlbum,
	})
}

// RemoverFotografoAlbum remove o vínculo fotógrafo↔álbum pelo ID da relação.
func (q *Queries) RemoverFotografoAlbum(ctx context.Context, id, idAlbum int64) error {
	return q.removerFotografoAlbum(ctx, removerFotografoAlbumParams{
		ID:      id,
		IDAlbum: idAlbum,
	})
}

// RemoverClienteAlbum remove o vínculo cliente↔álbum pelo ID da relação.
func (q *Queries) RemoverClienteAlbum(ctx context.Context, id, idAlbum int64) error {
	return q.removerClienteAlbum(ctx, removerClienteAlbumParams{
		ID:      id,
		IDAlbum: idAlbum,
	})
}

// RevogarConvite exclui um convite pelo ID e id_album.
func (q *Queries) RevogarConvite(ctx context.Context, id, idAlbum int64) error {
	return q.revogarConvite(ctx, revogarConviteParams{
		ID:      id,
		IDAlbum: idAlbum,
	})
}

// AtualizarPublicoAlbum alterna a visibilidade pública do álbum.
func (q *Queries) AtualizarPublicoAlbum(ctx context.Context, id int64, publico bool) (Albun, error) {
	return q.atualizarPublicoAlbum(ctx, atualizarPublicoAlbumParams{
		ID:      id,
		Publico: publico,
	})
}

// AtualizarCapaAlbum define a capa do álbum; capa_url é TEXT NULL no banco.
func (q *Queries) AtualizarCapaAlbum(ctx context.Context, id int64, capaUrl string) (Albun, error) {
	return q.atualizarCapaAlbum(ctx, atualizarCapaAlbumParams{
		ID:      id,
		CapaUrl: sql.NullString{String: capaUrl, Valid: capaUrl != ""},
	})
}

// AtualizarOrdemFotografia define a ordem de exibição de uma foto no álbum.
func (q *Queries) AtualizarOrdemFotografia(ctx context.Context, id, idAlbum, ordem int64) error {
	return q.atualizarOrdemFotografia(ctx, atualizarOrdemFotografiaParams{
		ID:      id,
		IDAlbum: idAlbum,
		Ordem:   ordem,
	})
}

// ListarFotografiasPorAlbumPaginado retorna fotos de um álbum com paginação.
func (q *Queries) ListarFotografiasPorAlbumPaginado(ctx context.Context, idAlbum, limit, offset int64) ([]Fotografia, error) {
	return q.listarFotografiasPorAlbumPaginado(ctx, listarFotografiasPorAlbumPaginadoParams{
		IDAlbum: idAlbum,
		Limit:   int32(limit),
		Offset:  int32(offset),
	})
}

// CriarPedido cria um pedido com status 'pendente'. A referência (UUID) é a
// external_reference usada no Mercado Pago — única por pedido, sobrevive a
// resets do banco (o ID numérico colide).
func (q *Queries) CriarPedido(ctx context.Context, idCliente, idAlbum int64, valorTotal, referencia string) (Pedido, error) {
	return q.criarPedido(ctx, criarPedidoParams{
		IDCliente:  idCliente,
		IDAlbum:    idAlbum,
		ValorTotal: valorTotal,
		Referencia: sql.NullString{String: referencia, Valid: referencia != ""},
	})
}

// CriarPedidoFoto associa uma foto a um pedido (ON CONFLICT DO NOTHING).
func (q *Queries) CriarPedidoFoto(ctx context.Context, idPedido, idFotografia int64, valorUnitario string) error {
	return q.criarPedidoFoto(ctx, criarPedidoFotoParams{
		IDPedido:      idPedido,
		IDFotografia:  idFotografia,
		ValorUnitario: valorUnitario,
	})
}

// ListarFotoIDsCompradas retorna os IDs das fotos que o cliente já comprou
// (pedido com status 'pago') em um álbum.
func (q *Queries) ListarFotoIDsCompradas(ctx context.Context, idCliente, idAlbum int64) ([]int64, error) {
	return q.listarFotoIDsCompradas(ctx, listarFotoIDsCompradasParams{
		IDCliente: idCliente,
		IDAlbum:   idAlbum,
	})
}

// ClienteComprouAlbum retorna true se o cliente tem algum pedido pago no álbum.
// Usado em álbuns de venda completa (lote): comprou uma vez, é dono do álbum
// inteiro — inclusive de fotos adicionadas depois.
func (q *Queries) ClienteComprouAlbum(ctx context.Context, idCliente, idAlbum int64) (bool, error) {
	return q.clienteComprouAlbum(ctx, clienteComprouAlbumParams{
		IDCliente: idCliente,
		IDAlbum:   idAlbum,
	})
}

// AtualizarPreferenciaPedido grava o checkout criado no Mercado Pago, se o
// pedido ainda aponta para o anterior. false = outra requisição gravou antes.
func (q *Queries) AtualizarPreferenciaPedido(ctx context.Context, id int64, anterior sql.NullString, preferenceID string, expira time.Time) (bool, error) {
	n, err := q.atualizarPreferenciaPedido(ctx, atualizarPreferenciaPedidoParams{
		ID:           id,
		Anterior:     anterior,
		PreferenceID: preferenceID,
		ExpiraEm:     expira,
	})
	return n > 0, err
}

// FecharPreferenciaPedido registra que o checkout informado não pode mais ser pago.
func (q *Queries) FecharPreferenciaPedido(ctx context.Context, id int64, preferenceID sql.NullString) error {
	return q.fecharPreferenciaPedido(ctx, fecharPreferenciaPedidoParams{ID: id, PreferenceID: preferenceID})
}

// TravarPedidosClienteAlbum serializa, até o fim da transação, a criação de
// pedidos do mesmo cliente no mesmo álbum.
func (q *Queries) TravarPedidosClienteAlbum(ctx context.Context, idCliente, idAlbum int64) error {
	return q.travarPedidosClienteAlbum(ctx, fmt.Sprintf("pedido:%d:%d", idCliente, idAlbum))
}

// ObterPedidoEquivalente devolve um pedido ainda não pago com as mesmas fotos e
// o mesmo total, ou sql.ErrNoRows. fotoIDs: IDs em ordem crescente, separados
// por vírgula.
func (q *Queries) ObterPedidoEquivalente(ctx context.Context, idCliente, idAlbum int64, valorTotal, fotoIDs string, conta sql.NullInt64) (Pedido, error) {
	return q.obterPedidoEquivalente(ctx, obterPedidoEquivalenteParams{
		IDContaMp:  conta,
		IDCliente:  idCliente,
		IDAlbum:    idAlbum,
		ValorTotal: valorTotal,
		FotoIds:    fotoIDs,
	})
}

// AtualizarStatusPedido grava o status do pedido. Chame somente com a linha
// travada por ObterPedidoParaAtualizar. paymentID vazio mantém o atual; pagoEm
// só é gravado se ainda não houver data.
func (q *Queries) AtualizarStatusPedido(ctx context.Context, id int64, status, paymentID string, pagoEm sql.NullTime) error {
	return q.atualizarStatusPedido(ctx, atualizarStatusPedidoParams{
		ID:          id,
		Status:      status,
		MpPaymentID: sql.NullString{String: paymentID, Valid: paymentID != ""},
		PagoEm:      pagoEm,
	})
}

// ReservarTentativaPix devolve o número e a expiração da tentativa de PIX em
// curso, abrindo uma nova se a atual expira antes de minimo. Cliques
// simultâneos recebem a mesma tentativa. sql.ErrNoRows = pedido não pagável.
func (q *Queries) ReservarTentativaPix(ctx context.Context, id int64, minimo, novaExpiracao time.Time) (int64, time.Time, error) {
	t, err := q.reservarTentativaPix(ctx, reservarTentativaPixParams{
		ID:            id,
		Minimo:        minimo,
		NovaExpiracao: novaExpiracao,
	})
	return t.PixTentativa, t.PixExpiraEm.Time, err
}

// EncerrarTentativaPix descarta a tentativa, se ela ainda for a atual.
func (q *Queries) EncerrarTentativaPix(ctx context.Context, id, tentativa int64) error {
	return q.encerrarTentativaPix(ctx, encerrarTentativaPixParams{ID: id, PixTentativa: tentativa})
}

// DescartarPagamentoPendente cancela localmente um pagamento que o MP não conhece mais.
func (q *Queries) DescartarPagamentoPendente(ctx context.Context, mpPaymentID string) error {
	return q.descartarPagamentoPendente(ctx, mpPaymentID)
}

// AtualizarBioFotografo salva o texto de bio; bio é TEXT NULL no banco.
func (q *Queries) AtualizarBioFotografo(ctx context.Context, id int64, bio string) error {
	return q.atualizarBioFotografo(ctx, atualizarBioFotografoParams{
		ID:  id,
		Bio: sql.NullString{String: bio, Valid: bio != ""},
	})
}

// AtualizarFotoPerfilFotografo salva a key/URL da foto de perfil; foto_perfil é TEXT NULL no banco.
func (q *Queries) AtualizarFotoPerfilFotografo(ctx context.Context, id int64, fotoPerfil string) error {
	return q.atualizarFotoPerfilFotografo(ctx, atualizarFotoPerfilFotografoParams{
		ID:         id,
		FotoPerfil: sql.NullString{String: fotoPerfil, Valid: fotoPerfil != ""},
	})
}
