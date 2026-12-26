-- name: criarPedido :one
INSERT INTO pedidos (id_cliente, id_album, status, valor_total, referencia)
VALUES ($1, $2, 'pendente', $3, $4)
RETURNING *;

-- name: ObterPedidoPorReferencia :one
SELECT * FROM pedidos WHERE referencia = $1;

-- name: criarPedidoFoto :exec
INSERT INTO pedidos_fotos (id_pedido, id_fotografia, valor_unitario)
VALUES ($1, $2, $3)
ON CONFLICT (id_pedido, id_fotografia) DO NOTHING;

-- name: ObterPedidoPorID :one
SELECT * FROM pedidos WHERE id = $1;

-- Trava a linha do pedido: toda mudança de status acontece sob esta trava.
-- name: ObterPedidoParaAtualizar :one
SELECT * FROM pedidos WHERE id = $1 FOR UPDATE;

-- Serializa a criação de pedidos do mesmo cliente no mesmo álbum.
-- name: travarPedidosClienteAlbum :exec
SELECT pg_advisory_xact_lock(hashtextextended(@chave::text, 0));

-- FOR SHARE: o preço e a forma de venda não mudam enquanto o pedido é criado.
-- name: ObterAlbumParaPedido :one
SELECT * FROM albuns WHERE id = $1 AND ativo = TRUE FOR SHARE;

-- Pedido ainda não pago com as mesmas fotos (IDs em ordem crescente, separados
-- por vírgula) e o mesmo total.
-- name: obterPedidoEquivalente :one
SELECT p.* FROM pedidos p
WHERE p.id_cliente = @id_cliente
  AND p.id_album = @id_album
  AND p.status IN ('pendente', 'falhou')
  AND p.referencia IS NOT NULL
  AND p.valor_total = @valor_total
  AND (NOT p.recebedor_definido OR (p.id_conta_mp IS NOT DISTINCT FROM sqlc.narg('id_conta_mp')::bigint))
  AND (SELECT string_agg(pf.id_fotografia::text, ',' ORDER BY pf.id_fotografia)
       FROM pedidos_fotos pf WHERE pf.id_pedido = p.id) = @foto_ids::text
ORDER BY p.id DESC
LIMIT 1;

-- name: listarFotoIDsCompradas :many
SELECT pf.id_fotografia
FROM pedidos_fotos pf
INNER JOIN pedidos p ON p.id = pf.id_pedido
WHERE p.id_cliente = $1 AND p.id_album = $2 AND p.status = 'pago';

-- name: clienteComprouAlbum :one
SELECT EXISTS(
  SELECT 1 FROM pedidos
  WHERE id_cliente = $1 AND id_album = $2 AND status = 'pago'
);

-- Verdadeiro se alguma foto deste pedido já foi comprada em OUTRO pedido pago.
-- name: PedidoTemFotoJaComprada :one
SELECT EXISTS(
  SELECT 1
  FROM pedidos p
  INNER JOIN pedidos_fotos pf ON pf.id_pedido = p.id
  INNER JOIN pedidos_fotos pf2 ON pf2.id_fotografia = pf.id_fotografia
  INNER JOIN pedidos p2 ON p2.id = pf2.id_pedido
  WHERE p.id = $1 AND p2.id <> p.id AND p2.id_cliente = p.id_cliente AND p2.status = 'pago'
);

-- Guarda o checkout criado. A condição faz só um de dois cliques simultâneos valer.
-- name: atualizarPreferenciaPedido :execrows
UPDATE pedidos SET mp_preference_id = @preference_id::text, mp_preference_expira_em = @expira_em::timestamptz
WHERE id = @id AND mp_preference_id IS NOT DISTINCT FROM sqlc.narg('anterior')::text;

-- Reserva o prazo do checkout antes de ele ser criado no MP.
-- name: ReservarPreferencia :exec
UPDATE pedidos SET mp_preference_expira_em = $2 WHERE id = $1;

-- O checkout informado não pode mais ser pago.
-- name: fecharPreferenciaPedido :exec
UPDATE pedidos SET mp_preference_expira_em = NOW()
WHERE id = @id AND mp_preference_id IS NOT DISTINCT FROM sqlc.narg('preference_id')::text;

