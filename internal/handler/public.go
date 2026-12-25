package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
)

type fotoPublicaDTO struct {
	ID       int64     `json:"id"`
	UrlBaixa string    `json:"url_baixa"`
	CriadoEm time.Time `json:"criado_em"`
}

func fotoParaPublico(f db.Fotografia) fotoPublicaDTO {
	return fotoPublicaDTO{ID: f.ID, UrlBaixa: s3client.PublicURL(f.UrlBaixa), CriadoEm: f.CriadoEm}
}

func fotosParaPublico(fotos []db.Fotografia) []fotoPublicaDTO {
	out := make([]fotoPublicaDTO, len(fotos))
	for i, f := range fotos {
		out[i] = fotoParaPublico(f)
	}
	return out
}

// GET /api/public/albums
func ListPublicAlbums(w http.ResponseWriter, r *http.Request) {
	albums, err := db.GetQueries().ListarAlbunsPublicos(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar álbuns públicos")
		return
	}
	if albums == nil {
		albums = []db.Albun{}
	}
	writeJSON(w, http.StatusOK, comURLAlbuns(albums))
}

// GET /api/public/albums/{id}
func GetPublicAlbum(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}

	queries := db.GetQueries()

	// Só retorna se o álbum for público
	album, err := queries.ObterAlbumPublico(r.Context(), albumID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "álbum não encontrado ou não é público")
			return
		}
		writeError(w, http.StatusInternalServerError, "erro ao buscar álbum")
		return
	}

	// Álbum liberado por rosto: só devolve a capa/metadados e o portão. As fotos
	// saem apenas no unlock, para quem o rosto reconhece.
	if album.PrivadoRosto {
		writeJSON(w, http.StatusOK, map[string]any{
			"album":            comURLAlbum(album),
			"fotos":            []fotoPublicaDTO{},
			"papel":            "visitante",
			"bloqueado_rosto":  true,
			"venda_disponivel": vendaDisponivel(r.Context(), &album),
		})
		return
	}

	fotos, err := queries.ListarFotografiasPorAlbum(r.Context(), albumID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar fotos")
		return
	}

	// Apenas previews públicos — sem url_alta (original privada)
	writeJSON(w, http.StatusOK, map[string]any{
		"album":            comURLAlbum(album),
		"fotos":            fotosParaPublico(fotos),
		"papel":            "visitante",
		"venda_disponivel": vendaDisponivel(r.Context(), &album),
	})
}

// GET /api/public/photographers
func ListPublicPhotographers(w http.ResponseWriter, r *http.Request) {
	fotografos, err := db.GetQueries().ListarFotografosComAlbumPublico(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar fotógrafos")
		return
	}
	if fotografos == nil {
		fotografos = []db.FotografoPublico{}
	}
	for i := range fotografos {
		if fotografos[i].FotoPerfil.Valid {
			fotografos[i].FotoPerfil.String = s3client.PublicURL(fotografos[i].FotoPerfil.String)
		}
	}
	writeJSON(w, http.StatusOK, fotografos)
}

// GET /api/public/photographers/{id}
func GetPublicPhotographer(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	fotografoID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}

	queries := db.GetQueries()
	fotografo, err := queries.ObterFotografoPorID(r.Context(), fotografoID)
	if err != nil {
		writeError(w, http.StatusNotFound, "fotógrafo não encontrado")
		return
	}

	albums, err := queries.ListarAlbunsPublicosPorFotografo(r.Context(), fotografoID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar álbuns")
		return
	}
	if albums == nil {
		albums = []db.Albun{}
	}

	fotoPerfil := fotografo.FotoPerfil
	if fotoPerfil.Valid {
		fotoPerfil.String = s3client.PublicURL(fotoPerfil.String)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"fotografo": map[string]any{
			"id":          fotografo.ID,
			"nome":        fotografo.Nome,
			"foto_perfil": fotoPerfil,
			"bio":         fotografo.Bio,
		},
		"albums": comURLAlbuns(albums),
	})
}
