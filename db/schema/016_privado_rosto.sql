-- Álbum liberado só por reconhecimento facial: as fotos só aparecem para quem
-- o próprio rosto reconhece nelas. Fora isso o álbum não é listado nem navegável
-- (fica sempre privado; a busca por rosto precisa estar ligada para destravar).
ALTER TABLE albuns ADD COLUMN IF NOT EXISTS privado_rosto BOOLEAN NOT NULL DEFAULT FALSE;
