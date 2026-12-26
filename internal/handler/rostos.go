package handler

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/facial"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
)

const (
	// Semelhança mínima para mostrar uma foto. O modelo indica 0,363 para
	// comparar duas fotos; numa busca entre milhares, um pouco mais evita erros.
	semelhancaMinima = 0.38
	// A partir daqui é muito provável que seja a mesma pessoa.
	semelhancaAlta = 0.50

	maxFotosEncontradas = 300
)

var limiteBuscaRosto = novoLimitador(20, 10*time.Minute)

type fotoEncontrada struct {
	fotoPublicaDTO
	Provavel bool `json:"provavel"`
}

type albumEncontrado struct {
	Album db.Albun         `json:"album"`
	Fotos []fotoEncontrada `json:"fotos"`
}

// POST /api/faces/search — procura o rosto da foto enviada nos álbuns que o
// usuário pode ver. A foto e o vetor dela ficam só na memória, durante a busca.
func SearchFaces(w http.ResponseWriter, r *http.Request) {
	// Visitante (sem sessão) busca só nos álbuns públicos: userID = 0 não casa com
	// nenhum dono, convite ou colaboração, deixando apenas `a.publico`.
	userID, logado := middleware.UserID(r.Context())
	if !facial.Configurado() || !plataforma.Atual(r.Context()).BuscaFacial {
		writeError(w, http.StatusServiceUnavailable, "a busca por rosto não está disponível")
		return
	}
	chaveLimite := "ip:" + middleware.IP(r)
	if logado {
		chaveLimite = "u:" + strconv.FormatInt(userID, 10)
	}
	if !limiteBuscaRosto.permitir(chaveLimite) {
		writeError(w, http.StatusTooManyRequests, "muitas buscas seguidas — tente novamente em alguns minutos")
		return
	}
	data, _, _, err := readImageForm(w, r)
	if err != nil {
		return
	}
	if r.FormValue("consentimento") != "true" {
		writeError(w, http.StatusBadRequest, "é preciso autorizar o uso da foto para a busca")
		return
	}
	if _, ok := decodificarImagem(w, data); !ok {
		return
	}

	ctx := r.Context()
	rostos, err := facial.Detectar(ctx, data)
	if errors.Is(err, facial.ErrImagem) {
		writeError(w, http.StatusBadRequest, "arquivo de imagem inválido")
		return
	}
	if err != nil {
		log.Printf("[WARN] busca por rosto: %v", err)
		writeError(w, http.StatusServiceUnavailable, "a busca por rosto está fora do ar — tente novamente em instantes")
		return
	}
	alvo, msg := rostoPrincipal(rostos)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}

	queries := db.GetQueries()
	notas := map[int64]float32{}
	if err := queries.PercorrerRostos(ctx, userID, func(id int64, vetor []byte) {
		if s := facial.Semelhanca(alvo.Vetor, vetor); s >= semelhancaMinima && s > notas[id] {
			notas[id] = s
		}
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar fotos")
		return
	}
	ids := make([]int64, 0, len(notas))
	for id := range notas {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b int64) int {
		if notas[a] != notas[b] {
			if notas[a] > notas[b] {
				return -1
			}
			return 1
		}
		return int(b - a)
	})
	ids = ids[:min(len(ids), maxFotosEncontradas)]

	fotos, albuns, err := queries.ListarFotosEAlbuns(ctx, ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar fotos")
		return
	}
	// Álbuns e fotos saem dos mais parecidos para os menos.
	resultado := []*albumEncontrado{}
	porAlbum := map[int64]*albumEncontrado{}
	for _, id := range ids {
		foto, ok := fotos[id]
		if !ok {
			continue
		}
		grupo := porAlbum[foto.IDAlbum]
		if grupo == nil {
			album, ok := albuns[foto.IDAlbum]
			if !ok {
				continue
			}
			grupo = &albumEncontrado{Album: comURLAlbum(album)}
			porAlbum[foto.IDAlbum] = grupo
			resultado = append(resultado, grupo)
		}
		grupo.Fotos = append(grupo.Fotos, fotoEncontrada{fotoParaPublico(foto), notas[id] >= semelhancaAlta})
	}

	pendentes, err := queries.ContarFotosSemAnalise(ctx, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar fotos")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"albuns": resultado, "pendentes": pendentes})
}

