package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Validação e normalização dos dados recebidos pela API.

const (
	maxCorpoJSON    = 1 << 20 // 1 MB
	maxNomeLen      = 120
	maxTituloLen    = 120
	maxDescricaoLen = 2000
	maxBioLen       = 500
	maxEmailLen     = 254
	maxSenhaBytes   = 72 // limite do bcrypt

	maxPrecoCentavos = 100_000_00 // R$ 100.000,00
)

// lerJSON decodifica o corpo com limite de tamanho. Em caso de erro já responde
// ao cliente e devolve false.
func lerJSON(w http.ResponseWriter, r *http.Request, destino any) bool {
	corpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCorpoJSON))
	// O Postgres não aceita o caractere nulo em texto: recusa aqui, em vez de
	// deixar cada consulta falhar com erro 500.
	if err != nil || bytes.Contains(corpo, []byte(`\u0000`)) || json.Unmarshal(corpo, destino) != nil {
		writeError(w, http.StatusBadRequest, "corpo inválido")
		return false
	}
	return true
}

// normalizarEmail remove espaços e passa para minúsculas.
func normalizarEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// validarEmail normaliza e confere o formato. Só aceita o endereço puro, sem
// nome de exibição ("Ana <ana@x.com>").
func validarEmail(s string) (string, error) {
	e := normalizarEmail(s)
	addr, err := mail.ParseAddress(e)
	if err != nil || addr.Address != e || len(e) > maxEmailLen || strings.ContainsFunc(e, unicode.IsControl) {
		return "", errors.New("e-mail inválido")
	}
	return e, nil
}

func validarSenha(s string) error {
	if utf8.RuneCountInString(s) < minSenhaLen {
		return errors.New(msgSenhaCurta)
	}
	if len(s) > maxSenhaBytes {
		return errors.New("a senha é longa demais (máximo de 72 caracteres)")
	}
	return nil
}

// validarTexto apara espaços e confere tamanho e obrigatoriedade.
func validarTexto(campo, s string, max int, obrigatorio bool) (string, error) {
	s = strings.TrimSpace(s)
	if obrigatorio && s == "" {
		return "", fmt.Errorf("%s é obrigatório", campo)
	}
	if utf8.RuneCountInString(s) > max {
		return "", fmt.Errorf("%s deve ter no máximo %d caracteres", campo, max)
	}
	if strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("%s contém caracteres inválidos", campo)
	}
	return s, nil
}

var formatoPreco = regexp.MustCompile(`^[0-9]{1,8}([.,][0-9]{1,2})?$`)

// validarPreco aceita "10", "10.5" ou "10,50" e devolve sempre "10.50". O valor
// nunca passa por float. Vazio equivale a zero.
func validarPreco(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "0.00", nil
	}
	if !formatoPreco.MatchString(s) {
		return "", errors.New("preço inválido — use um valor positivo com até duas casas decimais")
	}
	inteiro, fracao, _ := strings.Cut(strings.Replace(s, ",", ".", 1), ".")
	centavos, err := strconv.ParseInt(inteiro+(fracao + "00")[:2], 10, 64)
	if err != nil {
		return "", errors.New("preço inválido")
	}
	if centavos > maxPrecoCentavos {
		return "", errors.New("preço acima do máximo permitido (R$ 100.000,00)")
	}
	return fmt.Sprintf("%d.%02d", centavos/100, centavos%100), nil
}

func validarDataEvento(s string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, errors.New("data_evento inválida, use o formato AAAA-MM-DD")
	}
	if d.Year() < 1900 || d.After(time.Now().AddDate(10, 0, 0)) {
		return time.Time{}, errors.New("data_evento fora do intervalo permitido")
	}
	return d, nil
}

// limitador conta tentativas por chave numa janela de tempo. Em memória, como o
// limite de login: serve para uma única instância do servidor.
type limitador struct {
	max    int
	janela time.Duration

	mu         sync.Mutex
	tentativas map[string][]time.Time
	varredura  time.Time
}

func novoLimitador(max int, janela time.Duration) *limitador {
	return &limitador{max: max, janela: janela, tentativas: map[string][]time.Time{}, varredura: time.Now()}
}

// permitir registra uma tentativa e informa se ela está dentro do limite.
func (l *limitador) permitir(chave string) bool {
	agora := time.Now()
	corte := agora.Add(-l.janela)
	l.mu.Lock()
	defer l.mu.Unlock()
	if agora.Sub(l.varredura) > l.janela {
		for k, ts := range l.tentativas {
			if ts[len(ts)-1].Before(corte) {
				delete(l.tentativas, k)
			}
		}
		l.varredura = agora
	}
	ts := l.tentativas[chave]
	for len(ts) > 0 && ts[0].Before(corte) {
		ts = ts[1:]
	}
	if len(ts) >= l.max {
		l.tentativas[chave] = ts
		return false
	}
	l.tentativas[chave] = append(ts, agora)
	return true
}

func (l *limitador) limpar(chave string) {
	l.mu.Lock()
	delete(l.tentativas, chave)
	l.mu.Unlock()
}

const msgMuitasTentativas = "muitas tentativas — tente novamente em alguns minutos"

var (
	limiteCadastro      = novoLimitador(20, time.Hour)
	limiteConsultaConv  = novoLimitador(60, 15*time.Minute)
	limiteAceiteIP      = novoLimitador(30, 15*time.Minute)
	limiteAceiteConvite = novoLimitador(10, 15*time.Minute)
	limiteEsqueciIP     = novoLimitador(10, 15*time.Minute)
	limiteEsqueciEmail  = novoLimitador(3, 15*time.Minute)
	limiteRedefinir     = novoLimitador(20, 15*time.Minute)
	limiteTrocaSenha    = novoLimitador(10, 15*time.Minute)
	limiteConvites      = novoLimitador(100, time.Hour)
	limitePlano         = novoLimitador(20, time.Hour)
)
