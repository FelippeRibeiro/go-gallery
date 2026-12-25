package handler

import (
	"fmt"
	"net/http"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	imgutil "github.com/FelippeRibeiro/go-gallery/internal/image"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
)

// GET /api/profile
func GetProfile(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	u, err := db.GetQueries().ObterUsuarioPorID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusNotFound, "usuário não encontrado")
		return
	}

	fotoPerfil := u.FotoPerfil
	if fotoPerfil.Valid {
		fotoPerfil.String = s3client.PublicURL(fotoPerfil.String)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":          u.ID,
		"nome":        u.Nome,
		"email":       u.Email,
		"tipo":        u.Tipo,
		"foto_perfil": fotoPerfil,
		"bio":         u.Bio,
	})
}

// PATCH /api/profile
func UpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	var body struct {
		Bio *string `json:"bio"`
	}
	if !lerJSON(w, r, &body) {
		return
	}
	if body.Bio == nil {
		writeError(w, http.StatusBadRequest, "informe a bio")
		return
	}
	bio, err := validarTexto("bio", *body.Bio, maxBioLen, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := db.GetQueries().AtualizarBioFotografo(r.Context(), userID, bio); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao atualizar perfil")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// POST /api/profile/photo
func UploadProfilePhoto(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	// Mesmo pipeline dos demais uploads: limite de 10 MB + allowlist de tipos.
	data, _, _, err := readImageForm(w, r)
	if err != nil {
		return
	}

	img, ok := decodificarImagem(w, data)
	if !ok {
		return
	}

	avatarData, err := imgutil.GenerateAvatar(img)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao processar imagem")
		return
	}

	key := fmt.Sprintf("profiles/%d/avatar.jpg", userID)
	if err := s3client.UploadPublic(r.Context(), key, avatarData, "image/jpeg"); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao salvar imagem")
		return
	}

	// Grava apenas a key; a URL é montada na leitura.
	if err := db.GetQueries().AtualizarFotoPerfilFotografo(r.Context(), userID, key); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao salvar url da foto")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"foto_perfil": s3client.PublicURL(key)})
}
