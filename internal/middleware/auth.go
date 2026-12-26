package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const (
	UserIDKey      contextKey = "userID"
	UserTipoKey    contextKey = "userTipo"
	PedidoScopeKey contextKey = "pedidoScope"
)

// TokenCookieName é o nome do cookie httpOnly que guarda o JWT.
const TokenCookieName = "token"

const tokenTTL = 24 * time.Hour

// cookieSecure indica se o cookie deve ter o atributo Secure (HTTPS).
// Controlado por COOKIE_SECURE=true em produção.
func cookieSecure() bool {
	v := strings.ToLower(os.Getenv("COOKIE_SECURE"))
	return v == "true" || v == "1"
}

// SetTokenCookie grava o JWT num cookie httpOnly. O token nunca é exposto ao JS.
func SetTokenCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     TokenCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(tokenTTL.Seconds()),
	})
}

// ClearTokenCookie remove o cookie de autenticação (logout).
func ClearTokenCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     TokenCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// tokenFromRequest extrai o JWT do cookie httpOnly ou, como fallback, do header
// Authorization: Bearer (útil para clientes de API/testes).
func tokenFromRequest(r *http.Request) string {
	if c, err := r.Cookie(TokenCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}
	return ""
}

type Claims struct {
	UserID int64  `json:"user_id"`
	Tipo   string `json:"tipo"`
	Senha  string `json:"sv"`            // marca da senha vigente no login (ver marcaSenha)
	Pedido int64  `json:"ped,omitempty"` // >0: sessão limitada a este pedido (compra sem conta)
	jwt.RegisteredClaims
}

func jwtSecret() []byte {
	s := os.Getenv("JWT_SECRET")
	if s == "" {
		return []byte("dev-secret-change-in-production")
	}
	return []byte(s)
}

