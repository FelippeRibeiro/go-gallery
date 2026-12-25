// Comando mpfake: SIMULADOR do Mercado Pago para desenvolvimento local. Não use
// em produção. Rode na raiz do projeto com `go run ./cmd/mpfake` e aponte a
// aplicação para ele com MP_API_BASE (veja .env.example).
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/payment/mpfake"
	"github.com/joho/godotenv"
)

func env(nome, padrao string) string {
	if v := os.Getenv(nome); v != "" {
		return v
	}
	return padrao
}

func main() {
	_ = godotenv.Load() // para usar o mesmo MP_WEBHOOK_SECRET da aplicação

	addr := flag.String("addr", env("MPFAKE_ADDR", "127.0.0.1:8099"), "endereço de escuta (MPFAKE_ADDR)")
	publica := flag.String("url", env("MPFAKE_URL", "http://localhost:8099"), "endereço aberto pelo navegador (MPFAKE_URL)")
	webhook := flag.String("webhook", env("MPFAKE_WEBHOOK_URL", "http://localhost:8080/api/webhooks/mercadopago"),
		"webhook da aplicação; \"off\" desativa (MPFAKE_WEBHOOK_URL)")
	flag.Parse()

	if *webhook == "off" {
		*webhook = ""
	} else if u, err := url.Parse(*webhook); err != nil || u.Host == "" || u.RawQuery != "" {
		log.Fatalf("webhook inválido: %q", *webhook)
	}
	if host, _, err := net.SplitHostPort(*addr); err != nil {
		log.Fatalf("endereço inválido: %v", err)
	} else if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		log.Printf("[WARN] o simulador ficará acessível pela rede em %s", *addr)
	}

	secret := os.Getenv("MP_WEBHOOK_SECRET")
	srv := &http.Server{
		Addr:              *addr,
		Handler:           mpfake.Novo(mpfake.Config{PublicURL: *publica, WebhookURL: *webhook, WebhookSecret: secret}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("SIMULADOR do Mercado Pago em %s (webhook: %q, assinado: %v)", *publica, *webhook, secret != "")
	log.Fatal(srv.ListenAndServe())
}
