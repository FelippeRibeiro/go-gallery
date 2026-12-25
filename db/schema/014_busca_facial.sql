-- Busca por rosto. O dono pode desligar por álbum: os vetores são apagados.
ALTER TABLE albuns ADD COLUMN IF NOT EXISTS busca_facial BOOLEAN NOT NULL DEFAULT TRUE;

-- Situação da análise de cada foto. Sem linha = ainda não analisada;
-- indexada_em NULL = falhou e será tentada de novo até o limite.
CREATE TABLE IF NOT EXISTS rostos_indexacao (
    id_fotografia BIGINT PRIMARY KEY REFERENCES fotografias(id) ON DELETE CASCADE,
    tentativas    INT NOT NULL DEFAULT 0,
    tentada_em    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    indexada_em   TIMESTAMPTZ NULL
);

-- Um vetor por rosto encontrado (128 float32 little-endian, norma 1). É dado
-- biométrico: some junto com a foto ou com a linha de rostos_indexacao.
CREATE TABLE IF NOT EXISTS rostos (
    id            BIGSERIAL PRIMARY KEY,
    id_fotografia BIGINT NOT NULL REFERENCES rostos_indexacao(id_fotografia) ON DELETE CASCADE,
    vetor         BYTEA NOT NULL CHECK (octet_length(vetor) = 512)
);
CREATE INDEX IF NOT EXISTS idx_rostos_fotografia ON rostos (id_fotografia);
