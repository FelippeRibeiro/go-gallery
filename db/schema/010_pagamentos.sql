-- Histórico de pagamentos do Mercado Pago. Um pedido pode ter vários (PIX
-- expirado, cartão recusado, pagamento em duplicidade...); pedidos.mp_payment_id
-- aponta para aquele que efetivamente pagou o pedido.
CREATE TABLE IF NOT EXISTS pagamentos (
    id              BIGSERIAL PRIMARY KEY,
    id_pedido       BIGINT        NOT NULL REFERENCES pedidos(id),
    mp_payment_id   TEXT          NOT NULL UNIQUE,
    metodo          TEXT          NOT NULL DEFAULT '', -- payment_method_id (pix, visa...)
    tipo            TEXT          NOT NULL DEFAULT '', -- payment_type_id (bank_transfer, credit_card...)
    status          TEXT          NOT NULL,            -- status original do MP
    status_detalhe  TEXT          NOT NULL DEFAULT '',
    valor_bruto     NUMERIC(12,2) NOT NULL,
    valor_taxa      NUMERIC(12,2) NULL, -- NULL = o MP ainda não informou
    valor_liquido   NUMERIC(12,2) NULL, -- NULL = o MP ainda não informou
    valor_estornado NUMERIC(12,2) NOT NULL DEFAULT 0,
    criado_em       TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    aprovado_em     TIMESTAMPTZ   NULL,
    estornado_em    TIMESTAMPTZ   NULL,
    expira_em       TIMESTAMPTZ   NULL,
    -- date_last_updated do MP: impede que uma resposta antiga sobrescreva uma nova.
    atualizado_em   TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_pagamentos_pedido ON pagamentos (id_pedido);

-- pago_em fica NULL nos pedidos pagos antes desta migração: a data real não foi
-- registrada, e os relatórios usam criado_em no lugar.
-- pix_tentativa/pix_expira_em identificam a tentativa de PIX em curso: repetir a
-- chamada ao MP usa a mesma chave de idempotência e o mesmo corpo.
ALTER TABLE pedidos
    ADD COLUMN IF NOT EXISTS pago_em       TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS pix_tentativa INT         NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS pix_expira_em TIMESTAMPTZ NULL;

-- NOT VALID: vale para toda escrita nova sem falhar por causa de linhas antigas.
ALTER TABLE pedidos
    ADD CONSTRAINT pedidos_status_check
    CHECK (status IN ('pendente', 'pago', 'falhou', 'estornado')) NOT VALID;

-- Base única dos relatórios do fotógrafo. criado_em é TIMESTAMP em UTC; as datas
-- são convertidas para o horário de Brasília. data_ref é o dia do pagamento ou,
-- se não houve, o da criação do pedido.
CREATE OR REPLACE VIEW vendas_financeiro AS
SELECT p.id,
       a.id_fotografo,
       p.id_album,
       a.titulo AS album_titulo,
       a.capa_url,
       p.id_cliente,
       u.nome  AS cliente_nome,
       u.email AS cliente_email,
       p.status,
       p.valor_total,
       p.criado_em,
       p.pago_em,
       (COALESCE(p.pago_em, p.criado_em AT TIME ZONE 'UTC') AT TIME ZONE 'America/Sao_Paulo')::date AS data_ref,
       COALESCE(pg.metodo, '') AS metodo,
       CASE WHEN p.valor_total = 0 THEN 0::numeric(12,2) ELSE pg.valor_taxa END AS valor_taxa,
       CASE WHEN p.valor_total = 0 THEN 0::numeric(12,2) ELSE pg.valor_liquido END AS valor_liquido,
       CASE WHEN p.status = 'estornado' THEN p.valor_total
            WHEN p.status = 'pago' THEN COALESCE(pg.valor_estornado, 0)
            ELSE 0 END AS valor_estornado
FROM pedidos p
INNER JOIN albuns a ON a.id = p.id_album
INNER JOIN usuarios u ON u.id = p.id_cliente
LEFT JOIN pagamentos pg ON pg.id_pedido = p.id
                       AND pg.mp_payment_id = p.mp_payment_id
                       AND p.status IN ('pago', 'estornado');

CREATE INDEX IF NOT EXISTS idx_pedidos_cliente_album ON pedidos (id_cliente, id_album);
CREATE INDEX IF NOT EXISTS idx_pedidos_album ON pedidos (id_album);
