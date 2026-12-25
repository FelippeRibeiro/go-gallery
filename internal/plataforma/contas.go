package plataforma

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/payment"
)

// Contas do Mercado Pago dos fotógrafos.

// cofre cifra os tokens gravados no banco. A chave vem de MP_TOKENS_KEY ou, sem
// ela, do JWT_SECRET: trocar a que estiver em uso obriga os fotógrafos a
// conectar a conta de novo.
func cofre() (cipher.AEAD, error) {
	segredo := os.Getenv("MP_TOKENS_KEY")
	if segredo == "" {
		segredo = os.Getenv("JWT_SECRET")
	}
	if segredo == "" {
		segredo = "dev-secret-change-in-production"
	}
	chave := sha256.Sum256([]byte("go-gallery|tokens do mercado pago|" + segredo))
	b, err := aes.NewCipher(chave[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func cifrar(s string) ([]byte, error) {
	c, err := cofre()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, c.NonceSize())
	rand.Read(nonce) //nolint:errcheck // nunca falha (Go 1.24+)
	return c.Seal(nonce, nonce, []byte(s), nil), nil
}

func decifrar(b []byte) (string, error) {
	c, err := cofre()
	if err != nil {
		return "", err
	}
	if len(b) < c.NonceSize() {
		return "", errors.New("token gravado inválido")
	}
	s, err := c.Open(nil, b[:c.NonceSize()], b[c.NonceSize():], nil)
	if err != nil {
		return "", errors.New("token não decifrado: MP_TOKENS_KEY ou JWT_SECRET mudou")
	}
	return string(s), nil
}

type ContaMP struct {
	ID       int64
	MpUserID string
	Erro     string
	CriadoEm time.Time
}

// ContaAtiva devolve a conta em que o fotógrafo recebe; nil = não conectou.
func ContaAtiva(ctx context.Context, usuarioID int64) (*ContaMP, error) {
	var c ContaMP
	err := db.GetDB().QueryRowContext(ctx, `SELECT id, mp_user_id, erro, criado_em FROM contas_mp WHERE id_usuario = $1 AND ativa`, usuarioID).
		Scan(&c.ID, &c.MpUserID, &c.Erro, &c.CriadoEm)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

// ContaPorMpUser acha uma conta pelo ID do usuário no Mercado Pago (webhook).
func ContaPorMpUser(ctx context.Context, mpUserID string) (id int64, err error) {
	err = db.GetDB().QueryRowContext(ctx, `SELECT id FROM contas_mp WHERE mp_user_id = $1 ORDER BY ativa DESC, atualizado_em DESC LIMIT 1`, mpUserID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// ErrContaMP: a conta do fotógrafo não pode ser usada até ele conectar de novo.
var ErrContaMP = errors.New("a conta do Mercado Pago do fotógrafo precisa ser conectada de novo")

// folgaRenovacao: os tokens valem 180 dias e são renovados bem antes do fim.
const folgaRenovacao = 60 * 24 * time.Hour

// TokenDaConta devolve o token e o ID do dono no Mercado Pago, renovando o token
// se já venceu.
func TokenDaConta(ctx context.Context, contaID int64) (token, mpUserID string, err error) {
	var cifrado []byte
	var expira time.Time
	err = db.GetDB().QueryRowContext(ctx, `SELECT access_token, mp_user_id, expira_em FROM contas_mp WHERE id = $1`, contaID).
		Scan(&cifrado, &mpUserID, &expira)
	if err != nil {
		return "", "", err
	}
	if time.Until(expira) < time.Hour {
		if err := renovarConta(ctx, contaID, time.Hour); err != nil {
			return "", "", err
		}
		if err = db.GetDB().QueryRowContext(ctx, `SELECT access_token FROM contas_mp WHERE id = $1`, contaID).Scan(&cifrado); err != nil {
			return "", "", err
		}
	}
	token, err = decifrar(cifrado)
	return token, mpUserID, err
}

// renovarConta troca o token se ele vence dentro de folga. A linha fica travada
// durante a chamada: o refresh token só vale uma vez.
func renovarConta(ctx context.Context, id int64, folga time.Duration) error {
	tx, err := db.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	var cifrado []byte
	var expira time.Time
	if err := tx.QueryRowContext(ctx, `SELECT refresh_token, expira_em FROM contas_mp WHERE id = $1 FOR UPDATE`, id).Scan(&cifrado, &expira); err != nil {
		return err
	}
	if time.Until(expira) >= folga {
		return nil // outra requisição renovou
	}
	refresh, err := decifrar(cifrado)
	if err == nil {
		// Sem o cancelamento da requisição: perder a resposta inutilizaria o refresh token.
		var c payment.Credenciais
		if c, err = payment.RenovarToken(context.WithoutCancel(ctx), refresh); err == nil {
			a, errA := cifrar(c.AccessToken)
			r, errR := cifrar(c.RefreshToken)
			if err := errors.Join(errA, errR); err != nil {
				return err
			}
			if _, err := tx.ExecContext(context.WithoutCancel(ctx), `UPDATE contas_mp SET access_token = $2, refresh_token = $3, expira_em = $4, erro = '', atualizado_em = NOW() WHERE id = $1`,
				id, a, r, c.ExpiraEm()); err != nil {
				return err
			}
			return tx.Commit()
		}
		if !payment.Recusado(err) {
			return err // falha temporária
		}
	}
	log.Printf("[WARN] conta do Mercado Pago %d não renovada: %v", id, err)
	if time.Until(expira) > time.Hour {
		return nil // o token atual ainda serve; tenta de novo na próxima rodada
	}
	if _, err := tx.ExecContext(ctx, `UPDATE contas_mp SET erro = 'A autorização venceu. Conecte a conta de novo.' WHERE id = $1`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return ErrContaMP
}

// RenovarContas renova os tokens que vencem nos próximos meses.
func RenovarContas(ctx context.Context) {
	rows, err := db.GetDB().QueryContext(ctx, `SELECT id FROM contas_mp WHERE ativa AND erro = '' AND expira_em < $1`, time.Now().Add(folgaRenovacao))
	if err != nil {
		log.Printf("[WARN] contas do Mercado Pago: %v", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if err := renovarConta(ctx, id, folgaRenovacao); err != nil && ctx.Err() == nil {
			log.Printf("[WARN] conta do Mercado Pago %d: %v", id, err)
		}
	}
}

// ─── Conexão ──────────────────────────────────────────────────────────────────

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func aleatorio() string {
	b := make([]byte, 32)
	rand.Read(b) //nolint:errcheck // nunca falha (Go 1.24+)
	return base64.RawURLEncoding.EncodeToString(b)
}

// IniciarConexao devolve o endereço em que o usuário autoriza a plataforma.
func IniciarConexao(ctx context.Context, usuarioID int64, redirect string) (string, error) {
	state, verifier := aleatorio(), aleatorio()
	// Uma autorização em aberto por usuário: a nova substitui a anterior.
	if _, err := db.GetDB().ExecContext(ctx, `WITH x AS (DELETE FROM mp_autorizacoes WHERE id_usuario = $2 OR expira_em < NOW())
		INSERT INTO mp_autorizacoes (state_hash, id_usuario, verifier, expira_em) VALUES ($1, $2, $3, NOW() + INTERVAL '15 minutes')`,
		hash(state), usuarioID, verifier); err != nil {
		return "", err
	}
	soma := sha256.Sum256([]byte(verifier))
	return payment.URLAutorizacao(state, redirect, base64.RawURLEncoding.EncodeToString(soma[:])), nil
}

// ErrAutorizacao: o retorno não corresponde a um pedido de conexão deste usuário.
var ErrAutorizacao = errors.New("autorização inválida ou vencida")

// ConcluirConexao confere o state, que só vale uma vez e para quem começou a
// conexão, e grava a conta como a que recebe as vendas do usuário.
func ConcluirConexao(ctx context.Context, usuarioID int64, state, codigo, redirect string) error {
	var verifier string
	err := db.GetDB().QueryRowContext(ctx, `DELETE FROM mp_autorizacoes WHERE state_hash = $1 AND id_usuario = $2 AND expira_em > NOW() RETURNING verifier`,
		hash(state), usuarioID).Scan(&verifier)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAutorizacao
	}
	if err != nil {
		return err
	}
	c, err := payment.TrocarCodigo(ctx, codigo, redirect, verifier)
	if err != nil {
		return err
	}
	a, errA := cifrar(c.AccessToken)
	r, errR := cifrar(c.RefreshToken)
	if err := errors.Join(errA, errR); err != nil {
		return err
	}
	tx, err := db.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, fmt.Sprintf("conta-mp:%d", usuarioID)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE contas_mp SET ativa = FALSE WHERE id_usuario = $1`, usuarioID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO contas_mp (id_usuario, mp_user_id, access_token, refresh_token, expira_em)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id_usuario, mp_user_id) DO UPDATE SET access_token = EXCLUDED.access_token, refresh_token = EXCLUDED.refresh_token,
			expira_em = EXCLUDED.expira_em, ativa = TRUE, erro = '', atualizado_em = NOW()`,
		usuarioID, strconv.FormatInt(c.UserID, 10), a, r, c.ExpiraEm()); err != nil {
		return err
	}
	return tx.Commit()
}

// Desconectar faz as próximas vendas deixarem de usar a conta.
func Desconectar(ctx context.Context, usuarioID int64) error {
	_, err := db.GetDB().ExecContext(ctx, `UPDATE contas_mp SET ativa = FALSE WHERE id_usuario = $1`, usuarioID)
	return err
}
