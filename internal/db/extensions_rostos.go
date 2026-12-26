package db

import (
	"context"
	"database/sql"
	"errors"
)

// Busca por rosto: fila de análise das fotos e consulta dos vetores.

const maxTentativasRosto = 5

// fotoIndexavel exige os apelidos f (fotografias) e a (albuns).
const fotoIndexavel = `(f.ativo AND a.ativo AND a.busca_facial)`

// albumAcessivel limita aos álbuns que o usuário $1 pode abrir: públicos,
// próprios, em que colabora ou para os quais foi convidado.
const albumAcessivel = `(a.publico OR a.id_fotografo = $1
	OR EXISTS (SELECT 1 FROM clientes_albuns ca WHERE ca.id_album = a.id AND ca.id_cliente = $1)
	OR EXISTS (SELECT 1 FROM fotografos_albuns fa WHERE fa.id_album = a.id AND fa.id_fotografo = $1))`

// albumBuscavel é o alcance da busca por rosto: além dos álbuns que o usuário já
// pode abrir, inclui os álbuns liberados por rosto — neles o próprio match é a
// prova de acesso, então qualquer pessoa pode encontrar as fotos em que aparece.
// Os que também exigem convite ficam só para os convidados.
const albumBuscavel = `(` + albumAcessivel + ` OR (a.privado_rosto AND NOT a.exige_convite))`

const fotoPendente = `(i.id_fotografia IS NULL OR (i.indexada_em IS NULL AND i.tentativas < 5))`

type FotoParaIndexar struct {
	ID      int64
	UrlAlta string
}

// ListarFotosParaIndexar devolve as próximas fotos a analisar, das mais novas às
// mais antigas. Uma foto que falhou espera cada vez mais entre as tentativas.
func (q *Queries) ListarFotosParaIndexar(ctx context.Context, limite int) ([]FotoParaIndexar, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT f.id, f.url_alta FROM fotografias f
		INNER JOIN albuns a ON a.id = f.id_album
		LEFT JOIN rostos_indexacao i ON i.id_fotografia = f.id
		WHERE `+fotoIndexavel+` AND `+fotoPendente+`
		  AND (i.id_fotografia IS NULL OR i.tentada_em < NOW() - INTERVAL '5 minutes' * i.tentativas)
		ORDER BY f.id DESC LIMIT $1`, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var fotos []FotoParaIndexar
	for rows.Next() {
		var f FotoParaIndexar
		if err := rows.Scan(&f.ID, &f.UrlAlta); err != nil {
			return nil, err
		}
		fotos = append(fotos, f)
	}
	return fotos, rows.Err()
}

// GravarRostos substitui os vetores da foto. Não grava nada se, durante a
// análise, a foto foi removida ou o álbum desligou a busca.
func (q *Queries) GravarRostos(ctx context.Context, idFoto int64, vetores [][]byte) error {
	return emTransacao(ctx, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT f.id FROM fotografias f INNER JOIN albuns a ON a.id = f.id_album
			WHERE f.id = $1 AND `+fotoIndexavel+` FOR SHARE`, idFoto).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO rostos_indexacao (id_fotografia, tentativas, indexada_em) VALUES ($1, 1, NOW())
			ON CONFLICT (id_fotografia) DO UPDATE SET indexada_em = NOW(), tentada_em = NOW()`, idFoto); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM rostos WHERE id_fotografia = $1`, idFoto); err != nil {
			return err
		}
		for _, v := range vetores {
			if _, err := tx.ExecContext(ctx, `INSERT INTO rostos (id_fotografia, vetor) VALUES ($1, $2)`, idFoto, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// RegistrarFalhaRostos conta uma tentativa; definitiva encerra as tentativas.
func (q *Queries) RegistrarFalhaRostos(ctx context.Context, idFoto int64, definitiva bool) error {
	tentativas := 1
	if definitiva {
		tentativas = maxTentativasRosto
	}
	_, err := q.db.ExecContext(ctx, `INSERT INTO rostos_indexacao (id_fotografia, tentativas)
		SELECT id, $2 FROM fotografias WHERE id = $1
		ON CONFLICT (id_fotografia) DO UPDATE SET tentativas = rostos_indexacao.tentativas + $2, tentada_em = NOW()`, idFoto, tentativas)
	return err
}

// LimparRostos apaga os vetores de fotos removidas, de álbuns excluídos e de
// álbuns com a busca desligada.
func (q *Queries) LimparRostos(ctx context.Context) error {
	_, err := q.db.ExecContext(ctx, `DELETE FROM rostos_indexacao i USING fotografias f, albuns a
		WHERE f.id = i.id_fotografia AND a.id = f.id_album AND NOT `+fotoIndexavel)
	return err
}

// PercorrerRostos chama fn para cada rosto das fotos que o usuário pode ver. O
// vetor só vale durante a chamada.
func (q *Queries) PercorrerRostos(ctx context.Context, idUsuario int64, fn func(idFoto int64, vetor []byte)) error {
	rows, err := q.db.QueryContext(ctx, `SELECT r.id_fotografia, r.vetor FROM rostos r
		INNER JOIN fotografias f ON f.id = r.id_fotografia
		INNER JOIN albuns a ON a.id = f.id_album
		WHERE `+fotoIndexavel+` AND `+albumBuscavel, idUsuario)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v sql.RawBytes
		if err := rows.Scan(&id, &v); err != nil {
			return err
		}
		fn(id, v)
	}
	return rows.Err()
}

// PercorrerRostosDoAlbum chama fn para cada rosto das fotos ativas de um único
// álbum. É o que destrava um álbum liberado por rosto: compara a selfie só com os
// rostos daquele álbum. O vetor só vale durante a chamada.
func (q *Queries) PercorrerRostosDoAlbum(ctx context.Context, idAlbum int64, fn func(idFoto int64, vetor []byte)) error {
	rows, err := q.db.QueryContext(ctx, `SELECT r.id_fotografia, r.vetor FROM rostos r
		INNER JOIN fotografias f ON f.id = r.id_fotografia
		INNER JOIN albuns a ON a.id = f.id_album
		WHERE `+fotoIndexavel+` AND a.id = $1`, idAlbum)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v sql.RawBytes
		if err := rows.Scan(&id, &v); err != nil {
			return err
		}
		fn(id, v)
	}
	return rows.Err()
}

