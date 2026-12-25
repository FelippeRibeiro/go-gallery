package plataforma

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
)

// Direitos é o que uma conta pode fazer agora.
type Direitos struct {
	Plano   Plano
	Premium bool
	// Ilimitado: administrador ou modo de uso único. Sem limites nem comissão.
	Ilimitado bool
}

// DireitosDe resolve o plano do usuário.
func DireitosDe(ctx context.Context, usuarioID int64) (Direitos, error) {
	return direitos(ctx, db.GetDB(), usuarioID)
}

func direitos(ctx context.Context, q consultor, usuarioID int64) (Direitos, error) {
	cfg := Atual(ctx)
	var tipo string
	var premium bool
	err := q.QueryRowContext(ctx, `SELECT u.tipo, COALESCE(u.premium_cortesia_ate > NOW(), FALSE)
			OR EXISTS (SELECT 1 FROM assinaturas s WHERE s.id_usuario = u.id AND s.paga_ate > NOW())
		FROM usuarios u WHERE u.id = $1`, usuarioID).Scan(&tipo, &premium)
	if err != nil {
		return Direitos{}, err
	}
	switch {
	case !cfg.SaaS() || tipo == "admin":
		return Direitos{Ilimitado: true, Premium: true}, nil
	case premium:
		return Direitos{Plano: cfg.Premium, Premium: true}, nil
	}
	return Direitos{Plano: cfg.Gratis}, nil
}

// tetoTaxa: a comissão nunca passa de metade da venda. Sem isso, uma taxa fixa
// maior que o preço de uma foto barata deixaria o fotógrafo sem nada, e o
// Mercado Pago recusaria o pagamento.
const tetoTaxa = 2

// Taxa calcula a comissão da plataforma sobre uma venda, em centavos.
func (p Plano) Taxa(total int64) int64 {
	t := p.TaxaFixa + (total*p.TaxaPercentual+5000)/10000
	return max(0, min(t, total/tetoTaxa))
}

// ErrLimite: o plano não permite a ação. O texto pode ser mostrado ao usuário.
type ErrLimite struct{ Msg string }

func (e *ErrLimite) Error() string { return e.Msg }

type Uso struct {
	Albuns int64 `json:"albuns"`
	Bytes  int64 `json:"bytes"`
}

// UsoDe soma os álbuns ativos e o espaço de todas as fotos guardadas nos álbuns
// do usuário, inclusive as de álbuns excluídos que ainda não foram apagadas.
func UsoDe(ctx context.Context, usuarioID int64) (Uso, error) { return uso(ctx, db.GetDB(), usuarioID) }

