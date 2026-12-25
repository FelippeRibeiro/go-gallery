-- Configuração da plataforma editada no painel do administrador (uma linha só).
-- Campos ausentes no JSON valem o padrão definido em internal/plataforma.
CREATE TABLE IF NOT EXISTS configuracao (
    id            SMALLINT    PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    dados         JSONB       NOT NULL DEFAULT '{}',
    atualizado_em TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Contas do Mercado Pago que os fotógrafos conectaram para receber as vendas.
-- Os tokens são cifrados pela aplicação. Uma conta desconectada continua aqui
-- para acompanhar os pagamentos já iniciados nela.
CREATE TABLE IF NOT EXISTS contas_mp (
    id            BIGSERIAL   PRIMARY KEY,
    id_usuario    BIGINT      NOT NULL REFERENCES usuarios(id),
    mp_user_id    TEXT        NOT NULL,
    access_token  BYTEA       NOT NULL,
    refresh_token BYTEA       NOT NULL,
    expira_em     TIMESTAMPTZ NOT NULL,
    ativa         BOOLEAN     NOT NULL DEFAULT TRUE,
    erro          TEXT        NOT NULL DEFAULT '', -- por que é preciso conectar de novo
    criado_em     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    atualizado_em TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (id_usuario, mp_user_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_contas_mp_ativa ON contas_mp (id_usuario) WHERE ativa;
CREATE INDEX IF NOT EXISTS idx_contas_mp_user ON contas_mp (mp_user_id);

-- Autorizações em andamento. Só o hash do state é gravado; cada uma vale uma vez.
CREATE TABLE IF NOT EXISTS mp_autorizacoes (
    state_hash TEXT        PRIMARY KEY,
    id_usuario BIGINT      NOT NULL REFERENCES usuarios(id) ON DELETE CASCADE,
    verifier   TEXT        NOT NULL,
    expira_em  TIMESTAMPTZ NOT NULL
);

-- Quem recebe o pedido, decidido antes do primeiro pagamento e nunca mudado:
-- id_conta_mp NULL = conta da plataforma. taxa_plataforma é a comissão retida.
ALTER TABLE pedidos
    ADD COLUMN IF NOT EXISTS recebedor_definido BOOLEAN       NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS id_conta_mp        BIGINT        NULL REFERENCES contas_mp(id),
    ADD COLUMN IF NOT EXISTS taxa_plataforma    NUMERIC(12,2) NOT NULL DEFAULT 0;
UPDATE pedidos SET recebedor_definido = TRUE
WHERE status IN ('pago', 'estornado') OR mp_preference_id IS NOT NULL OR mp_payment_id IS NOT NULL OR pix_tentativa > 0;

-- Bytes ocupados (original + prévia). 0 = foto antiga, medida em segundo plano.
ALTER TABLE fotografias ADD COLUMN IF NOT EXISTS tamanho BIGINT NOT NULL DEFAULT 0;

-- Álbuns excluídos: depois do prazo, as fotos que ninguém pediu são apagadas do
-- armazenamento. Álbuns excluídos antes desta migração não entram.
CREATE TABLE IF NOT EXISTS albuns_excluidos (
    id_album    BIGINT      PRIMARY KEY REFERENCES albuns(id) ON DELETE CASCADE,
    excluido_em TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Plano premium: assinatura mensal no Mercado Pago (conta da plataforma).
CREATE TABLE IF NOT EXISTS assinaturas (
    id                BIGSERIAL     PRIMARY KEY,
    id_usuario        BIGINT        NOT NULL REFERENCES usuarios(id),
    referencia        TEXT          NOT NULL UNIQUE,
    mp_preapproval_id TEXT          NULL UNIQUE,
    link              TEXT          NOT NULL DEFAULT '',
    status            TEXT          NOT NULL DEFAULT 'pending', -- status original do MP
    valor             NUMERIC(12,2) NOT NULL,
    cobrancas         INT           NOT NULL DEFAULT 0,
    total_cobrado     NUMERIC(12,2) NOT NULL DEFAULT 0,
    paga_ate          TIMESTAMPTZ   NULL, -- o plano vale até aqui
    autorizada_em     TIMESTAMPTZ   NULL,
    proxima_cobranca  TIMESTAMPTZ   NULL,
    criado_em         TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    consultada_em     TIMESTAMPTZ   NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_assinaturas_usuario ON assinaturas (id_usuario);

-- Premium concedido pelo administrador, sem cobrança.
ALTER TABLE usuarios ADD COLUMN IF NOT EXISTS premium_cortesia_ate TIMESTAMPTZ NULL;

-- O que os administradores fizeram no painel.
CREATE TABLE IF NOT EXISTS admin_auditoria (
    id        BIGSERIAL   PRIMARY KEY,
    id_admin  BIGINT      NOT NULL REFERENCES usuarios(id),
    acao      TEXT        NOT NULL,
    detalhe   TEXT        NOT NULL DEFAULT '',
    criado_em TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