-- Outros pedidos do cliente com alguma das mesmas fotos (ou do mesmo álbum
-- fechado) que já foram pagos ou ainda podem ser. Chame com
-- travarPedidosClienteAlbum.
-- name: PedidosConcorrentes :many
SELECT o.*
FROM pedidos p
INNER JOIN albuns a ON a.id = p.id_album
INNER JOIN pedidos o ON o.id_cliente = p.id_cliente AND o.id_album = p.id_album AND o.id <> p.id
WHERE p.id = $1
  AND (a.lote OR EXISTS (
      SELECT 1 FROM pedidos_fotos x
      INNER JOIN pedidos_fotos y ON y.id_fotografia = x.id_fotografia
      WHERE x.id_pedido = p.id AND y.id_pedido = o.id))
  AND (o.status = 'pago' OR (o.status IN ('pendente', 'falhou') AND (
      o.pix_expira_em > NOW()
      OR o.mp_preference_expira_em > NOW()
      OR (o.mp_preference_id IS NOT NULL AND o.mp_preference_expira_em IS NULL)
      OR EXISTS (
          SELECT 1 FROM pagamentos pg
          WHERE pg.id_pedido = o.id AND pg.status IN ('pending', 'in_process', 'authorized')
            AND (pg.expira_em IS NULL OR pg.expira_em > NOW())))))
ORDER BY o.id;

-- Verdadeiro se alguma foto do pedido foi retirada do álbum.
-- name: PedidoTemFotoRemovida :one
SELECT EXISTS(
  SELECT 1 FROM pedidos_fotos pf
  INNER JOIN fotografias f ON f.id = pf.id_fotografia
  WHERE pf.id_pedido = $1 AND f.ativo = FALSE
);

-- Só deve ser chamada com a linha travada por ObterPedidoParaAtualizar.
-- pago_em guarda a primeira confirmação.
-- name: atualizarStatusPedido :exec
UPDATE pedidos
SET status = @status,
    mp_payment_id = COALESCE(sqlc.narg('mp_payment_id')::text, mp_payment_id),
    pago_em = COALESCE(pago_em, sqlc.narg('pago_em')::timestamptz)
WHERE id = @id;

-- Conclui um pedido gratuito. A condição no UPDATE garante uma única transição.
-- name: ConcluirPedidoGratuito :execrows
UPDATE pedidos SET status = 'pago', pago_em = NOW()
WHERE id = $1 AND valor_total = 0 AND status IN ('pendente', 'falhou');

-- Reserva a tentativa de PIX: mantém a atual se ela ainda tem prazo, senão abre
-- a próxima. O UPDATE trava a linha, então cliques simultâneos recebem a mesma.
-- name: reservarTentativaPix :one
UPDATE pedidos
SET pix_tentativa = CASE WHEN pix_expira_em > @minimo::timestamptz THEN pix_tentativa ELSE pix_tentativa + 1 END,
    pix_expira_em = CASE WHEN pix_expira_em > @minimo::timestamptz THEN pix_expira_em ELSE @nova_expiracao::timestamptz END
WHERE id = @id AND status IN ('pendente', 'falhou')
RETURNING pix_tentativa, pix_expira_em;

-- Descarta a tentativa informada para que a próxima use outra chave.
-- name: encerrarTentativaPix :exec
UPDATE pedidos SET pix_expira_em = NULL WHERE id = $1 AND pix_tentativa = $2;

-- Encerra a tentativa cujo PIX já terminou (cancelado, recusado...): a próxima
-- precisa de outra chave de idempotência.
-- name: EncerrarTentativaPixTerminada :exec
UPDATE pedidos p SET pix_expira_em = NULL
WHERE p.id = $1 AND EXISTS (
  SELECT 1 FROM pagamentos pg
  WHERE pg.id_pedido = p.id AND pg.metodo = 'pix'
    AND pg.status NOT IN ('pending', 'in_process', 'authorized')
    AND date_trunc('second', pg.expira_em) = date_trunc('second', p.pix_expira_em)
);