func uso(ctx context.Context, q consultor, usuarioID int64) (u Uso, err error) {
	err = q.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM albuns WHERE id_fotografo = $1 AND ativo),
			(SELECT COALESCE(SUM(f.tamanho), 0)::bigint FROM fotografias f INNER JOIN albuns a ON a.id = f.id_album WHERE a.id_fotografo = $1)`,
		usuarioID).Scan(&u.Albuns, &u.Bytes)
	return u, err
}

func conferirEspaco(d Direitos, u Uso, novos int64) error {
	limite := d.Plano.ArmazenamentoMB << 20
	if d.Ilimitado || limite == 0 || u.Bytes+novos <= limite {
		return nil
	}
	dica := "exclua fotos para liberar espaço"
	if !d.Premium {
		dica = "exclua fotos ou assine o plano premium"
	}
	return &ErrLimite{fmt.Sprintf("o armazenamento do plano do dono do álbum acabou (%s) — %s", tamanho(limite), dica)}
}

func tamanho(b int64) string {
	if b >= 1<<30 && b%(1<<30) == 0 {
		return fmt.Sprintf("%d GB", b>>30)
	}
	return fmt.Sprintf("%d MB", b>>20)
}

// ConferirEspaco recusa cedo um envio que não caberia. A garantia é a de SalvarFoto.
func ConferirEspaco(ctx context.Context, donoID, novos int64) error {
	d, err := DireitosDe(ctx, donoID)
	if err != nil {
		return err
	}
	u, err := UsoDe(ctx, donoID)
	if err != nil {
		return err
	}
	return conferirEspaco(d, u, novos)
}

// travado executa fn numa transação que serializa os envios e a criação de
// álbuns do mesmo dono: requisições simultâneas não furam o limite.
func travado(ctx context.Context, donoID int64, fn func(tx *sql.Tx, d Direitos, u Uso) error) error {
	d, err := DireitosDe(ctx, donoID)
	if err != nil {
		return err
	}
	tx, err := db.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, fmt.Sprintf("limites:%d", donoID)); err != nil {
		return err
	}
	u, err := uso(ctx, tx, donoID)
	if err != nil {
		return err
	}
	if err := fn(tx, d, u); err != nil {
		return err
	}
	return tx.Commit()
}

// CriarAlbum cria o álbum se o plano do dono permitir mais um.
func CriarAlbum(ctx context.Context, p db.CriarAlbumParams) (album db.Albun, err error) {
	err = travado(ctx, p.IDFotografo, func(tx *sql.Tx, d Direitos, u Uso) (err error) {
		if m := d.Plano.MaxAlbuns; !d.Ilimitado && m > 0 && u.Albuns >= m {
			n := "1 álbum"
			if m > 1 {
				n = fmt.Sprintf("%d álbuns", m)
			}
			if d.Premium {
				return &ErrLimite{"seu plano permite " + n}
			}
			return &ErrLimite{"o plano gratuito permite " + n + " — assine o premium para criar mais"}
		}
		album, err = db.GetQueries().WithTx(tx).CriarAlbum(ctx, p)
		return err
	})
	return album, err
}

// SalvarFoto registra a foto se ela couber no armazenamento do dono do álbum.
func SalvarFoto(ctx context.Context, donoID int64, p db.CriarFotografiaParams) (foto db.Fotografia, err error) {
	err = travado(ctx, donoID, func(tx *sql.Tx, d Direitos, u Uso) (err error) {
		if err := conferirEspaco(d, u, p.Tamanho); err != nil {
			return err
		}
		foto, err = db.GetQueries().WithTx(tx).CriarFotografia(ctx, p)
		return err
	})
	return foto, err
}

// ─── Assinaturas ──────────────────────────────────────────────────────────────

// Assinatura do plano premium.
type Assinatura struct {
	ID              int64
	IDUsuario       int64
	Referencia      string
	PreapprovalID   sql.NullString
	Link            string
	Status          string
	Valor           string
	Cobrancas       int64
	PagaAte         sql.NullTime
	AutorizadaEm    sql.NullTime
	ProximaCobranca sql.NullTime
	CriadoEm        time.Time
	ConsultadaEm    time.Time
}

const colunasAssinatura = `id, id_usuario, referencia, mp_preapproval_id, link, status, valor, cobrancas, paga_ate,
	autorizada_em, proxima_cobranca, criado_em, consultada_em`

func lerAssinatura(l interface{ Scan(...any) error }) (a Assinatura, err error) {
	err = l.Scan(&a.ID, &a.IDUsuario, &a.Referencia, &a.PreapprovalID, &a.Link, &a.Status, &a.Valor, &a.Cobrancas,
		&a.PagaAte, &a.AutorizadaEm, &a.ProximaCobranca, &a.CriadoEm, &a.ConsultadaEm)
	return a, err
}

// AssinaturaVigente devolve a assinatura que importa mostrar: a autorizada, senão
// a última ainda paga, senão a mais recente. nil = nunca assinou.
func AssinaturaVigente(ctx context.Context, usuarioID int64) (*Assinatura, error) {
	a, err := lerAssinatura(db.GetDB().QueryRowContext(ctx, `SELECT `+colunasAssinatura+` FROM assinaturas
		WHERE id_usuario = $1 AND mp_preapproval_id IS NOT NULL
		ORDER BY status = 'authorized' DESC, COALESCE(paga_ate > NOW(), FALSE) DESC, id DESC LIMIT 1`, usuarioID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

// AssinaturaPorPreapproval acha a assinatura pelo ID do Mercado Pago.
func AssinaturaPorPreapproval(ctx context.Context, id string) (Assinatura, error) {
	return lerAssinatura(db.GetDB().QueryRowContext(ctx, `SELECT `+colunasAssinatura+` FROM assinaturas WHERE mp_preapproval_id = $1`, id))
}

// AssinaturasParaConferir lista as que podem ter mudado e não são consultadas há
// um tempo, caso o webhook não tenha chegado.
func AssinaturasParaConferir(ctx context.Context, antes time.Time, limite int) ([]Assinatura, error) {
	rows, err := db.GetDB().QueryContext(ctx, `SELECT `+colunasAssinatura+` FROM assinaturas
		WHERE mp_preapproval_id IS NOT NULL AND consultada_em < $1
		  AND (status IN ('authorized', 'paused') OR (status = 'pending' AND criado_em > NOW() - INTERVAL '3 days'))
		ORDER BY consultada_em LIMIT $2`, antes, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Assinatura
	for rows.Next() {
		a, err := lerAssinatura(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func NovaAssinatura(ctx context.Context, usuarioID int64, referencia, valor string) (id int64, err error) {
	err = db.GetDB().QueryRowContext(ctx, `INSERT INTO assinaturas (id_usuario, referencia, valor) VALUES ($1, $2, $3) RETURNING id`,
		usuarioID, referencia, valor).Scan(&id)
	return id, err
}

func VincularAssinatura(ctx context.Context, id int64, preapprovalID, link string) error {
	_, err := db.GetDB().ExecContext(ctx, `UPDATE assinaturas SET mp_preapproval_id = $2, link = $3 WHERE id = $1`, id, preapprovalID, link)
	return err
}

// EstadoAssinatura é o que o Mercado Pago informou sobre a assinatura.
type EstadoAssinatura struct {
	Status          string
	Cobrancas       int64
	TotalCobrado    string
	UltimaCobranca  time.Time // zero = nada foi cobrado ainda
	ProximaCobranca time.Time
}

const (
	// carenciaInicial: a primeira cobrança pode levar algumas horas para sair.
	carenciaInicial = 2 * 24 * time.Hour
	// carenciaCobranca: o MP tenta de novo por até 10 dias uma cobrança recusada.
	carenciaCobranca = 10 * 24 * time.Hour
)

// validade decide até quando o premium vale. jaAutorizou: o usuário já teve
// outra assinatura autorizada; nesse caso não há carência antes do pagamento,
// senão cancelar e assinar de novo com um cartão sem saldo renovaria o plano.
func (e EstadoAssinatura) validade(autorizada time.Time, jaAutorizou bool) time.Time {
	if !e.UltimaCobranca.IsZero() {
		fim := e.UltimaCobranca.AddDate(0, 1, 0)
		if e.Status == "authorized" {
			fim = fim.Add(carenciaCobranca)
		}
		return fim
	}
	if e.Status == "authorized" && !jaAutorizou {
		return autorizada.Add(carenciaInicial)
	}
	return time.Time{}
}

// AtualizarAssinatura grava o estado informado pelo Mercado Pago.
func AtualizarAssinatura(ctx context.Context, id int64, e EstadoAssinatura) error {
	tx, err := db.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	var usuario int64
	var autorizada sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT id_usuario, autorizada_em FROM assinaturas WHERE id = $1 FOR UPDATE`, id).Scan(&usuario, &autorizada); err != nil {
		return err
	}
	// Trava o usuário: duas assinaturas autorizadas juntas não ganham as duas a carência.
	var jaAutorizou bool
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM usuarios WHERE id = $1 FOR UPDATE`, usuario); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM assinaturas WHERE id_usuario = $1 AND id <> $2 AND autorizada_em IS NOT NULL)`,
		usuario, id).Scan(&jaAutorizou); err != nil {
		return err
	}
	if e.Status == "authorized" && !autorizada.Valid {
		autorizada = sql.NullTime{Time: time.Now(), Valid: true}
	}
	opcional := func(t time.Time) sql.NullTime { return sql.NullTime{Time: t, Valid: !t.IsZero()} }
	if _, err := tx.ExecContext(ctx, `UPDATE assinaturas SET status = $2, cobrancas = $3, total_cobrado = $4, paga_ate = $5,
			autorizada_em = $6, proxima_cobranca = $7, consultada_em = NOW() WHERE id = $1`,
		id, e.Status, e.Cobrancas, e.TotalCobrado, opcional(e.validade(autorizada.Time, jaAutorizou)), autorizada, opcional(e.ProximaCobranca)); err != nil {
		return err
	}
	return tx.Commit()
}
