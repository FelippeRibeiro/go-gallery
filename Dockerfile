# --- Estágio 1: build do frontend (Vite emite para ../public) ---
FROM node:24-alpine AS frontend
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# --- Estágio 2: build do backend ---
FROM golang:1.25-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
# o cache de compilação sobrevive entre builds: só recompila os pacotes alterados
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/server ./cmd/migrations

# --- Estágio 3: imagem final ---
FROM alpine:3.21
# ca-certificates: chamadas HTTPS (Mercado Pago, SMTP); tzdata: horários corretos
RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -H -u 10001 app
WORKDIR /app
# do que menos muda para o que mais muda; os arquivos ficam com dono root e o
# processo, sem privilégios, só consegue lê-los
# o runner de migrations lê db/schema relativo ao CWD
COPY db/schema ./db/schema
COPY --from=frontend /app/public ./public
COPY --from=backend /out/server /out/migrations ./
USER app
EXPOSE 8080
CMD ["/bin/sh", "-c", "./migrations up && exec ./server"]
