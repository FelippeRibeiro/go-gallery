package middleware

import (
	"net/http"
	"strings"
)

// Cabecalhos define os cabeçalhos de segurança e o cache padrão da API.
// origemImagens é a origem pública do S3, de onde vêm previews, capas e avatares.
func Cabecalhos(origemImagens string, next http.Handler) http.Handler {
	csp := strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com", // inline do React/Radix/sonner; Google Fonts
		"img-src 'self' data: blob: " + origemImagens,                   // data: QR Code do Pix; blob: prévia de upload
		"font-src 'self' data: https://fonts.gstatic.com",               // fontes do Google Fonts
		"connect-src 'self' ws: wss: " + origemImagens,
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", csp)
		// Respostas da API dependem do cookie: nunca devem ficar em cache,
		// nem no navegador nem em proxies. Um handler pode sobrescrever.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}
