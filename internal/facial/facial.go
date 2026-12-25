// Package facial conversa com o serviço local de reconhecimento facial (pasta
// facial/) e mantém os vetores das fotos em dia.
package facial

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
	s3client "github.com/FelippeRibeiro/go-gallery/internal/s3"
)

const (
	dimensoes = 128
	lote      = 20
	intervalo = 30 * time.Second
	maxFoto   = 12 << 20
)

var (
	ErrIndisponivel = errors.New("reconhecimento facial indisponível")
	ErrImagem       = errors.New("imagem ilegível")

	cliente = &http.Client{Timeout: 60 * time.Second}
	aviso   = make(chan struct{}, 1)
)

type Rosto struct {
	Vetor   []float32 `json:"vetor"`
	Largura float64   `json:"largura"`
	Altura  float64   `json:"altura"`
}

func endereco() string { return strings.TrimRight(os.Getenv("FACIAL_URL"), "/") }

// Configurado informa se há um serviço definido em FACIAL_URL.
func Configurado() bool { return endereco() != "" }

// Detectar devolve os rostos da imagem. Nada é guardado pelo serviço.
func Detectar(ctx context.Context, imagem []byte) ([]Rosto, error) {
	if !Configurado() {
		return nil, ErrIndisponivel
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endereco()+"/rostos", bytes.NewReader(imagem))
	if err != nil {
		return nil, err
	}
	resp, err := cliente.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrIndisponivel, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
		return nil, ErrImagem
	default:
		return nil, fmt.Errorf("%w: status %d", ErrIndisponivel, resp.StatusCode)
	}
	var corpo struct {
		Rostos []Rosto `json:"rostos"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&corpo); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrIndisponivel, err)
	}
	for _, r := range corpo.Rostos {
		if len(r.Vetor) != dimensoes {
			return nil, fmt.Errorf("%w: vetor com %d dimensões", ErrIndisponivel, len(r.Vetor))
		}
	}
	return corpo.Rostos, nil
}

// Codificar converte o vetor para o formato do banco.
func Codificar(v []float32) []byte {
	b := make([]byte, 0, len(v)*4)
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
	}
	return b
}

// Semelhanca é o cosseno entre um vetor e outro no formato do banco (ambos têm
// norma 1): perto de 1 para a mesma pessoa, perto de 0 para pessoas diferentes.
func Semelhanca(v []float32, b []byte) float32 {
	if len(b) != len(v)*4 {
		return 0
	}
	var s float32
	for i, x := range v {
		s += x * math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return s
}

// Avisar acorda o indexador sem esperar o próximo intervalo.
func Avisar() {
	select {
	case aviso <- struct{}{}:
	default:
	}
}

// Indexar analisa em segundo plano as fotos novas (e as antigas ainda sem
// análise) até ctx terminar. O estado fica no banco: reiniciar não perde nada.
func Indexar(ctx context.Context) {
	if !Configurado() {
		log.Println("[INFO] FACIAL_URL vazio: a busca por rosto está desligada")
	}
	fora := false
	for {
		n, err := Rodada(ctx, lerOriginal)
		if ctx.Err() != nil {
			return
		}
		switch {
		case err != nil && !fora:
			log.Printf("[WARN] análise de rostos parada, tentando de novo a cada %s: %v", intervalo, err)
		case err == nil && fora:
			log.Println("[INFO] análise de rostos retomada")
		}
		fora = err != nil
		if err == nil && n == lote {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-aviso:
		case <-time.After(intervalo):
		}
	}
}

func lerOriginal(ctx context.Context, key string) ([]byte, error) {
	corpo, _, _, err := s3client.GetObject(ctx, s3client.KeyFromURL(key))
	if err != nil {
		return nil, err
	}
	defer corpo.Close()
	return io.ReadAll(io.LimitReader(corpo, maxFoto))
}

// Rodada apaga os vetores que não devem mais existir e analisa um lote de fotos.
// Devolve quantas processou. Só erros gerais (banco ou serviço fora do ar)
// interrompem; o problema de uma foto fica registrado nela.
func Rodada(ctx context.Context, ler func(ctx context.Context, key string) ([]byte, error)) (int, error) {
	q := db.GetQueries()
	if err := q.LimparRostos(ctx); err != nil {
		return 0, err
	}
	if !Configurado() || !plataforma.Atual(ctx).BuscaFacial {
		return 0, nil
	}
	fotos, err := q.ListarFotosParaIndexar(ctx, lote)
	if err != nil {
		return 0, err
	}
	for i, f := range fotos {
		var rostos []Rosto
		dados, err := ler(ctx, f.UrlAlta)
		if err == nil {
			rostos, err = Detectar(ctx, dados)
		}
		if ctx.Err() != nil {
			return i, ctx.Err()
		}
		if errors.Is(err, ErrIndisponivel) {
			return i, err
		}
		if err != nil {
			log.Printf("[WARN] rostos da foto %d não analisados: %v", f.ID, err)
			if err := q.RegistrarFalhaRostos(ctx, f.ID, errors.Is(err, ErrImagem)); err != nil {
				return i, err
			}
			continue
		}
		vetores := make([][]byte, len(rostos))
		for j, r := range rostos {
			vetores[j] = Codificar(r.Vetor)
		}
		if err := q.GravarRostos(ctx, f.ID, vetores); err != nil {
			return i, err
		}
	}
	return len(fotos), nil
}
