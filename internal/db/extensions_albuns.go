package db

// Consultas escritas à mão (não geradas pelo sqlc) de contas, convites e álbuns.

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrConviteIndisponivel: o convite já foi usado, expirou ou foi revogado.
	ErrConviteIndisponivel = errors.New("convite indisponível")
	// ErrTokenInvalido: token de redefinição inexistente, usado ou expirado.
	ErrTokenInvalido = errors.New("token inválido ou expirado")
	// ErrAlbumComPedidos: a forma de venda não muda depois do primeiro pedido.
	ErrAlbumComPedidos = errors.New("álbum já possui pedidos")
	// ErrFotosDivergentes: a lista de fotos não corresponde às fotos do álbum.
	ErrFotosDivergentes = errors.New("lista de fotos não corresponde ao álbum")
)

// ViolouUnicidade informa se o erro é de chave única (SQLSTATE 23505).
func ViolouUnicidade(err error) bool { return codigoPg(err) == "23505" }

// ViolouReferencia informa se o erro é de chave estrangeira (SQLSTATE 23503).
func ViolouReferencia(err error) bool { return codigoPg(err) == "23503" }

func codigoPg(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// emTransacao executa fn numa transação, com rollback em caso de erro.
func emTransacao(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

const colunasUsuario = `id, nome, email, senha_hash, ativo, criado_em, tipo, foto_perfil, bio`

const colunasAlbum = `id, titulo, descricao, data_evento, criado_em, ativo, id_fotografo, lote,
	valor_album, valor_unitario_fotografia, publico, capa_url, busca_facial, privado_rosto, expira_em, aviso_expira_em, exige_convite`

type leitor interface{ Scan(dest ...any) error }

func lerUsuario(l leitor) (u Usuario, err error) {
	err = l.Scan(&u.ID, &u.Nome, &u.Email, &u.SenhaHash, &u.Ativo, &u.CriadoEm, &u.Tipo, &u.FotoPerfil, &u.Bio)
	return u, err
}

func lerAlbum(l leitor) (a Albun, err error) {
	err = l.Scan(&a.ID, &a.Titulo, &a.Descricao, &a.DataEvento, &a.CriadoEm, &a.Ativo, &a.IDFotografo, &a.Lote,
		&a.ValorAlbum, &a.ValorUnitarioFotografia, &a.Publico, &a.CapaUrl, &a.BuscaFacial, &a.PrivadoRosto, &a.ExpiraEm, &a.AvisoExpiraEm, &a.ExigeConvite)
	return a, err
}

// ─── Contas ───────────────────────────────────────────────────────────────────

// ListarUsuariosPorEmail busca contas ativas ignorando maiúsculas e espaços.
// Normalmente devolve uma; contas antigas podem diferir só pela caixa das
// letras, e nesse caso a grafia idêntica à informada vem primeiro.
func (q *Queries) ListarUsuariosPorEmail(ctx context.Context, email string) ([]Usuario, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT `+colunasUsuario+` FROM usuarios
		WHERE LOWER(BTRIM(email)) = LOWER(BTRIM($1::text)) AND ativo = TRUE
		ORDER BY (email = BTRIM($1::text)) DESC, id LIMIT 5`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var usuarios []Usuario
	for rows.Next() {
		u, err := lerUsuario(rows)
		if err != nil {
			return nil, err
		}
		usuarios = append(usuarios, u)
	}
	return usuarios, rows.Err()
}

// ExisteEmail informa se o e-mail já tem conta, inclusive desativada.
func (q *Queries) ExisteEmail(ctx context.Context, email string) (existe bool, err error) {
	err = q.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM usuarios WHERE LOWER(BTRIM(email)) = LOWER(BTRIM($1::text)))`, email).Scan(&existe)
	return existe, err
}

// AtualizarSenha troca a senha e invalida os links de redefinição pendentes.
func (q *Queries) AtualizarSenha(ctx context.Context, idUsuario int64, senhaHash string) error {
	return emTransacao(ctx, func(tx *sql.Tx) error { return atualizarSenhaTx(ctx, tx, idUsuario, senhaHash) })
}

func atualizarSenhaTx(ctx context.Context, tx *sql.Tx, idUsuario int64, senhaHash string) error {
	res, err := tx.ExecContext(ctx, `UPDATE usuarios SET senha_hash = $2 WHERE id = $1 AND ativo = TRUE`, idUsuario, senhaHash)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM tokens_redefinicao_senha WHERE id_usuario = $1`, idUsuario)
	return err
}

// CriarTokenRedefinicao grava o hash de um novo token e descarta os anteriores.
func (q *Queries) CriarTokenRedefinicao(ctx context.Context, idUsuario int64, tokenHash string, validade time.Duration) error {
	return emTransacao(ctx, func(tx *sql.Tx) error {
		// O bloqueio da conta impede que dois pedidos simultâneos deixem dois
		// tokens válidos.
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM usuarios WHERE id = $1 FOR UPDATE`, idUsuario); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tokens_redefinicao_senha WHERE id_usuario = $1`, idUsuario); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO tokens_redefinicao_senha (id_usuario, token_hash, expires_at) VALUES ($1, $2, $3)`,
			idUsuario, tokenHash, time.Now().Add(validade))
		return err
	})
}

