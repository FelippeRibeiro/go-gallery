-- Índices para as chaves estrangeiras e ordenações usadas nas consultas.
-- Ficam de fora as colunas já cobertas por UNIQUE (que cria índice próprio):
-- usuarios.email, convites.token, pedidos.referencia, pedidos_fotos.id_pedido,
-- clientes_albuns.id_cliente e fotografos_albuns.id_fotografo; e pedidos e
-- pagamentos, indexados na 010.

-- Fotos de um álbum, já na ordem de exibição (listagem, paginação e contagem).
CREATE INDEX IF NOT EXISTS idx_fotografias_album_ordem ON fotografias (id_album, ordem, id);

-- Álbuns de um fotógrafo, do mais recente ao mais antigo; também serve às vendas.
CREATE INDEX IF NOT EXISTS idx_albuns_fotografo_criado ON albuns (id_fotografo, criado_em DESC);

-- Vitrine pública: indexa só os álbuns visíveis.
CREATE INDEX IF NOT EXISTS idx_albuns_publicos_criado ON albuns (criado_em DESC) WHERE publico AND ativo;

-- Pessoas e convites de um álbum (o UNIQUE existente começa pelo usuário).
CREATE INDEX IF NOT EXISTS idx_clientes_albuns_album ON clientes_albuns (id_album);
CREATE INDEX IF NOT EXISTS idx_fotografos_albuns_album ON fotografos_albuns (id_album);
CREATE INDEX IF NOT EXISTS idx_convites_album_criado ON convites (id_album, criado_em DESC);

-- "Esta foto já foi vendida?", ao excluir uma foto e ao checar compra repetida.
CREATE INDEX IF NOT EXISTS idx_pedidos_fotos_fotografia ON pedidos_fotos (id_fotografia);
