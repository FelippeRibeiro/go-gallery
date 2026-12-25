#!/usr/bin/env bash
# Laboratório de segurança: sobe uma cópia da aplicação isolada da sua, com banco,
# armazenamento e Mercado Pago simulado próprios, sem e-mail real.
#   bash scripts/laboratorio.sh <pasta>   # compila, inicia e fica rodando; Ctrl+C encerra
#   docker rm -f go-gallery-lab-minio     # apaga as fotos do laboratório
# Aplicação: http://localhost:8090. Simulador: http://localhost:8099.
# Tráfego gravado em <pasta>/trafego.jsonl; log da aplicação em <pasta>/app.log.
set -euo pipefail
cd "$(dirname "$0")/.."
PASTA=${1:?informe a pasta de trabalho}
mkdir -p "$PASTA/bin"
PASTA=$(cd "$PASTA" && pwd)
MINIO=$(grep -oE 'cgr.dev/chainguard/minio\S+' docker-compose.yaml | sed 's/:latest//')
SENHA_DB=${DB_PASSWORD:-go-gallery}

for c in server migrations mpfake trafego; do go build -o "$PASTA/bin/$c.exe" "./cmd/$c"; done
rm -rf "$PASTA/public" "$PASTA/db"
MSYS_NO_PATHCONV=1 docker compose cp app:/app/public "$(cygpath -w "$PASTA" 2>/dev/null || echo "$PASTA")" >/dev/null
mkdir -p "$PASTA/db" && cp -r db/schema "$PASTA/db/"
docker compose exec -T go-gallery-db psql -qU postgres -c 'CREATE DATABASE gallery_lab' 2>/dev/null || true
docker start go-gallery-lab-minio >/dev/null 2>&1 || docker run -d --name go-gallery-lab-minio -p 127.0.0.1:9100:9000 -u 0:0 \
  -e MINIO_ROOT_USER=lab -e MINIO_ROOT_PASSWORD=lab-senha-ficticia "$MINIO" server /data >/dev/null

# Roda fora do projeto: assim o .env de verdade não é lido.
cd "$PASTA"
export DB_URL="postgres://postgres:$SENHA_DB@localhost:5432/gallery_lab?sslmode=disable"
export PORT=8091 S3_ENDPOINT=http://localhost:9100 S3_PUBLIC_ENDPOINT=http://localhost:9100 S3_ACCESS_KEY=lab S3_SECRET_KEY=lab-senha-ficticia
export JWT_SECRET=$(openssl rand -hex 32) COOKIE_SECURE=false TRUST_PROXY=false FACIAL_URL= SMTP_HOST= SMTP_USER= SMTP_PASS=
export APP_URL=http://localhost:8090 API_URL=http://localhost:8090 MP_API_BASE=http://localhost:8099 MP_ACCESS_TOKEN=ficticio
export MP_SANDBOX=false MP_CLIENT_ID=lab MP_CLIENT_SECRET=ficticio MP_WEBHOOK_SECRET=$(openssl rand -hex 16)
export ADMIN_EMAIL=admin@lab.local ADMIN_SENHA=$(openssl rand -hex 12)
echo "$ADMIN_SENHA" > admin.txt
./bin/migrations.exe up
trap 'kill $(jobs -p) 2>/dev/null' EXIT
./bin/mpfake.exe -webhook http://localhost:8091/api/webhooks/mercadopago > mpfake.log 2>&1 &
./bin/server.exe > app.log 2>&1 &
./bin/trafego.exe -saida trafego.jsonl > trafego.log 2>&1 &
echo "Laboratório em http://localhost:8090. Senha de admin@lab.local em $PASTA/admin.txt"
wait