// POST /api/albums/{id}/faces/unlock — destrava um álbum liberado por rosto. A
// selfie é comparada só com os rostos daquele álbum; em caso de match, devolve as
// fotos em que a pessoa aparece (e só elas) e um token que autoriza comprá-las.
func UnlockAlbumFaces(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID, logado := middleware.UserID(r.Context())
	if !facial.Configurado() || !plataforma.Atual(r.Context()).BuscaFacial {
		writeError(w, http.StatusServiceUnavailable, "a busca por rosto não está disponível")
		return
	}

	ctx := r.Context()
	queries := db.GetQueries()
	album, err := queries.ObterAlbumPorID(ctx, albumID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "álbum não encontrado")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar álbum")
		return
	}
	if !album.PrivadoRosto {
		writeError(w, http.StatusBadRequest, "este álbum não é liberado por rosto")
		return
	}
	if exigeVinculo(album) {
		papel, err := papelNoAlbum(ctx, album, userID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "erro ao verificar acesso")
			return
		}
		if papel == papelVisitante {
			writeError(w, http.StatusNotFound, "álbum não encontrado")
			return
		}
	}

	chaveLimite := "ip:" + middleware.IP(r)
	if logado {
		chaveLimite = "u:" + strconv.FormatInt(userID, 10)
	}
	if !limiteBuscaRosto.permitir(chaveLimite) {
		writeError(w, http.StatusTooManyRequests, "muitas tentativas seguidas — tente novamente em alguns minutos")
		return
	}

	data, _, _, err := readImageForm(w, r)
	if err != nil {
		return
	}
	if r.FormValue("consentimento") != "true" {
		writeError(w, http.StatusBadRequest, "é preciso autorizar o uso da foto para a busca")
		return
	}
	if _, ok := decodificarImagem(w, data); !ok {
		return
	}

	rostos, err := facial.Detectar(ctx, data)
	if errors.Is(err, facial.ErrImagem) {
		writeError(w, http.StatusBadRequest, "arquivo de imagem inválido")
		return
	}
	if err != nil {
		log.Printf("[WARN] unlock por rosto: %v", err)
		writeError(w, http.StatusServiceUnavailable, "a busca por rosto está fora do ar — tente novamente em instantes")
		return
	}
	alvo, msg := rostoPrincipal(rostos)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}

	notas := map[int64]float32{}
	if err := queries.PercorrerRostosDoAlbum(ctx, albumID, func(id int64, vetor []byte) {
		if s := facial.Semelhanca(alvo.Vetor, vetor); s >= semelhancaMinima && s > notas[id] {
			notas[id] = s
		}
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar fotos")
		return
	}
	ids := make([]int64, 0, len(notas))
	for id := range notas {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b int64) int {
		if notas[a] != notas[b] {
			if notas[a] > notas[b] {
				return -1
			}
			return 1
		}
		return int(b - a)
	})
	ids = ids[:min(len(ids), maxFotosEncontradas)]

	if len(ids) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"fotos": []fotoEncontrada{}, "encontrou": false})
		return
	}

	fotos, _, err := queries.ListarFotosEAlbuns(ctx, ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar fotos")
		return
	}
	lista := []fotoEncontrada{}
	for _, id := range ids {
		foto, ok := fotos[id]
		if !ok || foto.IDAlbum != albumID {
			continue
		}
		lista = append(lista, fotoEncontrada{fotoParaPublico(foto), notas[id] >= semelhancaAlta})
	}

	// Token com as fotos liberadas: a compra depois confere que o pedido só pede
	// fotos desta lista (ver CreateOrder). Guardamos os ids efetivamente mostrados.
	liberadas := make([]int64, len(lista))
	for i, f := range lista {
		liberadas[i] = f.ID
	}
	token, err := middleware.GerarTokenRosto(albumID, liberadas)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao liberar o álbum")
		return
	}

	// Marca o que o usuário logado já comprou, para o frontend bloquear na seleção.
	compradas := []int64{}
	comprado := false
	if logado {
		if album.Lote {
			comprado, _ = queries.ClienteComprouAlbum(ctx, userID, albumID)
		} else if cids, _ := queries.ListarFotoIDsCompradas(ctx, userID, albumID); cids != nil {
			compradas = cids
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"album":            comURLAlbum(album),
		"fotos":            lista,
		"encontrou":        true,
		"token":            token,
		"compradas":        compradas,
		"comprado":         comprado,
		"venda_disponivel": vendaDisponivel(ctx, &album),
	})
}

// rostoPrincipal escolhe o rosto da busca. Pessoas ao fundo são ignoradas, mas
// dois rostos de tamanho parecido são recusados: não dá para saber quem procurar.
func rostoPrincipal(rostos []facial.Rosto) (facial.Rosto, string) {
	if len(rostos) == 0 {
		return facial.Rosto{}, "não encontramos um rosto nessa foto — use uma foto de frente e bem iluminada"
	}
	area := func(r facial.Rosto) float64 { return r.Largura * r.Altura }
	slices.SortFunc(rostos, func(a, b facial.Rosto) int {
		switch {
		case area(a) > area(b):
			return -1
		case area(a) < area(b):
			return 1
		}
		return 0
	})
	if len(rostos) > 1 && area(rostos[1])*2 > area(rostos[0]) {
		return facial.Rosto{}, "há mais de uma pessoa nessa foto — use uma em que só você apareça"
	}
	return rostos[0], ""
}
