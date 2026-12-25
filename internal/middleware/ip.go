package middleware

import (
	"net"
	"net/http"
	"os"
	"strings"
)

// IP devolve o endereço do cliente. Atrás de um proxy reverso todos chegam com o
// IP dele: TRUST_PROXY=true usa o último IP do X-Forwarded-For, que é o único
// acrescentado pelo próprio proxy (os demais são forjáveis).
func IP(r *http.Request) string {
	if os.Getenv("TRUST_PROXY") == "true" {
		partes := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if ip := net.ParseIP(strings.TrimSpace(partes[len(partes)-1])); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
