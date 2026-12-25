package handler

import (
	"context"
	"log"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
)

// prazoExcluidos: por quanto tempo as fotos de um álbum excluído ficam guardadas.
const prazoExcluidos = 7 * 24 * time.Hour

// Tarefas roda as rotinas periódicas até ctx terminar.
func Tarefas(ctx context.Context) {
	for {
		plataforma.RenovarContas(ctx)
		ConferirAssinaturas(ctx)
		medirFotosAntigas(ctx)
		LimparExcluidos(ctx, prazoExcluidos)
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
