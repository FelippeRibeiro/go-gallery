-- Revogação de sessão no logout. O JWT é sem estado; para o logout encerrá-lo no
-- servidor, cada usuário tem uma versão de sessão embutida no token. O logout
-- incrementa a versão, e ValidarSessao recusa tokens de versão anterior — sem
-- depender de relógio. Encerra as sessões em todos os dispositivos da conta.
ALTER TABLE usuarios ADD COLUMN IF NOT EXISTS sessao_versao INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usuarios DROP COLUMN IF EXISTS sessoes_invalidas_antes;
