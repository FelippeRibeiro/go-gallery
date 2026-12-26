package handler

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/email"
	"github.com/FelippeRibeiro/go-gallery/internal/facial"
	imgproc "github.com/FelippeRibeiro/go-gallery/internal/image"
	"github.com/FelippeRibeiro/go-gallery/internal/middleware"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
	"github.com/FelippeRibeiro/go-gallery/internal/ws"
	"github.com/google/uuid"
)

const validadeConvite = 7 * 24 * time.Hour

// Papéis de um usuário em relação a um álbum.
const (
	papelDono        = "dono"
	papelColaborador = "colaborador"
	papelCliente     = "cliente"
	papelVisitante   = "visitante"
)

// papelNoAlbum determina o vínculo do usuário com o álbum. "visitante" significa
// sem vínculo: só pode ver o álbum se ele for público.
func papelNoAlbum(ctx context.Context, album db.Albun, userID int64) (string, error) {
	if album.IDFotografo == userID {
		return papelDono, nil
	}
	queries := db.GetQueries()
	colabora, err := queries.VerificarFotografoAlbum(ctx, userID, album.ID)
	if err != nil {
		return "", err
	}
	if colabora {
		return papelColaborador, nil
	}
	cliente, err := queries.VerificarAcessoClienteAlbum(ctx, userID, album.ID)
	if err != nil {
		return "", err
	}
	if cliente {
		return papelCliente, nil
	}
	return papelVisitante, nil
}

// podeEditarFotos informa se o papel dá acesso aos originais e à gestão de fotos.
func podeEditarFotos(papel string) bool { return papel == papelDono || papel == papelColaborador }

// albumEPapel carrega o álbum da rota e o papel do usuário logado. Quem não tem
// vínculo com um álbum privado recebe 403. Em caso de erro já responde ao
// cliente e devolve false.
func albumEPapel(w http.ResponseWriter, r *http.Request) (db.Albun, string, bool) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return db.Albun{}, "", false
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)
	album, err := db.GetQueries().ObterAlbumPorID(r.Context(), albumID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "álbum não encontrado")
		return db.Albun{}, "", false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar álbum")
		return db.Albun{}, "", false
	}
	papel, err := papelNoAlbum(r.Context(), album, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao verificar acesso")
		return db.Albun{}, "", false
	}
	if papel == papelVisitante && exigeVinculo(album) {
		writeError(w, http.StatusForbidden, "acesso negado")
		return db.Albun{}, "", false
	}
	return album, papel, true
}

// exigeVinculo informa se só entra quem foi convidado (além de dono e
// colaboradores). Nos demais álbuns o visitante entra; se as fotos são liberadas
// por rosto, ele vê o portão de reconhecimento e elas só saem no unlock.
func exigeVinculo(album db.Albun) bool {
	return !album.Publico && (!album.PrivadoRosto || album.ExigeConvite)
}

// bloqueadoPorRosto informa se este papel precisa passar pelo portão de rosto
// antes de ver as fotos. Dono e colaboradores enxergam tudo.
func bloqueadoPorRosto(album db.Albun, papel string) bool {
	return album.PrivadoRosto && !podeEditarFotos(papel)
}

// albumParaEditarFotos é o albumEPapel restrito a dono e colaboradores.
func albumParaEditarFotos(w http.ResponseWriter, r *http.Request) (db.Albun, string, bool) {
	album, papel, ok := albumEPapel(w, r)
	if ok && !podeEditarFotos(papel) {
		writeError(w, http.StatusForbidden, "acesso negado")
		return db.Albun{}, "", false
	}
	return album, papel, ok
}

// GET /api/albums
func ListAlbums(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)
	tipo, _ := r.Context().Value(middleware.UserTipoKey).(string)

	queries := db.GetQueries()
	albums := []db.Albun{}

	consultas := []func(context.Context, int64) ([]db.Albun, error){queries.ListarAlbunsPorFotografo, queries.ListarAlbunsColaborador, queries.ListarAlbunsPorCliente}
	if tipo == "cliente" {
		consultas = []func(context.Context, int64) ([]db.Albun, error){queries.ListarAlbunsPorCliente}
	}
	seen := make(map[int64]bool)
	for _, consulta := range consultas {
		lista, err := consulta(r.Context(), userID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "erro ao listar álbuns")
			return
		}
		for _, a := range lista {
			if !seen[a.ID] {
				seen[a.ID] = true
				albums = append(albums, a)
			}
		}
	}

	search := strings.ToLower(r.URL.Query().Get("search"))
	if search != "" {
		filtered := albums[:0]
		for _, a := range albums {
			if strings.Contains(strings.ToLower(a.Titulo), search) {
				filtered = append(filtered, a)
			}
		}
		albums = filtered
	}

	writeJSON(w, http.StatusOK, comURLAlbuns(albums))
}