// RedefinirSenhaComToken consome o token (uso único) e grava a nova senha na
// mesma transação.
func (q *Queries) RedefinirSenhaComToken(ctx context.Context, tokenHash, senhaHash string) (idUsuario int64, err error) {
	err = emTransacao(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			`DELETE FROM tokens_redefinicao_senha WHERE token_hash = $1 AND expires_at > NOW() RETURNING id_usuario`,
			tokenHash).Scan(&idUsuario)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTokenInvalido
		}
		if err != nil {
			return err
		}
		if err := atualizarSenhaTx(ctx, tx, idUsuario, senhaHash); errors.Is(err, sql.ErrNoRows) {
			return ErrTokenInvalido // conta desativada
		} else {
			return err
		}
	})
	return idUsuario, err
}

// ─── Convites ─────────────────────────────────────────────────────────────────

// AceitarConvite consome o convite e vincula o cliente ao álbum numa única
// transação; de duas chamadas simultâneas, só uma é aceita. Com usuario.ID == 0
// a conta é criada a partir de Nome, Email e SenhaHash.
func (q *Queries) AceitarConvite(ctx context.Context, idConvite int64, usuario Usuario) (Usuario, error) {
	err := emTransacao(ctx, func(tx *sql.Tx) error {
		var idAlbum int64
		err := tx.QueryRowContext(ctx, `UPDATE convites c SET used_at = NOW()
			FROM albuns a
			WHERE c.id = $1 AND c.used_at IS NULL AND c.expires_at > $2 AND a.id = c.id_album AND a.ativo = TRUE
			RETURNING c.id_album`, idConvite, time.Now().UTC()).Scan(&idAlbum)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConviteIndisponivel
		}
		if err != nil {
			return err
		}
		if usuario.ID == 0 {
			usuario, err = lerUsuario(tx.QueryRowContext(ctx, `INSERT INTO usuarios (nome, email, senha_hash, tipo, ativo)
				VALUES ($1, $2, $3, 'cliente', TRUE) RETURNING `+colunasUsuario, usuario.Nome, usuario.Email, usuario.SenhaHash))
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO clientes_albuns (id_cliente, id_album) VALUES ($1, $2)
			ON CONFLICT (id_cliente, id_album) DO NOTHING`, usuario.ID, idAlbum)
		return err
	})
	return usuario, err
}

// ExisteConvitePendente ignora maiúsculas e espaços do e-mail.
func (q *Queries) ExisteConvitePendente(ctx context.Context, email string, idAlbum int64) (existe bool, err error) {
	err = q.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM convites
		WHERE LOWER(BTRIM(email)) = LOWER(BTRIM($1::text)) AND id_album = $2 AND used_at IS NULL AND expires_at > $3)`,
		email, idAlbum, time.Now().UTC()).Scan(&existe)
	return existe, err
}

// RenovarConvite estende a validade de um convite ainda não utilizado e o devolve.
func (q *Queries) RenovarConvite(ctx context.Context, id, idAlbum int64, expiresAt time.Time) (c Convite, err error) {
	err = q.db.QueryRowContext(ctx, `UPDATE convites SET expires_at = $3
		WHERE id = $1 AND id_album = $2 AND used_at IS NULL
		RETURNING id, token, id_album, email, expires_at, used_at, criado_em`, id, idAlbum, expiresAt.UTC()).
		Scan(&c.ID, &c.Token, &c.IDAlbum, &c.Email, &c.ExpiresAt, &c.UsedAt, &c.CriadoEm)
	return c, err
}

// ─── Álbuns ───────────────────────────────────────────────────────────────────

// ObterAlbumPorIDIncluindoInativo busca o álbum mesmo que o dono o tenha
// excluído (ativo = FALSE). Use em pedidos e vendas já existentes: o comprador
// mantém o acesso ao que comprou.
func (q *Queries) ObterAlbumPorIDIncluindoInativo(ctx context.Context, id int64) (Albun, error) {
	return lerAlbum(q.db.QueryRowContext(ctx, `SELECT `+colunasAlbum+` FROM albuns WHERE id = $1`, id))
}

// EdicaoAlbum traz os campos a alterar; nil mantém o valor atual.
type EdicaoAlbum struct {
	Titulo                  *string
	Descricao               *string
	DataEvento              *time.Time
	Lote                    *bool
	Publico                 *bool
	ValorAlbum              *string
	ValorUnitarioFotografia *string
	BuscaFacial             *bool
	PrivadoRosto            *bool
	ExigeConvite            *bool
	// ExpiraEm: nil não altera; {Valid:false} remove a expiração; {Valid:true} define.
	ExpiraEm *sql.NullTime
}

// EditarAlbum altera um álbum ativo e mantém o preço das fotos igual ao preço
// unitário do álbum. Itens de pedidos existentes guardam o próprio valor e não
// mudam. A forma de venda (lote) não muda depois do primeiro pedido.
func (q *Queries) EditarAlbum(ctx context.Context, id int64, e EdicaoAlbum) (album Albun, err error) {
	err = emTransacao(ctx, func(tx *sql.Tx) error {
		// FOR UPDATE também segura a criação de pedidos do álbum (FK).
		atual, err := lerAlbum(tx.QueryRowContext(ctx,
			`SELECT `+colunasAlbum+` FROM albuns WHERE id = $1 AND ativo = TRUE FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if e.Lote != nil && *e.Lote != atual.Lote {
			var temPedidos bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pedidos WHERE id_album = $1)`, id).Scan(&temPedidos); err != nil {
				return err
			}
			if temPedidos {
				return ErrAlbumComPedidos
			}
			atual.Lote = *e.Lote
		}
		if e.Titulo != nil {
			atual.Titulo = *e.Titulo
		}
		if e.Descricao != nil {
			atual.Descricao = sql.NullString{String: *e.Descricao, Valid: *e.Descricao != ""}
		}
		if e.DataEvento != nil {
			atual.DataEvento = *e.DataEvento
		}
		if e.ValorAlbum != nil {
			atual.ValorAlbum = *e.ValorAlbum
		}
		if e.ValorUnitarioFotografia != nil {
			atual.ValorUnitarioFotografia = *e.ValorUnitarioFotografia
		}
		if e.BuscaFacial != nil {
			atual.BuscaFacial = *e.BuscaFacial
		}
		if e.PrivadoRosto != nil {
			// Deixar de ser por rosto mostraria as fotos a todos num álbum que está
			// no site: sem uma escolha explícita, ele sai do site.
			if atual.PrivadoRosto && !*e.PrivadoRosto {
				atual.Publico = false
			}
			atual.PrivadoRosto = *e.PrivadoRosto
		}
		if e.ExigeConvite != nil {
			atual.ExigeConvite = *e.ExigeConvite
		}
		if e.Publico != nil {
			atual.Publico = *e.Publico
		}
		// Um álbum liberado por rosto depende da busca por rosto para destravar.
		if atual.PrivadoRosto {
			atual.BuscaFacial = true
		}
		atual.ExigeConvite = atual.ExigeConvite && atual.PrivadoRosto && !atual.Publico
		if e.ExpiraEm != nil {
			atual.ExpiraEm = *e.ExpiraEm
			// Mudou a vida útil: zera o aviso para a nova data valer.
			atual.AvisoExpiraEm = sql.NullTime{}
		}
		album, err = lerAlbum(tx.QueryRowContext(ctx, `UPDATE albuns SET titulo = $2, descricao = $3, data_evento = $4,
			lote = $5, valor_album = $6, valor_unitario_fotografia = $7, busca_facial = $8, privado_rosto = $9,
			expira_em = $10, aviso_expira_em = $11, publico = $12, exige_convite = $13 WHERE id = $1 RETURNING `+colunasAlbum,
			id, atual.Titulo, atual.Descricao, atual.DataEvento, atual.Lote, atual.ValorAlbum, atual.ValorUnitarioFotografia, atual.BuscaFacial, atual.PrivadoRosto, atual.ExpiraEm, atual.AvisoExpiraEm, atual.Publico, atual.ExigeConvite))
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE fotografias SET valor_unitario = a.valor_unitario_fotografia
			FROM albuns a WHERE a.id = $1 AND id_album = a.id AND valor_unitario <> a.valor_unitario_fotografia`, id)
		return err
	})
	return album, err
}

// DesativarAlbum "exclui" o álbum sem apagar fotos nem pedidos. As fotos que
// ninguém pediu são apagadas depois de um prazo (ver plataforma.LimparExcluidos).
func (q *Queries) DesativarAlbum(ctx context.Context, id int64) error {
	_, err := q.db.ExecContext(ctx, `WITH a AS (UPDATE albuns SET ativo = FALSE WHERE id = $1 AND ativo RETURNING id)
		INSERT INTO albuns_excluidos (id_album) SELECT id FROM a ON CONFLICT DO NOTHING`, id)
	return err
}

// ReordenarFotografias grava a ordem de todas as fotos informadas ou de nenhuma.
func (q *Queries) ReordenarFotografias(ctx context.Context, idAlbum int64, ids []int64) error {
	return emTransacao(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE fotografias f SET ordem = v.ordem
			FROM UNNEST($1::bigint[]) WITH ORDINALITY AS v(id, ordem)
			WHERE f.id = v.id AND f.id_album = $2 AND f.ativo = TRUE`, ids, idAlbum)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != int64(len(ids)) {
			return ErrFotosDivergentes
		}
		return nil
	})
}