-- Grava o estado de um pagamento. Uma resposta mais antiga que a já gravada é
-- ignorada; taxa e líquido, uma vez conhecidos, não são apagados.
-- name: SalvarPagamento :exec
INSERT INTO pagamentos (
    id_pedido, mp_payment_id, metodo, tipo, status, status_detalhe,
    valor_bruto, valor_taxa, valor_liquido, valor_estornado,
    criado_em, aprovado_em, estornado_em, expira_em, atualizado_em
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (mp_payment_id) DO UPDATE SET
    metodo          = EXCLUDED.metodo,
    tipo            = EXCLUDED.tipo,
    status          = EXCLUDED.status,
    status_detalhe  = EXCLUDED.status_detalhe,
    valor_bruto     = EXCLUDED.valor_bruto,
    valor_taxa      = COALESCE(pagamentos.valor_taxa, EXCLUDED.valor_taxa),
    valor_liquido   = COALESCE(pagamentos.valor_liquido, EXCLUDED.valor_liquido),
    valor_estornado = EXCLUDED.valor_estornado,
    aprovado_em     = COALESCE(EXCLUDED.aprovado_em, pagamentos.aprovado_em),
    estornado_em    = COALESCE(pagamentos.estornado_em, EXCLUDED.estornado_em),
    expira_em       = COALESCE(EXCLUDED.expira_em, pagamentos.expira_em),
    atualizado_em   = EXCLUDED.atualizado_em
WHERE pagamentos.id_pedido = EXCLUDED.id_pedido
  AND pagamentos.atualizado_em <= EXCLUDED.atualizado_em;

-- name: ListarPagamentosPedido :many
SELECT * FROM pagamentos WHERE id_pedido = $1 ORDER BY criado_em, id;

-- Pagamento que o MP não encontra (404): deixa de contar como pendente, mas só
-- depois do prazo. Antes disso o QR ainda pode ser pago, e descartá-lo por uma
-- falha momentânea geraria um segundo QR para o mesmo pedido.
-- name: descartarPagamentoPendente :exec
UPDATE pagamentos SET status = 'cancelled', status_detalhe = 'not_found'
WHERE mp_payment_id = $1 AND status = 'pending'
  AND (expira_em IS NULL OR expira_em < NOW());

-- name: ListarFotosPedido :many
SELECT pf.id, pf.id_pedido, pf.id_fotografia, pf.valor_unitario,
       f.url_alta, f.url_baixa
FROM pedidos_fotos pf
INNER JOIN fotografias f ON f.id = pf.id_fotografia
WHERE pf.id_pedido = $1
ORDER BY f.ordem, f.id;

-- name: ListarPedidosResumoPorCliente :many
SELECT p.id, p.id_cliente, p.id_album, p.status, p.valor_total, p.criado_em,
       a.titulo AS album_titulo, a.capa_url,
       (SELECT COUNT(*) FROM pedidos_fotos pf WHERE pf.id_pedido = p.id) AS total_fotos
FROM pedidos p
INNER JOIN albuns a ON a.id = p.id_album
WHERE p.id_cliente = $1
ORDER BY p.criado_em DESC;

-- ─── Vendas (visão do fotógrafo dono do álbum) ───────────────────────────────
-- Filtros vazios ('') não restringem. As somas são feitas em NUMERIC no banco.

-- name: ListarVendas :many
SELECT v.id, v.id_cliente, v.id_album, v.status, v.valor_total, v.criado_em, v.pago_em,
       v.album_titulo, v.capa_url, v.cliente_nome, v.cliente_email, v.metodo,
       COALESCE(v.valor_taxa::numeric(12,2)::text, '')::text AS valor_taxa,
       -- O que sobrou da venda, como no resumo: já sem os estornos.
       CASE WHEN v.status = 'estornado' THEN '0.00'
            ELSE COALESCE((v.valor_liquido - v.valor_estornado)::numeric(12,2)::text, '') END::text AS valor_liquido,
       v.valor_estornado::numeric(12,2)::text AS valor_estornado,
       (SELECT COUNT(*) FROM pedidos_fotos pf WHERE pf.id_pedido = v.id) AS total_fotos
FROM vendas_financeiro v
WHERE v.id_fotografo = @id_fotografo
  AND v.data_ref >= COALESCE(NULLIF(@de::text, '')::date, '-infinity'::date)
  AND v.data_ref <= COALESCE(NULLIF(@ate::text, '')::date, 'infinity'::date)
  AND (@status::text = '' OR v.status = @status::text)
ORDER BY v.criado_em DESC, v.id DESC
LIMIT @limite::bigint OFFSET @deslocamento::bigint;

-- name: ContarVendas :one
SELECT COUNT(*) FROM vendas_financeiro v
WHERE v.id_fotografo = @id_fotografo
  AND v.data_ref >= COALESCE(NULLIF(@de::text, '')::date, '-infinity'::date)
  AND v.data_ref <= COALESCE(NULLIF(@ate::text, '')::date, 'infinity'::date)
  AND (@status::text = '' OR v.status = @status::text);

-- "Bruto" inclui o que foi estornado depois; "líquido" considera só pedidos
-- pagos com taxa conhecida, já descontados os estornos parciais.
-- name: ResumoVendas :one
SELECT
    COALESCE(SUM(v.valor_total) FILTER (WHERE v.status IN ('pago', 'estornado')), 0)::numeric(12,2)::text AS total_bruto,
    COALESCE(SUM(v.valor_taxa) FILTER (WHERE v.status = 'pago'), 0)::numeric(12,2)::text AS total_taxas,
    COALESCE(SUM(v.valor_liquido - v.valor_estornado) FILTER (WHERE v.status = 'pago'), 0)::numeric(12,2)::text AS total_liquido,
    COALESCE(SUM(v.valor_estornado), 0)::numeric(12,2)::text AS total_estornado,
    COALESCE(SUM(v.valor_total) FILTER (WHERE v.status = 'pendente'), 0)::numeric(12,2)::text AS total_pendente,
    COALESCE(AVG(v.valor_total) FILTER (WHERE v.status IN ('pago', 'estornado') AND v.valor_total > 0), 0)::numeric(12,2)::text AS ticket_medio,
    COALESCE(SUM(v.valor_total) FILTER (WHERE v.status = 'pago' AND v.valor_liquido IS NULL), 0)::numeric(12,2)::text AS total_sem_taxa,
    COUNT(*) FILTER (WHERE v.status = 'pago') AS pedidos_pagos,
    COUNT(*) FILTER (WHERE v.status = 'pendente') AS pedidos_pendentes,
    COUNT(*) FILTER (WHERE v.status = 'falhou') AS pedidos_falhos,
    COUNT(*) FILTER (WHERE v.status = 'estornado') AS pedidos_estornados,
    COUNT(*) FILTER (WHERE v.status = 'pago' AND v.valor_liquido IS NULL) AS pedidos_sem_taxa
FROM vendas_financeiro v
WHERE v.id_fotografo = @id_fotografo
  AND v.data_ref >= COALESCE(NULLIF(@de::text, '')::date, '-infinity'::date)
  AND v.data_ref <= COALESCE(NULLIF(@ate::text, '')::date, 'infinity'::date);

-- name: VendasPorMes :many
SELECT to_char(v.data_ref, 'YYYY-MM')::text AS mes,
       SUM(v.valor_total)::numeric(12,2)::text AS bruto,
       SUM(v.valor_estornado)::numeric(12,2)::text AS estornado,
       COUNT(*) AS pedidos
FROM vendas_financeiro v
WHERE v.id_fotografo = @id_fotografo
  AND v.status IN ('pago', 'estornado')
  AND v.data_ref >= COALESCE(NULLIF(@de::text, '')::date, '-infinity'::date)
  AND v.data_ref <= COALESCE(NULLIF(@ate::text, '')::date, 'infinity'::date)
GROUP BY 1
ORDER BY 1;

-- name: AlbunsMaisVendidos :many
SELECT v.id_album, v.album_titulo::text AS album_titulo,
       SUM(v.valor_total - v.valor_estornado)::numeric(12,2)::text AS total,
       COUNT(*) AS pedidos
FROM vendas_financeiro v
WHERE v.id_fotografo = @id_fotografo
  AND v.status = 'pago'
  AND v.data_ref >= COALESCE(NULLIF(@de::text, '')::date, '-infinity'::date)
  AND v.data_ref <= COALESCE(NULLIF(@ate::text, '')::date, 'infinity'::date)
GROUP BY v.id_album, v.album_titulo
HAVING SUM(v.valor_total - v.valor_estornado) > 0
ORDER BY SUM(v.valor_total - v.valor_estornado) DESC, v.id_album
LIMIT 5;

-- Pagamentos aprovados além do que quitou o pedido: dinheiro a devolver.
-- name: PagamentosDuplicados :one
SELECT COUNT(*) AS quantidade,
       COALESCE(SUM(pg.valor_bruto - pg.valor_estornado), 0)::numeric(12,2)::text AS total
FROM pagamentos pg
INNER JOIN pedidos p ON p.id = pg.id_pedido
INNER JOIN albuns a ON a.id = p.id_album
WHERE a.id_fotografo = $1
  AND pg.status = 'approved'
  AND p.status = 'pago'
  AND pg.mp_payment_id IS DISTINCT FROM p.mp_payment_id;

-- Vendas que repetem fotos já pagas pelo cliente em outro pedido.
-- name: VendasSobrepostas :many
SELECT s.id_pedido, (SUM(s.valor) OVER ())::numeric(12,2)::text AS total
FROM pedidos_sobrepostos s
WHERE s.id_fotografo = $1
ORDER BY s.id_pedido;

-- name: ValorSobrepostoVenda :one
SELECT COALESCE(SUM(s.valor), 0)::numeric(12,2)::text AS valor
FROM pedidos_sobrepostos s
WHERE s.id_pedido = $1;

-- name: DefinirAcessoPedido :exec
-- Grava o token do link mágico e o código curto de consulta no pedido.
UPDATE pedidos SET acesso_token = $2, codigo = $3 WHERE id = $1;

-- name: ObterPedidoPorToken :one
SELECT * FROM pedidos WHERE acesso_token = $1;

-- name: ObterPedidoPorEmailCodigo :one
-- Consulta sem login: casa o código do pedido com o e-mail da conta-sombra.
SELECT p.* FROM pedidos p
INNER JOIN usuarios u ON u.id = p.id_cliente
WHERE p.codigo = $2 AND LOWER(BTRIM(u.email)) = LOWER(BTRIM($1::text))
ORDER BY p.id DESC
LIMIT 1;