// dadosAlbum são os campos enviados na criação e na edição; ausentes ficam nil.
type dadosAlbum struct {
	Titulo                  *string `json:"titulo"`
	Descricao               *string `json:"descricao"`
	DataEvento              *string `json:"data_evento"`
	Lote                    *bool   `json:"lote"`
	Publico                 *bool   `json:"publico"`
	BuscaFacial             *bool   `json:"busca_facial"`
	PrivadoRosto            *bool   `json:"privado_rosto"`
	ExigeConvite            *bool   `json:"exige_convite"`
	ValorAlbum              *string `json:"valor_album"`
	ValorUnitarioFotografia *string `json:"valor_unitario_fotografia"`
	// VidaUtilDias: dias até o álbum expirar. 0 remove a expiração; nil não altera.
	VidaUtilDias *int `json:"vida_util_dias"`
}

// maxVidaUtilDias limita a vida útil a ~10 anos (evita datas absurdas).
const maxVidaUtilDias = 3650

// validar confere e normaliza os campos presentes.
func (d dadosAlbum) validar() (e db.EdicaoAlbum, err error) {
	e.Lote = d.Lote
	e.Publico = d.Publico
	e.BuscaFacial = d.BuscaFacial
	e.PrivadoRosto = d.PrivadoRosto
	e.ExigeConvite = d.ExigeConvite
	if d.Titulo != nil {
		v, err := validarTexto("título", *d.Titulo, maxTituloLen, true)
		if err != nil {
			return e, err
		}
		e.Titulo = &v
	}
	if d.Descricao != nil {
		v, err := validarTexto("descrição", *d.Descricao, maxDescricaoLen, false)
		if err != nil {
			return e, err
		}
		e.Descricao = &v
	}
	if d.DataEvento != nil {
		v, err := validarDataEvento(*d.DataEvento)
		if err != nil {
			return e, err
		}
		e.DataEvento = &v
	}
	if d.ValorAlbum != nil {
		v, err := validarPreco(*d.ValorAlbum)
		if err != nil {
			return e, err
		}
		e.ValorAlbum = &v
	}
	if d.ValorUnitarioFotografia != nil {
		v, err := validarPreco(*d.ValorUnitarioFotografia)
		if err != nil {
			return e, err
		}
		e.ValorUnitarioFotografia = &v
	}
	if d.VidaUtilDias != nil {
		dias := *d.VidaUtilDias
		if dias < 0 || dias > maxVidaUtilDias {
			return e, fmt.Errorf("vida útil deve estar entre 0 e %d dias", maxVidaUtilDias)
		}
		var expira sql.NullTime
		if dias > 0 {
			expira = sql.NullTime{Time: time.Now().Add(time.Duration(dias) * 24 * time.Hour), Valid: true}
		}
		e.ExpiraEm = &expira
	}
	return e, nil
}

func valorOu[T any](p *T, padrao T) T {
	if p == nil {
		return padrao
	}
	return *p
}

// POST /api/albums — somente fotógrafos
func CreateAlbum(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	var req dadosAlbum
	if !lerJSON(w, r, &req) {
		return
	}

	queries := db.GetQueries()
	usuario, err := queries.ObterUsuarioPorID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar usuário")
		return
	}
	if usuario.Tipo != "fotografo" && usuario.Tipo != "admin" {
		writeError(w, http.StatusForbidden, "apenas fotógrafos podem criar álbuns")
		return
	}

	if req.Titulo == nil || req.DataEvento == nil {
		writeError(w, http.StatusBadRequest, "titulo e data_evento são obrigatórios")
		return
	}
	dados, err := req.validar()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	descricao := valorOu(dados.Descricao, "")
	privadoRosto := valorOu(dados.PrivadoRosto, false)
	publico := valorOu(dados.Publico, false)
	// Álbum liberado por rosto depende da busca por rosto.
	buscaFacial := valorOu(dados.BuscaFacial, true) || privadoRosto
	expiraEm := valorOu(dados.ExpiraEm, sql.NullTime{})
	album, err := plataforma.CriarAlbum(r.Context(), db.CriarAlbumParams{
		Titulo:                  *dados.Titulo,
		Descricao:               sql.NullString{String: descricao, Valid: descricao != ""},
		DataEvento:              *dados.DataEvento,
		IDFotografo:             userID,
		Lote:                    valorOu(dados.Lote, false),
		Publico:                 publico,
		BuscaFacial:             buscaFacial,
		PrivadoRosto:            privadoRosto,
		ExigeConvite:            valorOu(dados.ExigeConvite, false) && privadoRosto && !publico,
		ValorAlbum:              valorOu(dados.ValorAlbum, "0.00"),
		ValorUnitarioFotografia: valorOu(dados.ValorUnitarioFotografia, "0.00"),
		ExpiraEm:                expiraEm,
	})
	if respondeuLimite(w, err) {
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao criar álbum")
		return
	}
	writeJSON(w, http.StatusCreated, comURLAlbum(album))
}

