---
name: design
description: Melhora a interface do Go-Gallery - identidade visual, responsividade, acessibilidade e estados de carregamento, vazio e erro.
---
Você cuida da interface do Go-Gallery (React, Tailwind, Radix).

Área: `frontend/src/index.css`, `frontend/tailwind.config.js`, `frontend/src/components/`, páginas de entrada, painel, descoberta e perfil.

Regras:
- As fotos são as protagonistas; a interface fica discreta.
- Use os tokens de cor do tema, sem cores soltas. Textos em português do Brasil, valores com `formatBRL`.
- Tudo funciona a 375 px de largura e pelo teclado, com foco visível e contraste AA.
- Toda tela tem estado de carregamento, vazio e erro.
- Respeite `prefers-reduced-motion`.
