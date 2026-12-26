package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/config"
	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/facial"
	"github.com/FelippeRibeiro/go-gallery/internal/handler"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
	"github.com/FelippeRibeiro/go-gallery/internal/server"
	"github.com/joho/godotenv"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("[INFO] Arquivo .env não encontrado, usando variáveis do ambiente do sistema")
	}

	// Sem JWT_SECRET o middleware cai num segredo de desenvolvimento conhecido,
	// que permitiria forjar tokens. Aceitável só em dev — em produção
	// (COOKIE_SECURE=true) é erro fatal.
	// Em produção (COOKIE_SECURE=true), recusa subir com segredos de exemplo do
	// repositório ou sem a assinatura do webhook — são falhas de segurança.
	if probs := config.ProblemasDeProducao(os.Getenv); len(probs) > 0 {
		log.Fatal("configuração de produção insegura:\n  - " + strings.Join(probs, "\n  - "))
	}
	for _, aviso := range config.AvisosDeProducao(os.Getenv) {
		log.Println("[WARN] " + aviso)
	}
	if os.Getenv("JWT_SECRET") == "" {
		log.Println("[WARN] JWT_SECRET não definido — usando segredo de desenvolvimento INSEGURO")
	}

	if payment.Configured() && strings.HasPrefix(os.Getenv("API_URL"), "https://") {
		if os.Getenv("MP_WEBHOOK_SECRET") == "" {
			log.Println("[WARN] MP_WEBHOOK_SECRET vazio: os webhooks do Mercado Pago não têm a assinatura conferida")
		}
		if payment.IsTest() {
			log.Println("[WARN] pagamentos em modo de TESTE (MP_SANDBOX): nenhuma cobrança é real")
		}
	}

	ctx := context.Background()

	if err := db.Init(); err != nil {
		log.Fatalf("Erro ao conectar ao banco: %v", err)
	}

	if err := handler.GarantirAdmin(ctx); err != nil {
		log.Printf("[WARN] conta de administrador não criada: %v", err)
	}

	s3client.ObterS3Client()
	// O storage pode ainda estar subindo (docker compose): tenta por ~30s.
	var errBucket error
	for tentativa := 1; tentativa <= 15; tentativa++ {
		if errBucket = s3client.EnsureBucket(ctx); errBucket == nil {
			break
		}
		log.Printf("[INFO] aguardando storage S3 (tentativa %d): %v", tentativa, errBucket)
		time.Sleep(2 * time.Second)
	}
	if errBucket != nil {
		log.Fatalf("Erro ao garantir bucket S3: %v", errBucket)
	}
	protegerCapasAntigas(ctx)
	if err := s3client.EnsurePublicReadPolicy(ctx); err != nil {
		log.Fatalf("Erro ao garantir política de leitura pública: %v", err)
	}

	porta := os.Getenv("PORT")
	if porta == "" {
		porta = "8080"
	}

	// ReadHeaderTimeout protege contra slowloris; IdleTimeout recicla conexões
	// keep-alive ociosas. Sem ReadTimeout/WriteTimeout globais de propósito:
	// matariam uploads lentos e as conexões WebSocket.
	srv := &http.Server{
		Addr:              ":" + porta,
		Handler:           server.New(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Encerramento gracioso: no SIGTERM (docker stop) ou Ctrl+C, para de aceitar
	// conexões e espera as requisições em andamento. O limite fica abaixo dos 10s
	// que o Docker aguarda antes do SIGKILL.
	sinal, parar := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer parar()

	go facial.Indexar(sinal)
	go handler.Tarefas(sinal)

	erroServidor := make(chan error, 1)
	go func() { erroServidor <- srv.ListenAndServe() }()
	log.Printf("Servidor iniciado em http://localhost:%s", porta)

	select {
	case err := <-erroServidor:
		log.Fatalf("Erro ao iniciar servidor: %v", err)
	case <-sinal.Done():
	}

	log.Println("Encerrando servidor...")
	parar() // um segundo Ctrl+C encerra na hora
	limite, cancelar := context.WithTimeout(ctx, 8*time.Second)
	defer cancelar()
	if err := srv.Shutdown(limite); err != nil {
		log.Printf("[WARN] requisições interrompidas no encerramento: %v", err)
	}
	if err := db.GetDB().Close(); err != nil {
		log.Printf("[WARN] erro ao fechar o banco: %v", err)
	}
}

// protegerCapasAntigas copia as capas do formato antigo (cover.jpg, adivinhável)
// para keys aleatórias. A política do bucket deixa de expor as antigas. É
// idempotente: uma capa que falhar é tentada de novo no próximo início.
func protegerCapasAntigas(ctx context.Context) {
	rows, err := db.GetDB().QueryContext(ctx, `SELECT id, capa_url FROM albuns WHERE capa_url LIKE '%/cover.jpg'`)
	if err != nil {
		log.Printf("[WARN] capas antigas: %v", err)
		return
	}
	capas := map[int64]string{}
	for rows.Next() {
		var id int64
		var url string
		if err := rows.Scan(&id, &url); err == nil {
			capas[id] = url
		}
	}
	rows.Close()
	for id, url := range capas {
		nova := s3client.NovaCapaKey(id)
		if err := s3client.CopiarPublico(ctx, s3client.KeyFromURL(url), nova); err != nil {
			log.Printf("[WARN] capa do álbum %d não migrada: %v", id, err)
			continue
		}
		if _, err := db.GetDB().ExecContext(ctx, `UPDATE albuns SET capa_url = $2 WHERE id = $1 AND capa_url = $3`, id, nova, url); err != nil {
			log.Printf("[WARN] capa do álbum %d não migrada: %v", id, err)
		}
	}
}