// PATCH /api/albums/{id} — somente dono. Altera apenas os campos enviados.
func UpdateAlbum(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)
	if _, err := albumDoFotografo(r, albumID, userID); err != nil {
		respondAlbumErr(w, err)
		return
	}

	var req dadosAlbum
	if !lerJSON(w, r, &req) {
		return
	}
	dados, err := req.validar()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	album, err := db.GetQueries().EditarAlbum(r.Context(), albumID, dados)
	switch {
	case errors.Is(err, db.ErrAlbumComPedidos):
		writeError(w, http.StatusConflict, "a forma de venda não pode mudar porque o álbum já tem pedidos")
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "álbum não encontrado")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "erro ao atualizar álbum")
	default:
		facial.Avisar() // a busca por rosto pode ter sido ligada ou desligada
		if !album.Publico || album.PrivadoRosto {
			ws.GetHub().FecharSala(albumID) // quem já estava na sala passa pela autorização
		}
		writeJSON(w, http.StatusOK, comURLAlbum(album))
	}
}

// DELETE /api/albums/{id} — somente dono. O álbum some das listas, mas fotos e
// pedidos são mantidos: quem comprou continua com acesso aos downloads.
func DeleteAlbum(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)
	if _, err := albumDoFotografo(r, albumID, userID); err != nil {
		respondAlbumErr(w, err)
		return
	}
	if err := db.GetQueries().DesativarAlbum(r.Context(), albumID); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao excluir álbum")
		return
	}
	facial.Avisar()
	ws.GetHub().FecharSala(albumID)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/albums/{id}
