-- Vida útil opcional do álbum. Depois de expira_em o álbum é desativado; o
-- comprador mantém acesso por uma carência (15 dias) antes de as fotos serem
-- apagadas. aviso_expira_em marca que o aviso de expiração já foi enviado.
ALTER TABLE albuns ADD COLUMN IF NOT EXISTS expira_em TIMESTAMPTZ NULL;
ALTER TABLE albuns ADD COLUMN IF NOT EXISTS aviso_expira_em TIMESTAMPTZ NULL;
