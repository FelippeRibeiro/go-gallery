-- Até quando o checkout (preference) do pedido pode ser pago. Também serve de
-- reserva enquanto ele é criado. NULL com mp_preference_id preenchido = checkout
-- criado antes desta migração, sem prazo.
ALTER TABLE pedidos ADD COLUMN IF NOT EXISTS mp_preference_expira_em TIMESTAMPTZ NULL;

-- Pedidos pagos que repetem fotos (ou o álbum fechado) já pagas pelo mesmo
-- cliente em um pedido anterior. valor = parte repetida que ainda não foi devolvida.
CREATE OR REPLACE VIEW pedidos_sobrepostos AS
SELECT s.id_pedido, s.id_fotografo, s.valor::numeric(12,2) AS valor
FROM (
    SELECT p.id AS id_pedido, a.id_fotografo,
           CASE WHEN a.lote THEN p.valor_total
                ELSE (SELECT SUM(pf.valor_unitario) FROM pedidos_fotos pf
                      WHERE pf.id_pedido = p.id AND EXISTS (
                          SELECT 1 FROM pedidos_fotos pf2
                          INNER JOIN pedidos o ON o.id = pf2.id_pedido
                          WHERE pf2.id_fotografia = pf.id_fotografia
                            AND o.id_cliente = p.id_cliente AND o.status = 'pago'
                            AND (COALESCE(o.pago_em, o.criado_em AT TIME ZONE 'UTC'), o.id)
                              < (COALESCE(p.pago_em, p.criado_em AT TIME ZONE 'UTC'), p.id)))
           END - COALESCE(pg.valor_estornado, 0) AS valor
    FROM pedidos p
    INNER JOIN albuns a ON a.id = p.id_album
    LEFT JOIN pagamentos pg ON pg.id_pedido = p.id AND pg.mp_payment_id = p.mp_payment_id
    WHERE p.status = 'pago'
      AND (NOT a.lote OR EXISTS (
          SELECT 1 FROM pedidos o
          WHERE o.id_cliente = p.id_cliente AND o.id_album = p.id_album AND o.status = 'pago'
            AND (COALESCE(o.pago_em, o.criado_em AT TIME ZONE 'UTC'), o.id)
              < (COALESCE(p.pago_em, p.criado_em AT TIME ZONE 'UTC'), p.id)))
) s
WHERE s.valor > 0;