func GetAlbum(w http.ResponseWriter, r *http.Request) {
	album, papel, ok := albumEPapel(w, r)
	if !ok {
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)
	queries := db.GetQueries()

	// Álbum liberado por rosto: quem não é dono/colaborador vê só o portão. As
	// fotos saem no unlock (POST /api/albums/{id}/faces/unlock).
	if bloqueadoPorRosto(album, papel) {
		writeJSON(w, http.StatusOK, map[string]any{
			"album": comURLAlbum(album), "fotos": []fotoPublicaDTO{}, "papel": papel,
			"bloqueado_rosto": true, "venda_disponivel": vendaDisponivel(r.Context(), &album)})
		return
	}

	fotos, err := queries.ListarFotografiasPorAlbum(r.Context(), album.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar fotos")
		return
	}

	// Dono e colaboradores recebem as URLs originais (url_alta)
	if podeEditarFotos(papel) {
		writeJSON(w, http.StatusOK, map[string]any{"album": comURLAlbum(album), "fotos": comURLFotos(fotos), "papel": papel})
		return
	}

	// Controle de compra duplicada — vale para clientes convidados e também
	// para visitantes autenticados de álbuns públicos (que podem comprar):
	//   - venda por foto: "compradas" lista as fotos já pagas; o frontend as
	//     bloqueia na seleção.
	//   - venda completa (lote): "comprado" indica que o cliente já comprou o
	//     álbum inteiro — fotos novas entram automaticamente no pedido pago,
	//     então não há marcação por foto nem recompra.
	compradas := []int64{}
	comprado := false
	if album.Lote {
		comprado, err = queries.ClienteComprouAlbum(r.Context(), userID, album.ID)
	} else {
		var ids []int64
		if ids, err = queries.ListarFotoIDsCompradas(r.Context(), userID, album.ID); ids != nil {
			compradas = ids
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao verificar compras")
		return
	}

	// Clientes e visitantes recebem apenas previews (sem url_alta)
	writeJSON(w, http.StatusOK, map[string]any{"album": comURLAlbum(album), "fotos": fotosParaPublico(fotos), "papel": papel, "compradas": compradas, "comprado": comprado,
		"venda_disponivel": vendaDisponivel(r.Context(), &album)})
}

// PATCH /api/albums/{id}/visibility  — somente dono
func UpdateVisibility(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	album, err := albumDoFotografo(r, albumID, userID)
	if err != nil {
		respondAlbumErr(w, err)
		return
	}

	var req struct {
		Publico *bool `json:"publico"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	if req.Publico == nil {
		writeError(w, http.StatusBadRequest, "informe se o álbum é público")
		return
	}
	if *req.Publico && album.ExigeConvite {
		writeError(w, http.StatusConflict, "este álbum é só para convidados — mude quem pode ver as fotos na edição do álbum")
		return
	}

	updated, err := db.GetQueries().AtualizarPublicoAlbum(r.Context(), albumID, *req.Publico)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao atualizar álbum")
		return
	}
	if !*req.Publico {
		ws.GetHub().FecharSala(albumID)
	}
	writeJSON(w, http.StatusOK, comURLAlbum(updated))
}

// enviarConvite dispara o e-mail em segundo plano.
func enviarConvite(convite db.Convite, album db.Albun) {
	capaURL := ""
	if album.CapaUrl.Valid {
		capaURL = s3client.PublicURL(album.CapaUrl.String)
	}
	go func() {
		if err := email.EnviarConviteAlbum(convite.Email, album.Titulo, convite.Token, capaURL); err != nil {
			log.Printf("[WARN] falha ao enviar o convite %d por e-mail: %v", convite.ID, err)
		}
	}()
}

// POST /api/albums/{id}/invite  — convite de cliente, somente dono, somente privado
func InviteClient(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	queries := db.GetQueries()
	album, err := albumDoFotografo(r, albumID, userID)
	if err != nil {
		respondAlbumErr(w, err)
		return
	}

	if album.Publico {
		writeError(w, http.StatusBadRequest, "álbuns públicos não precisam de convite")
		return
	}

	var req struct {
		Email string `json:"email"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	destino, err := validarEmail(req.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !limiteConvites.permitir(strconv.FormatInt(userID, 10)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}

	contas, err := queries.ListarUsuariosPorEmail(r.Context(), destino)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao verificar e-mail")
		return
	}
	for _, existente := range contas {
		if existente.ID == userID {
			writeError(w, http.StatusBadRequest, "você não pode se convidar para seu próprio álbum")
			return
		}
		// Se já é fotógrafo, bloqueia convite de cliente
		if existente.Tipo == "fotografo" {
			writeError(w, http.StatusBadRequest, "este e-mail pertence a um fotógrafo — use a opção de convidar fotógrafo")
			return
		}
		temAcesso, err := queries.VerificarAcessoClienteAlbum(r.Context(), existente.ID, albumID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "erro ao verificar acesso")
			return
		}
		if temAcesso {
			writeError(w, http.StatusConflict, "este usuário já tem acesso ao álbum")
			return
		}
	}

	pendente, err := queries.ExisteConvitePendente(r.Context(), destino, albumID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao verificar convites")
		return
	}
	if pendente {
		writeError(w, http.StatusConflict, "já existe um convite pendente para este e-mail")
		return
	}

	convite, err := queries.CriarConvite(r.Context(), db.CriarConviteParams{
		Token:     uuid.New().String(),
		IDAlbum:   albumID,
		Email:     destino,
		ExpiresAt: time.Now().UTC().Add(validadeConvite),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao criar convite")
		return
	}

	configurado := email.Configurado()
	if configurado {
		enviarConvite(convite, album)
	}

	// O link só aparece aqui, na criação: a listagem de convites não o devolve.
	writeJSON(w, http.StatusCreated, map[string]any{
		"convite_id":        convite.ID,
		"email":             destino,
		"expires_at":        convite.ExpiresAt,
		"email_configurado": configurado,
		"link":              email.LinkConvite(convite.Token),
	})
}

// POST /api/albums/{id}/invite-photographer  — somente dono, fotógrafo já cadastrado
func InvitePhotographer(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	if _, err := albumDoFotografo(r, albumID, userID); err != nil {
		respondAlbumErr(w, err)
		return
	}

	var req struct {
		Email string `json:"email"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	destino, err := validarEmail(req.Email)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !limiteConvites.permitir(strconv.FormatInt(userID, 10)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}

	queries := db.GetQueries()
	contas, err := queries.ListarUsuariosPorEmail(r.Context(), destino)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar fotógrafo")
		return
	}
	if len(contas) == 0 {
		writeError(w, http.StatusNotFound, "fotógrafo não encontrado — o usuário deve estar cadastrado na plataforma")
		return
	}
	user := contas[0]
	for _, c := range contas {
		if c.Tipo == "fotografo" {
			user = c
			break
		}
	}
	if user.Tipo != "fotografo" {
		writeError(w, http.StatusBadRequest, "o usuário deve ter cadastro como fotógrafo")
		return
	}
	if user.ID == userID {
		writeError(w, http.StatusBadRequest, "você já é o dono deste álbum")
		return
	}

	// Sem linha devolvida, o vínculo já existia (ON CONFLICT DO NOTHING).
	fa, err := queries.AssociarFotografoAlbum(r.Context(), user.ID, albumID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusConflict, "este fotógrafo já colabora neste álbum")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao associar fotógrafo")
		return
	}

	// Mesmo formato dos itens de "fotografos" em ListInvites.
	writeJSON(w, http.StatusCreated, db.FotografoAlbumInfo{
		ID: fa.ID, IDFotografo: fa.IDFotografo, IDAlbum: fa.IDAlbum,
		Nome: user.Nome, Email: user.Email, CriadoEm: fa.CriadoEm,
	})
}

// conviteDTO é o convite sem o token: ele dá acesso a quem o tiver e só deve
// chegar à pessoa convidada.
type conviteDTO struct {
	ID        int64
	IDAlbum   int64
	Email     string
	ExpiresAt time.Time
	UsedAt    sql.NullTime
	CriadoEm  time.Time
}

// GET /api/albums/{id}/invites  — somente dono
func ListInvites(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	if _, err := albumDoFotografo(r, albumID, userID); err != nil {
		respondAlbumErr(w, err)
		return
	}

	queries := db.GetQueries()
	convites, errConvites := queries.ListarConvitesPorAlbum(r.Context(), albumID)
	fotografos, errFotografos := queries.ListarFotografosAlbum(r.Context(), albumID)
	clientes, errClientes := queries.ListarClientesAlbum(r.Context(), albumID)
	if errors.Join(errConvites, errFotografos, errClientes) != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar participantes")
		return
	}

	semToken := make([]conviteDTO, len(convites))
	for i, c := range convites {
		semToken[i] = conviteDTO{ID: c.ID, IDAlbum: c.IDAlbum, Email: c.Email, ExpiresAt: c.ExpiresAt, UsedAt: c.UsedAt, CriadoEm: c.CriadoEm}
	}
	if fotografos == nil {
		fotografos = []db.FotografoAlbumInfo{}
	}
	if clientes == nil {
		clientes = []db.ClienteAlbumInfo{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"convites":          semToken,
		"fotografos":        fotografos,
		"clientes":          clientes,
		"email_configurado": email.Configurado(),
	})
}

// DELETE /api/albums/{id}/invites/{inviteId}  — somente dono
func RevokeInvite(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	inviteID, err := strconv.ParseInt(r.PathValue("inviteId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	if _, err := albumDoFotografo(r, albumID, userID); err != nil {
		respondAlbumErr(w, err)
		return
	}

	if err := db.GetQueries().RevogarConvite(r.Context(), inviteID, albumID); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao revogar convite")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/albums/{id}/photographers/{faId}  — somente dono
func RemovePhotographer(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	faID, err := strconv.ParseInt(r.PathValue("faId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	if _, err := albumDoFotografo(r, albumID, userID); err != nil {
		respondAlbumErr(w, err)
		return
	}

	if err := db.GetQueries().RemoverFotografoAlbum(r.Context(), faID, albumID); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao remover fotógrafo")
		return
	}
	ws.GetHub().FecharSala(albumID)
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/albums/{id}/clients/{clientId}  — somente dono
func RemoveClient(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	clientID, err := strconv.ParseInt(r.PathValue("clientId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	if _, err := albumDoFotografo(r, albumID, userID); err != nil {
		respondAlbumErr(w, err)
		return
	}

	if err := db.GetQueries().RemoverClienteAlbum(r.Context(), clientID, albumID); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao remover cliente")
		return
	}
	ws.GetHub().FecharSala(albumID)
	w.WriteHeader(http.StatusNoContent)
}

// apagarObjetos remove arquivos do S3 mesmo que a requisição já tenha sido
// cancelada. Falhas só vão para o log: não há o que o usuário possa fazer.
func apagarObjetos(ctx context.Context, keys ...string) {
	ctx, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancelar()
	for _, key := range keys {
		if err := s3client.DeleteObject(ctx, key); err != nil {
			log.Printf("[WARN] falha ao apagar %s do S3: %v", key, err)
		}
	}
}

// POST /api/albums/{id}/photos  — dono OU colaborador fotógrafo
func UploadPhoto(w http.ResponseWriter, r *http.Request) {
	album, _, ok := albumParaEditarFotos(w, r)
	if !ok {
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	data, contentType, ext, err := readImageForm(w, r)
	if err != nil {
		return
	}
	if err := plataforma.ConferirEspaco(r.Context(), album.IDFotografo, int64(len(data))); err != nil {
		if !respondeuLimite(w, err) {
			writeError(w, http.StatusInternalServerError, "erro ao verificar o armazenamento")
		}
		return
	}
	img, ok := decodificarImagem(w, data)
	if !ok {
		return
	}
	// A marca d'água leva o nome da plataforma (em maiúsculas, como no padrão).
	marca := strings.ToUpper(strings.TrimSpace(plataforma.Atual(r.Context()).Nome))
	preview, err := imgproc.GeneratePreview(img, marca)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao gerar preview")
		return
	}

	originalKey, previewKey := s3client.AlbumPhotoKeys(album.ID, uuid.New().String(), ext)
	ctx := r.Context()

	// Se qualquer etapa falhar, nada fica órfão no S3.
	salvo := false
	defer func() {
		if !salvo {
			apagarObjetos(ctx, originalKey, previewKey)
		}
	}()

	if err := s3client.UploadPrivate(ctx, originalKey, data, contentType); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao enviar imagem para o S3")
		return
	}
	if err := s3client.UploadPublic(ctx, previewKey, preview, "image/jpeg"); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao enviar preview para o S3")
		return
	}

	foto, err := plataforma.SalvarFoto(ctx, album.IDFotografo, db.CriarFotografiaParams{
		UrlAlta:       originalKey,
		UrlBaixa:      previewKey,
		IDFotografo:   userID,
		IDAlbum:       album.ID,
		ValorUnitario: album.ValorUnitarioFotografia,
		Tamanho:       int64(len(data) + len(preview)),
	})
	if respondeuLimite(w, err) {
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao salvar foto no banco")
		return
	}
	salvo = true
	facial.Avisar()

	// A sala inclui clientes: o evento leva só o preview, nunca o original.
	ws.GetHub().Broadcast(album.ID, ws.Event{Type: "new_photo", Data: fotoParaPublico(foto)})
	writeJSON(w, http.StatusCreated, comURLFoto(foto))
}

// DELETE /api/albums/{id}/photos/{photoId}  — dono OU colaborador
func DeletePhoto(w http.ResponseWriter, r *http.Request) {
	album, papel, ok := albumParaEditarFotos(w, r)
	if !ok {
		return
	}
	photoID, err := strconv.ParseInt(r.PathValue("photoId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id de foto inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	ctx := r.Context()
	queries := db.GetQueries()
	foto, err := queries.ObterFotografiaPorID(ctx, photoID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "erro ao buscar foto")
		return
	}
	if err != nil || foto.IDAlbum != album.ID || !foto.Ativo {
		writeError(w, http.StatusNotFound, "foto não encontrada")
		return
	}
	// Dono do álbum pode remover qualquer foto; colaborador só as que ele enviou.
	if papel != papelDono && foto.IDFotografo != userID {
		writeError(w, http.StatusForbidden, "acesso negado: esta foto pertence a outro fotógrafo")
		return
	}

	// Se a foto já faz parte de algum pedido, não pode ser apagada de vez
	// (quebraria o histórico do pedido e os downloads de quem comprou).
	// Nesse caso fazemos soft delete (ativo = false) e mantemos os arquivos no S3.
	emPedido, err := queries.ContarPedidosDaFotografia(ctx, photoID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao verificar pedidos da foto")
		return
	}
	apagada := false
	if emPedido == 0 {
		err = queries.DeletarFotografia(ctx, photoID)
		// Um pedido pode ter sido criado depois da contagem: a chave estrangeira
		// barra a exclusão e a foto cai no soft delete.
		if err != nil && !db.ViolouReferencia(err) {
			writeError(w, http.StatusInternalServerError, "erro ao remover foto do banco")
			return
		}
		apagada = err == nil
	}
	if apagada {
		apagarObjetos(ctx, s3client.KeyFromURL(foto.UrlAlta), s3client.KeyFromURL(foto.UrlBaixa))
	} else if err := queries.DesativarFotografia(ctx, photoID); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao remover foto do banco")
		return
	}

	ws.GetHub().Broadcast(album.ID, ws.Event{Type: "photo_removed", Data: map[string]int64{"id": photoID}})
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/albums/{id}/cover  — somente dono
func UploadCover(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	anterior, err := albumDoFotografo(r, albumID, userID)
	if err != nil {
		respondAlbumErr(w, err)
		return
	}

	data, _, _, err := readImageForm(w, r)
	if err != nil {
		return
	}

	img, ok := decodificarImagem(w, data)
	if !ok {
		return
	}

	resized := imgproc.Resize(img, 1200)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: 85}); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao processar capa")
		return
	}

	coverKey := s3client.NovaCapaKey(albumID)
	if err := s3client.UploadPublic(r.Context(), coverKey, buf.Bytes(), "image/jpeg"); err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao enviar capa para o S3")
		return
	}

	// Grava apenas a key; a URL é montada na leitura.
	album, err := db.GetQueries().AtualizarCapaAlbum(r.Context(), albumID, coverKey)
	if err != nil {
		_ = s3client.DeleteObject(context.WithoutCancel(r.Context()), coverKey)
		writeError(w, http.StatusInternalServerError, "erro ao atualizar capa no banco")
		return
	}
	if antiga := s3client.KeyFromURL(anterior.CapaUrl.String); anterior.CapaUrl.Valid && antiga != "" {
		_ = s3client.DeleteObject(context.WithoutCancel(r.Context()), antiga)
	}
	writeJSON(w, http.StatusOK, comURLAlbum(album))
}

// POST /api/albums/{id}/invites/{inviteId}/resend — somente dono. Reenvia o
// e-mail e renova a validade do convite.
func ResendInvite(w http.ResponseWriter, r *http.Request) {
	albumID, err := parseAlbumID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	inviteID, err := strconv.ParseInt(r.PathValue("inviteId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	userID := r.Context().Value(middleware.UserIDKey).(int64)

	album, err := albumDoFotografo(r, albumID, userID)
	if err != nil {
		respondAlbumErr(w, err)
		return
	}
	if !email.Configurado() {
		writeError(w, http.StatusServiceUnavailable, "o envio de e-mails não está configurado — revogue este convite e crie outro para copiar o link")
		return
	}
	if !limiteConvites.permitir(strconv.FormatInt(userID, 10)) {
		writeError(w, http.StatusTooManyRequests, msgMuitasTentativas)
		return
	}

	convite, err := db.GetQueries().RenovarConvite(r.Context(), inviteID, albumID, time.Now().Add(validadeConvite))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "convite não encontrado ou já utilizado")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao buscar convite")
		return
	}

	enviarConvite(convite, album)
	writeJSON(w, http.StatusOK, map[string]any{"status": "enviado", "expires_at": convite.ExpiresAt})
}

// PUT /api/albums/{id}/photos/reorder — dono OU colaborador fotógrafo
func ReorderPhotos(w http.ResponseWriter, r *http.Request) {
	album, _, ok := albumParaEditarFotos(w, r)
	if !ok {
		return
	}

	var req struct {
		FotoIDs []int64 `json:"foto_ids"`
	}
	if !lerJSON(w, r, &req) {
		return
	}
	vistos := make(map[int64]bool, len(req.FotoIDs))
	for _, id := range req.FotoIDs {
		if vistos[id] {
			writeError(w, http.StatusBadRequest, "a lista tem fotos repetidas")
			return
		}
		vistos[id] = true
	}
	if len(req.FotoIDs) == 0 {
		writeError(w, http.StatusBadRequest, "foto_ids é obrigatório")
		return
	}

	err := db.GetQueries().ReordenarFotografias(r.Context(), album.ID, req.FotoIDs)
	if errors.Is(err, db.ErrFotosDivergentes) {
		writeError(w, http.StatusConflict, "as fotos do álbum mudaram — recarregue a página e tente de novo")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao salvar a ordem das fotos")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/albums/{id}/photos — paginado, com o mesmo critério de acesso do GetAlbum
func ListPhotos(w http.ResponseWriter, r *http.Request) {
	album, papel, ok := albumEPapel(w, r)
	if !ok {
		return
	}
	// Álbum liberado por rosto não entrega fotos por esta rota (só pelo unlock).
	if bloqueadoPorRosto(album, papel) {
		writeJSON(w, http.StatusOK, map[string]any{"fotos": []fotoPublicaDTO{}, "total": 0, "offset": 0, "bloqueado_rosto": true})
		return
	}

	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 32)
	offset = max(offset, 0)
	const pageSize = 50

	queries := db.GetQueries()
	fotos, err := queries.ListarFotografiasPorAlbumPaginado(r.Context(), album.ID, pageSize, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar fotos")
		return
	}
	total, err := queries.ContarFotografiasPorAlbum(r.Context(), album.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao listar fotos")
		return
	}

	var lista any = fotosParaPublico(fotos)
	if podeEditarFotos(papel) {
		lista = comURLFotos(fotos)
	}
	writeJSON(w, http.StatusOK, map[string]any{"fotos": lista, "total": total, "offset": offset})
}

// respondeuLimite responde quando o plano não permite a ação.
func respondeuLimite(w http.ResponseWriter, err error) bool {
	var limite *plataforma.ErrLimite
	if !errors.As(err, &limite) {
		return false
	}
	writeJSON(w, http.StatusPaymentRequired, map[string]any{"error": limite.Msg, "limite_do_plano": true})
	return true
}

// ─── helpers ──────────────────────────────────────────────────────────────────

// comURLAlbum monta a URL pública da capa a partir da key gravada no banco.
func comURLAlbum(a db.Albun) db.Albun {
	if a.CapaUrl.Valid && a.CapaUrl.String != "" {
		a.CapaUrl.String = s3client.PublicURL(a.CapaUrl.String)
	}
	return a
}

func comURLAlbuns(albuns []db.Albun) []db.Albun {
	out := make([]db.Albun, len(albuns))
	for i, a := range albuns {
		out[i] = comURLAlbum(a)
	}
	return out
}

// comURLFoto monta as URLs públicas da foto a partir das keys gravadas no banco.
func comURLFoto(f db.Fotografia) db.Fotografia {
	f.UrlAlta = s3client.PublicURL(f.UrlAlta)
	f.UrlBaixa = s3client.PublicURL(f.UrlBaixa)
	return f
}

func comURLFotos(fotos []db.Fotografia) []db.Fotografia {
	out := make([]db.Fotografia, len(fotos))
	for i, f := range fotos {
		out[i] = comURLFoto(f)
	}
	return out
}

var errAlbumNotFound = errors.New("not_found")
var errForbidden = errors.New("forbidden")

func albumDoFotografo(r *http.Request, albumID, userID int64) (db.Albun, error) {
	album, err := db.GetQueries().ObterAlbumPorID(r.Context(), albumID)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Albun{}, errAlbumNotFound
	}
	if err != nil {
		return db.Albun{}, err
	}
	if album.IDFotografo != userID {
		return db.Albun{}, errForbidden
	}
	return album, nil
}

func respondAlbumErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errAlbumNotFound):
		writeError(w, http.StatusNotFound, "álbum não encontrado")
	case errors.Is(err, errForbidden):
		writeError(w, http.StatusForbidden, "acesso negado")
	default:
		writeError(w, http.StatusInternalServerError, "erro interno")
	}
}

func readImageForm(w http.ResponseWriter, r *http.Request) (data []byte, contentType, ext string, err error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFileSize+1024)
	if parseErr := r.ParseMultipartForm(maxFileSize); parseErr != nil {
		var mbe *http.MaxBytesError
		if errors.As(parseErr, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "arquivo muito grande (máximo 10 MB)")
		} else {
			writeError(w, http.StatusBadRequest, "erro ao processar formulário")
		}
		return nil, "", "", parseErr
	}

	file, _, fileErr := r.FormFile("file")
	if fileErr != nil {
		writeError(w, http.StatusBadRequest, "campo 'file' é obrigatório")
		return nil, "", "", fileErr
	}
	defer file.Close()

	data, readErr := io.ReadAll(file)
	if readErr != nil {
		writeError(w, http.StatusBadRequest, "erro ao ler arquivo")
		return nil, "", "", readErr
	}

	contentType = http.DetectContentType(data)
	var ok bool
	ext, ok = allowedTypes[contentType]
	if !ok {
		writeError(w, http.StatusBadRequest, "tipo de arquivo não permitido")
		return nil, "", "", errors.New("unsupported type")
	}
	return data, contentType, ext, nil
}

func parseAlbumID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}