// ContarFotosSemAnalise conta as fotos visíveis ao usuário que ainda esperam análise.
func (q *Queries) ContarFotosSemAnalise(ctx context.Context, idUsuario int64) (n int64, err error) {
	err = q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fotografias f
		INNER JOIN albuns a ON a.id = f.id_album
		LEFT JOIN rostos_indexacao i ON i.id_fotografia = f.id
		WHERE `+fotoIndexavel+` AND `+fotoPendente+` AND `+albumBuscavel, idUsuario).Scan(&n)
	return n, err
}

// ListarFotosEAlbuns busca as fotos ativas pelos IDs e os álbuns delas.
func (q *Queries) ListarFotosEAlbuns(ctx context.Context, ids []int64) (map[int64]Fotografia, map[int64]Albun, error) {
	fotos, albuns := map[int64]Fotografia{}, map[int64]Albun{}
	rows, err := q.db.QueryContext(ctx, `SELECT id, url_baixa, id_album, criado_em FROM fotografias WHERE id = ANY($1) AND ativo`, ids)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Fotografia
		if err := rows.Scan(&f.ID, &f.UrlBaixa, &f.IDAlbum, &f.CriadoEm); err != nil {
			return nil, nil, err
		}
		fotos[f.ID] = f
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rowsA, err := q.db.QueryContext(ctx, `SELECT `+colunasAlbum+` FROM albuns
		WHERE ativo AND id IN (SELECT id_album FROM fotografias WHERE id = ANY($1))`, ids)
	if err != nil {
		return nil, nil, err
	}
	defer rowsA.Close()
	for rowsA.Next() {
		a, err := lerAlbum(rowsA)
		if err != nil {
			return nil, nil, err
		}
		albuns[a.ID] = a
	}
	return fotos, albuns, rowsA.Err()
}
