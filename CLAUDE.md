# CLAUDE.md

Guia para trabalhar neste repositório. Respostas em português.

## O que é

Go-Gallery: plataforma onde fotógrafos publicam álbuns de eventos e vendem fotos.
O cliente vê prévias com marca d'água, paga com PIX ou cartão (Mercado Pago) e
baixa os originais. Inclui busca por rosto (reconhecimento facial). Comprar
exige conta, criada num popup na hora da compra.

## Stack

- **Backend:** Go (stdlib `net/http`), PostgreSQL 15, [sqlc](https://sqlc.dev/) + `pgx`.
- **Frontend:** React + TypeScript + Vite + Tailwind (`frontend/`).
- **Fotos:** MinIO (compatível com S3).
- **Pagamentos:** Mercado Pago (PIX e cartão).
- **Reconhecimento facial:** serviço Python isolado (`facial/app.py`), sem saída
  para a internet.

## Estrutura

- `cmd/` — binários: `server` (API + SPA), `migrations` (roda schema), `mpfake`
  (Mercado Pago simulado p/ lab), `trafego` (proxy que grava tráfego no lab),
  `cleanup-s3`.
- `internal/handler/` — handlers HTTP (um arquivo por área: `album`, `auth`,
  `orders`, `pagamentos`, `upload`, `rostos`, `tarefas`, ...). Testes
  `*_test.go` moram aqui.
- `internal/db/` — código gerado pelo sqlc + extensões manuais (ver abaixo).
- `internal/middleware/` — auth/JWT, rate limit, etc.
- `internal/{email,image,payment,s3,ws,plataforma,facial}/` — serviços de apoio.
- `internal/server/server.go` — todas as rotas e o middleware de cada uma.
- `db/schema/NNN_*.sql` — migrações, numeradas e **idempotentes**
  (`ADD COLUMN IF NOT EXISTS`, etc.). Rodam na ordem ao subir o servidor.
- `db/queries/*.sql` — fonte do sqlc.

## Como rodar

Produção/tudo junto (só precisa de Docker):

```bash
docker compose up -d --build   # http://localhost:8080 ; migrações rodam no boot
```

Desenvolvimento:

```bash
docker compose up -d go-gallery-db minio
go run ./cmd/migrations up      # 'reset' APAGA todas as tabelas de DB_URL
go run ./cmd/server
cd frontend && npm ci && npm run dev   # http://localhost:5173
```

- `.env` (gitignored) traz os segredos: `JWT_SECRET`, `MP_*`, `SMTP_*`,
  `DB_PASSWORD`, `S3_*`. `.env.example` é a base. **Nunca** commitar o `.env` nem
  imprimir seus valores.
- Console do MinIO: http://localhost:9001.

## Comandos

- Build/checagem Go: `go build ./...` e `go vet ./...`.
- Testes Go: `go test ./...` (alguns precisam de banco de teste).
- Frontend typecheck: `cd frontend && npm run build` (roda `tsc && vite build`).
- **sqlc (gera `internal/db/*.sql.go`)** — não há sqlc no host; use Docker:
  ```bash
  MSYS_NO_PATHCONV=1 docker run --rm -v "$PWD:/src" -w /src sqlc/sqlc:1.31.1 generate
  ```
  Rode sempre que mexer em `db/schema/` ou `db/queries/`.

## Convenções e armadilhas

- **sqlc:** uma query com vários parâmetros gera uma struct `...Params`; uma com
  parâmetro único recebe o valor direto. Confira a assinatura gerada antes de chamar.
- **Struct `Albun` / `internal/db/extensions_albuns.go`:** o álbum tem leitura
  **manual** (`colunasAlbum` + `lerAlbum`) além do sqlc. Ao adicionar coluna em
  `albuns`, atualize `colunasAlbum`, o `Scan` de `lerAlbum` e o `EditarAlbum`
  manuais, senão a leitura quebra.
- **Rotas e auth** ficam centralizadas em `internal/server/server.go`. O gargalo de
  autorização de pedido é `pedidoDoUsuario` (orders.go).
- **Sessão:** JWT em cookie httpOnly; `RequireAuth` exige, `OptionalAuth` aceita
  visitante.
- **Privacidade do álbum:** `publico` diz só se o evento aparece no site; ele **não**
  garante que as fotos são abertas. Quem vê as fotos depende de `privado_rosto` (cada
  um vê só as suas, via `/faces/unlock`) e `exige_convite`. No servidor, use
  `exigeVinculo` e `bloqueadoPorRosto` (album.go), nunca `album.Publico` direto. Os
  cinco tipos estão em `db/schema/019_acesso_album.sql` e em `TestTiposDeAcessoDoAlbum`.
- **Colunas sem uso:** `pedidos.acesso_token` e `pedidos.codigo` sobraram da compra sem
  conta, que foi removida.
- **Tarefas de fundo** (`internal/handler/tarefas.go`): loop horário; rodam uma vez
  no boot. Expiração de álbum tem carência fixa de 15 dias.

## Laboratório de segurança

Para testes de ataque/e2e isolados, sem tocar no ambiente de dev nem enviar e-mail
real: `bash scripts/laboratorio.sh <pasta>`. Sobe uma cópia em
http://localhost:8090 (SMTP desligado, Mercado Pago simulado em :8099, banco
`gallery_lab`, MinIO próprio). Cada subida gera um `JWT_SECRET` novo. Faça testes de
segurança **apenas** contra o laboratório/localhost, com dados fictícios.

## Git

- Commits e push **só quando pedido**. Trabalhar a partir de `main`.
- Rodar `go build ./...`, `go vet ./...` e o typecheck do frontend antes de commitar.
