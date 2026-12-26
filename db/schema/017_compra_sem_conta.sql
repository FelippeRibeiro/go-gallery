-- Compra sem conta: cada pedido ganha um token (link mágico por e-mail) e um
-- código curto (consulta por e-mail + código). Os dois reabrem a sessão da
-- conta-sombra do comprador (usuário cliente com senha_hash NULL).
ALTER TABLE pedidos ADD COLUMN IF NOT EXISTS acesso_token TEXT UNIQUE;
ALTER TABLE pedidos ADD COLUMN IF NOT EXISTS codigo TEXT;
CREATE INDEX IF NOT EXISTS idx_pedidos_codigo ON pedidos (codigo);
