package handler

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/email"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
)

// prazoExcluidos: por quanto tempo as fotos de um álbum excluído ficam guardadas.
const prazoExcluidos = 7 * 24 * time.Hour

// carenciaExpiracao: depois que o álbum expira, o comprador ainda tem este prazo
// para baixar as fotos antes de elas serem apagadas de vez.
const carenciaExpiracao = 15 * 24 * time.Hour

// janelaAvisoExpiracao: com esta antecedência o comprador é avisado por e-mail.
const janelaAvisoExpiracao = 7 * 24 * time.Hour

// Tarefas roda as rotinas periódicas até ctx terminar.
func Tarefas(ctx context.Context) {
	for {
		plataforma.RenovarContas(ctx)
		ConferirAssinaturas(ctx)
		medirFotosAntigas(ctx)
		LimparExcluidos(ctx, prazoExcluidos)
		AvisarExpiracao(ctx)
		ExpirarAlbuns(ctx)
		PurgarExpirados(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}

type arquivosFoto struct {
	id          int64
	alta, baixa string
}

func listarArquivos(ctx context.Context, consulta string, args ...any) []arquivosFoto {
	rows, err := db.GetDB().QueryContext(ctx, consulta, args...)
	if err != nil {
		log.Printf("[WARN] tarefas: %v", err)
		return nil
	}
	defer rows.Close()
	var out []arquivosFoto
	for rows.Next() {
		var a arquivosFoto
		if rows.Scan(&a.id, &a.alta, &a.baixa) == nil {
			out = append(out, a)
		}
	}
	return out
}

// medirFotosAntigas preenche o tamanho das fotos enviadas antes de existir limite
// de armazenamento.
func medirFotosAntigas(ctx context.Context) {
	for _, f := range listarArquivos(ctx, `SELECT id, url_alta, url_baixa FROM fotografias WHERE tamanho = 0 LIMIT 5000`) {
		a, errA := s3client.Tamanho(ctx, s3client.KeyFromURL(f.alta))
		b, errB := s3client.Tamanho(ctx, s3client.KeyFromURL(f.baixa))
		if ctx.Err() != nil {
			return
		}
		if errA != nil || errB != nil {
			continue
		}
		if _, err := db.GetDB().ExecContext(ctx, `UPDATE fotografias SET tamanho = $2 WHERE id = $1`, f.id, max(1, a+b)); err != nil {
			log.Printf("[WARN] tamanho da foto %d: %v", f.id, err)
		}
	}
}

// LimparExcluidos apaga as fotos de álbuns excluídos há mais que prazo. As que
// estão em algum pedido ficam: quem comprou continua com os downloads.
func LimparExcluidos(ctx context.Context, prazo time.Duration) {
	fotos := listarArquivos(ctx, `SELECT f.id, f.url_alta, f.url_baixa FROM fotografias f
		INNER JOIN albuns a ON a.id = f.id_album AND NOT a.ativo
		INNER JOIN albuns_excluidos x ON x.id_album = a.id AND x.excluido_em < $1
		WHERE NOT EXISTS (SELECT 1 FROM pedidos_fotos pf WHERE pf.id_fotografia = f.id) LIMIT 5000`, time.Now().Add(-prazo))
	for _, f := range fotos {
		if err := db.GetQueries().DeletarFotografia(ctx, f.id); err != nil {
			if ctx.Err() != nil {
				return
			}
			if !db.ViolouReferencia(err) {
				log.Printf("[WARN] foto %d de álbum excluído: %v", f.id, err)
			}
			continue
		}
		apagarObjetos(ctx, s3client.KeyFromURL(f.alta), s3client.KeyFromURL(f.baixa))
	}
	if len(fotos) > 0 {
		log.Printf("[INFO] %d fotos de álbuns excluídos apagadas", len(fotos))
	}
}

// ─── Expiração de álbum ─────────────────────────────────────────────────────────

// AvisarExpiracao avisa, uma vez por álbum, os compradores de álbuns que vão
// expirar em breve, para que baixem as fotos antes.
func AvisarExpiracao(ctx context.Context) {
	if !email.Configurado() {
		return // sem SMTP não marca nada: avisa quando o e-mail estiver ativo
	}
	rows, err := db.GetDB().QueryContext(ctx, `SELECT a.id, a.titulo, a.expira_em, p.id, u.email,
			(u.senha_hash IS NULL) AS sombra, p.acesso_token
		FROM albuns a
		INNER JOIN pedidos p ON p.id_album = a.id AND p.status = 'pago'
		INNER JOIN usuarios u ON u.id = p.id_cliente
		WHERE a.ativo AND a.aviso_expira_em IS NULL AND a.expira_em IS NOT NULL
			AND a.expira_em <= $1 AND a.expira_em > NOW()`, time.Now().Add(janelaAvisoExpiracao))
	if err != nil {
		log.Printf("[WARN] avisar expiração: %v", err)
		return
	}
	type aviso struct{ email, titulo, prazo, link string }
	var avisos []aviso
	marcar := map[int64]bool{}
	for rows.Next() {
		var albumID, pedidoID int64
		var titulo, mail string
		var expira time.Time
		var sombra bool
		var token sql.NullString
		if rows.Scan(&albumID, &titulo, &expira, &pedidoID, &mail, &sombra, &token) != nil {
			continue
		}
		link := fmt.Sprintf("%s/orders/%d", appBaseURL(), pedidoID)
		if sombra && token.Valid {
			link = email.LinkAcessoPedido(token.String)
		}
		avisos = append(avisos, aviso{mail, titulo, expira.Format("02/01/2006"), link})
		marcar[albumID] = true
	}
	rows.Close()
	for _, a := range avisos {
		if ctx.Err() != nil {
			return
		}
		if err := email.EnviarAvisoExpiracao(a.email, a.titulo, a.prazo, a.link); err != nil {
			log.Printf("[WARN] e-mail de expiração para %s: %v", a.email, err)
		}
	}
	for id := range marcar {
		if _, err := db.GetDB().ExecContext(ctx, `UPDATE albuns SET aviso_expira_em = NOW() WHERE id = $1`, id); err != nil {
			log.Printf("[WARN] marcar aviso do álbum %d: %v", id, err)
		}
	}
	if len(avisos) > 0 {
		log.Printf("[INFO] %d avisos de expiração enviados", len(avisos))
	}
}

// ExpirarAlbuns desativa (soft delete) os álbuns cuja data de expiração passou. O
// comprador ainda acessa os pedidos durante a carência (ver PurgarExpirados).
func ExpirarAlbuns(ctx context.Context) {
	rows, err := db.GetDB().QueryContext(ctx, `SELECT id FROM albuns
		WHERE ativo AND expira_em IS NOT NULL AND expira_em < NOW()`)
	if err != nil {
		log.Printf("[WARN] expirar álbuns: %v", err)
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
	q := db.GetQueries()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := q.DesativarAlbum(ctx, id); err != nil {
			log.Printf("[WARN] expirar álbum %d: %v", id, err)
		}
	}
	if len(ids) > 0 {
		log.Printf("[INFO] %d álbuns expirados e desativados", len(ids))
	}
}

// PurgarExpirados apaga as fotos de álbuns expirados há mais que a carência,
// inclusive as compradas (o comprador foi avisado). Remove os objetos do S3 e,
// quando não há pedido ligado à foto, também o registro. Encerra a expiração do
// álbum ao fim para não repetir o trabalho.
func PurgarExpirados(ctx context.Context) {
	limite := time.Now().Add(-carenciaExpiracao)
	fotos := listarArquivos(ctx, `SELECT f.id, f.url_alta, f.url_baixa FROM fotografias f
		INNER JOIN albuns a ON a.id = f.id_album AND NOT a.ativo
		WHERE a.expira_em IS NOT NULL AND a.expira_em < $1 LIMIT 5000`, limite)
	for _, f := range fotos {
		if ctx.Err() != nil {
			return
		}
		apagarObjetos(ctx, s3client.KeyFromURL(f.alta), s3client.KeyFromURL(f.baixa))
		if err := db.GetQueries().DeletarFotografia(ctx, f.id); err != nil && !db.ViolouReferencia(err) {
			log.Printf("[WARN] foto %d de álbum expirado: %v", f.id, err)
		}
	}
	// Lote completo: encerra a expiração dos álbuns purgados para não repetir.
	if len(fotos) < 5000 {
		if _, err := db.GetDB().ExecContext(ctx, `UPDATE albuns SET expira_em = NULL
			WHERE NOT ativo AND expira_em IS NOT NULL AND expira_em < $1`, limite); err != nil {
			log.Printf("[WARN] encerrar expiração: %v", err)
		}
	}
	if len(fotos) > 0 {
		log.Printf("[INFO] %d fotos de álbuns expirados apagadas", len(fotos))
	}
}
