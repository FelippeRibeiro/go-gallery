package handler

import (
	"bytes"
	"image"
	"net/http"

	imgproc "github.com/FelippeRibeiro/go-gallery/internal/image"
)

const (
	maxFileSize = 10 << 20 // 10 MB

	// Limites de dimensão: um arquivo pequeno pode declarar uma imagem enorme e
	// esgotar a memória ao ser decodificado. 64 MP cobre câmeras profissionais.
	maxLadoImagem   = 16_000
	maxPixelsImagem = 64_000_000
)

var allowedTypes = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/gif":  "gif",
	"image/webp": "webp",
}

// decodificarImagem confere as dimensões no cabeçalho antes de decodificar. Em
// caso de erro já responde ao cliente e devolve false.
func decodificarImagem(w http.ResponseWriter, data []byte) (image.Image, bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		writeError(w, http.StatusBadRequest, "arquivo de imagem inválido")
		return nil, false
	}
	if cfg.Width > maxLadoImagem || cfg.Height > maxLadoImagem || cfg.Width*cfg.Height > maxPixelsImagem {
		writeError(w, http.StatusBadRequest, "imagem grande demais (máximo de 64 megapixels)")
		return nil, false
	}
	img, _, err := imgproc.Decode(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, "arquivo de imagem inválido")
		return nil, false
	}
	return img, true
}