// marcaSenha identifica a senha vigente sem expor o hash. Trocar a senha muda a
// marca e encerra todas as sessões abertas antes da troca.
func marcaSenha(u db.Usuario) string {
	mac := hmac.New(sha256.New, jwtSecret())
	mac.Write([]byte("sessao|" + u.SenhaHash.String))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// ErrSessaoInvalida indica token inválido, conta desativada ou senha trocada.
var ErrSessaoInvalida = errors.New("sessão inválida")

// ValidarSessao confere o token e a conta no banco. Um erro diferente de
// ErrSessaoInvalida é falha do servidor e não deve encerrar a sessão.
func ValidarSessao(ctx context.Context, tokenStr string) (db.Usuario, int64, error) {
	claims, err := ParseToken(tokenStr)
	if err != nil {
		return db.Usuario{}, 0, ErrSessaoInvalida
	}
	u, err := db.GetQueries().ObterUsuarioPorID(ctx, claims.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Usuario{}, 0, ErrSessaoInvalida
	}
	if err != nil {
		return db.Usuario{}, 0, err
	}
	if !hmac.Equal([]byte(claims.Senha), []byte(marcaSenha(u))) {
		return db.Usuario{}, 0, ErrSessaoInvalida
	}
	return u, claims.Pedido, nil
}

func GenerateToken(u db.Usuario) (string, error) { return gerarToken(u, 0) }

// GenerateTokenPedido emite uma sessão limitada a um único pedido (compra sem
// conta, link mágico, consulta): não dá acesso aos outros pedidos da conta.
func GenerateTokenPedido(u db.Usuario, pedidoID int64) (string, error) {
	return gerarToken(u, pedidoID)
}

func gerarToken(u db.Usuario, pedidoID int64) (string, error) {
	claims := Claims{
		UserID: u.ID,
		Tipo:   u.Tipo,
		Senha:  marcaSenha(u),
		Pedido: pedidoID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(tokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(jwtSecret())
}

func ParseToken(tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return jwtSecret(), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, jwt.ErrTokenInvalidClaims
	}
	return claims, nil
}

// tokenRostoTTL limita a janela entre destravar um álbum por rosto e comprar.
const tokenRostoTTL = 30 * time.Minute

// RostoClaims prova que um rosto foi reconhecido em um álbum liberado por rosto.
// Lista as fotos em que a pessoa apareceu, para a compra se restringir a elas.
type RostoClaims struct {
	Album int64   `json:"alb"`
	Fotos []int64 `json:"fts"`
	jwt.RegisteredClaims
}

// GerarTokenRosto assina a prova de reconhecimento devolvida pelo unlock.
func GerarTokenRosto(albumID int64, fotoIDs []int64) (string, error) {
	claims := RostoClaims{
		Album: albumID,
		Fotos: fotoIDs,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(tokenRostoTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(jwtSecret())
}

// ValidarTokenRosto confere a assinatura e devolve o álbum e as fotos liberadas.
func ValidarTokenRosto(tokenStr string) (albumID int64, fotoIDs []int64, err error) {
	token, err := jwt.ParseWithClaims(tokenStr, &RostoClaims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return jwtSecret(), nil
	})
	if err != nil {
		return 0, nil, err
	}
	claims, ok := token.Claims.(*RostoClaims)
	if !ok || !token.Valid {
		return 0, nil, jwt.ErrTokenInvalidClaims
	}
	return claims.Album, claims.Fotos, nil
}

// UserID devolve o id do usuário autenticado no contexto. O segundo valor é
// falso quando não há sessão (visitante), caso em que o id vale 0.
func UserID(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(UserIDKey).(int64)
	return id, ok
}

// PedidoScope devolve o pedido ao qual a sessão está limitada (compra sem conta,
// link mágico ou consulta). ok é falso numa sessão plena (conta com senha).
func PedidoScope(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(PedidoScopeKey).(int64)
	return id, ok && id != 0
}

// OptionalAuth coloca o usuário no contexto quando há uma sessão válida, mas
// deixa a requisição seguir mesmo sem sessão (acesso de visitante). Uma sessão
// inválida é tratada como ausência de sessão, não como erro.
func OptionalAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if tokenStr := tokenFromRequest(r); tokenStr != "" {
			if u, scope, err := ValidarSessao(r.Context(), tokenStr); err == nil {
				ctx := context.WithValue(r.Context(), UserIDKey, u.ID)
				ctx = context.WithValue(ctx, UserTipoKey, u.Tipo)
				if scope != 0 {
					ctx = context.WithValue(ctx, PedidoScopeKey, scope)
				}
				r = r.WithContext(ctx)
			}
		}
		next(w, r)
	}
}

// RequireAuth exige uma sessão PLENA (conta com senha). Sessões limitadas a um
// pedido (compra sem conta, link mágico, consulta) são recusadas: elas só valem
// nas rotas de pedido, via AuthPedido.
func RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokenStr := tokenFromRequest(r)
		if tokenStr == "" {
			http.Error(w, `{"error":"não autorizado"}`, http.StatusUnauthorized)
			return
		}
		u, scope, err := ValidarSessao(r.Context(), tokenStr)
		if errors.Is(err, ErrSessaoInvalida) {
			http.Error(w, `{"error":"sessão inválida ou expirada"}`, http.StatusUnauthorized)
			return
		}
		if err != nil {
			http.Error(w, `{"error":"serviço indisponível"}`, http.StatusServiceUnavailable)
			return
		}
		if scope != 0 {
			http.Error(w, `{"error":"faça login para acessar esta área"}`, http.StatusForbidden)
			return
		}

		ctx := context.WithValue(r.Context(), UserIDKey, u.ID)
		ctx = context.WithValue(ctx, UserTipoKey, u.Tipo)
		next(w, r.WithContext(ctx))
	}
}

// AuthPedido aceita sessão plena OU sessão limitada a um pedido. Usada só nas
// rotas de pedido e em /api/me; a limitação é imposta em pedidoDoUsuario e
// ListMyOrders (que respeitam PedidoScope).
func AuthPedido(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokenStr := tokenFromRequest(r)
		if tokenStr == "" {
			http.Error(w, `{"error":"não autorizado"}`, http.StatusUnauthorized)
			return
		}
		u, scope, err := ValidarSessao(r.Context(), tokenStr)
		if errors.Is(err, ErrSessaoInvalida) {
			http.Error(w, `{"error":"sessão inválida ou expirada"}`, http.StatusUnauthorized)
			return
		}
		if err != nil {
			http.Error(w, `{"error":"serviço indisponível"}`, http.StatusServiceUnavailable)
			return
		}

		ctx := context.WithValue(r.Context(), UserIDKey, u.ID)
		ctx = context.WithValue(ctx, UserTipoKey, u.Tipo)
		if scope != 0 {
			ctx = context.WithValue(ctx, PedidoScopeKey, scope)
		}
		next(w, r.WithContext(ctx))
	}
}
