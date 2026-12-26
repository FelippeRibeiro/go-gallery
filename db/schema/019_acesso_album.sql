-- Tipos de acesso do álbum. publico passa a dizer só se o evento aparece no site;
-- quem vê as fotos depende de privado_rosto e exige_convite:
--   publico, sem rosto                 todos veem todas as fotos
--   publico, privado_rosto             evento no site, cada um vê só as suas
--   oculto,  sem rosto                 só convidados, que veem todas
--   oculto,  privado_rosto             quem tem o link, cada um vê só as suas
--   oculto,  privado_rosto + convite   só convidados, cada um vê só as suas
ALTER TABLE albuns ADD COLUMN IF NOT EXISTS exige_convite BOOLEAN NOT NULL DEFAULT FALSE;

-- Até aqui, álbum por rosto nunca era listado. Continua fora do site até o
-- fotógrafo escolher mostrar.
UPDATE albuns SET publico = FALSE WHERE privado_rosto AND publico;
