-- Tokens de redefinição de senha. Só o hash (SHA-256) é gravado: quem ler o
-- banco não consegue usar os links enviados por e-mail.
CREATE TABLE IF NOT EXISTS tokens_redefinicao_senha (
    id         BIGSERIAL   PRIMARY KEY,
    id_usuario BIGINT      NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    token_hash TEXT        NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    criado_em  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_tokens_redefinicao_usuario ON tokens_redefinicao_senha (id_usuario);

-- A busca de contas por e-mail ignora maiúsculas e espaços. O índice não é
-- único porque contas antigas podem diferir apenas pela caixa das letras.
CREATE INDEX IF NOT EXISTS idx_usuarios_email_normalizado ON usuarios (LOWER(BTRIM(email)));
