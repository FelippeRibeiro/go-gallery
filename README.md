# Go-Gallery

Plataforma para fotógrafos publicarem álbuns de eventos e venderem as fotos. O cliente vê prévias com marca d'água, paga com PIX ou cartão (Mercado Pago) e baixa os originais.

## Tecnologias

- **Backend:** Go, PostgreSQL 15, [sqlc](https://sqlc.dev/) e [pgx](https://github.com/jackc/pgx)
- **Frontend:** React, TypeScript, Vite e Tailwind
- **Fotos:** MinIO (compatível com S3)

## Como executar

Você só precisa do Docker.

1. Copie `.env.example` para `.env` e defina `JWT_SECRET` com um valor longo e aleatório.
2. Para abrir tudo em uma única porta, use `APP_URL=http://localhost:8080` no `.env`.
3. Suba o projeto:
   ```bash
   docker compose up -d --build
   ```
4. Acesse http://localhost:8080. As migrações rodam ao iniciar.

O console do MinIO fica em http://localhost:9001, com o usuário e a senha do `docker-compose.yaml`. Antes de publicar, troque `DB_PASSWORD`, `S3_ACCESS_KEY` e `S3_SECRET_KEY` no `.env`: os valores padrão são públicos.

### Desenvolvimento

```bash
docker compose up -d go-gallery-db minio
go run ./cmd/migrations up
go run ./cmd/server
cd frontend && npm ci && npm run dev   # http://localhost:5173
```

`go run ./cmd/migrations reset` apaga **todas** as tabelas do banco configurado em `DB_URL`.

## Pagamentos

| Variável | Uso |
|---|---|
| `MP_ACCESS_TOKEN` | Token do Mercado Pago. Vazio desliga os pagamentos. |
| `MP_SANDBOX` | `true` com credenciais de teste. Em produção, deixe vazio. |
| `MP_WEBHOOK_SECRET` | Assinatura secreta dos webhooks. Defina em produção. |
| `API_URL` | Em produção, o endereço público com HTTPS, para receber os webhooks. |
| `MP_CLIENT_ID`, `MP_CLIENT_SECRET` | Aplicação em que os fotógrafos conectam a conta deles. |

Em `localhost` o Mercado Pago não alcança o servidor. Nesse caso, o app confere o pagamento na API quando a tela do pedido está aberta.


### Divisão das vendas

No modo SaaS, cada fotógrafo conecta a conta dele do Mercado Pago em **Plano e recebimento**. A venda cai direto nela, e a plataforma recebe a comissão no mesmo pagamento. Sem conta conectada, o álbum aparece, mas não vende.

Para ativar:

1. Crie uma aplicação no Mercado Pago, na conta que vai receber a comissão, com o modelo de marketplace.
2. Cadastre nela o endereço de redirecionamento `<API_URL>/api/mp/callback`.
3. Cadastre o webhook `<API_URL>/api/webhooks/mercadopago` com os eventos de pagamentos e de planos e assinaturas.
4. Preencha `MP_ACCESS_TOKEN`, `MP_CLIENT_ID`, `MP_CLIENT_SECRET` e `MP_WEBHOOK_SECRET` com os dados dessa aplicação.

Os tokens dos fotógrafos ficam cifrados no banco e são renovados sozinhos.

### Simulador

`cmd/mpfake` imita o Mercado Pago localmente, para aprovar, recusar e estornar sem dinheiro real:

1. No `.env`, defina `MP_API_BASE=http://host.docker.internal:8099`.
2. Rode `go run ./cmd/mpfake`.
3. Rode `docker compose up -d app` e controle os pagamentos em http://localhost:8099.

Para voltar ao Mercado Pago, deixe `MP_API_BASE` vazio e recrie o app.

## Administração

Defina `ADMIN_EMAIL` e `ADMIN_SENHA` no `.env` e reinicie o app para criar a conta. O painel fica em `/admin`:

- **Funcionamento:** SaaS com vários fotógrafos ou produto de uma pessoa só, cadastros abertos ou fechados e busca por rosto.
- **Aparência e textos:** nome, logotipo, cores, textos das páginas, rodapé, termos e privacidade.
- **Planos e taxas:** limites, comissão por venda e mensalidade do premium.
- **Usuários, pedidos e histórico:** bloquear contas, dar premium de cortesia e ver o que os administradores mudaram.

No modo de uma pessoa só, todas as vendas caem na conta do `MP_ACCESS_TOKEN`, sem comissão nem limites.

A configuração fica no banco, na tabela `configuracao`. O código está em `internal/plataforma/`; segredos ficam só no `.env`.

## Busca por rosto

O usuário logado envia uma foto em **Buscar por rosto** (`/find-me`) e vê as fotos em que aparece, só nos álbuns que ele pode abrir. Tudo roda no serviço `facial` do Docker, sem custo por uso e sem acesso à internet.

- **Modelos:** YuNet (detecção, MIT) e SFace (reconhecimento, Apache 2.0), do [OpenCV Zoo](https://github.com/opencv/opencv_zoo). Ficam dentro da imagem.
- **Análise:** as fotos novas e as antigas são analisadas em segundo plano. Se o serviço cair, a análise continua quando ele voltar.
- **Ajuste:** os limites de semelhança estão em `internal/handler/rostos.go`. Aumente `semelhancaMinima` se aparecerem fotos de outras pessoas; diminua se faltarem fotos.
- **Desligar:** por álbum, na edição (os vetores são apagados), ou no site todo, com `FACIAL_URL` vazio.
- **Privacidade:** a foto da busca não é gravada. Os vetores das fotos dos álbuns são dado biométrico, que a LGPD trata como sensível: informe os participantes e tenha o consentimento deles antes de usar em produção.

## Testes

```bash
go test ./...
```

Os testes que usam banco só rodam com `TEST_DB_URL` apontando para um banco de testes já migrado.

## Banco de dados

Migrações ficam em `db/schema/` e rodam uma vez cada, em ordem. Não edite uma migração já aplicada: crie outra. Depois de mudar `db/queries/` ou `db/schema/`, rode `sqlc generate`.

## Agentes do Claude Code

`.claude/agents/` tem cinco agentes para este projeto: `financeiro`, `funcionalidades`, `performance`, `design` e `testador`.
