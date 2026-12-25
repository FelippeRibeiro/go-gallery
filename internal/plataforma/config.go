// Package plataforma guarda o que o administrador ajusta no painel: o modo de uso
// (SaaS ou produto de uma pessoa só), a identidade visual, os textos, os planos e
// quem tem direito a quê. Segredos (tokens, senhas) não ficam aqui, só no ambiente.
package plataforma

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
)

const (
	// ModoSaaS: vários fotógrafos, cada um recebe na própria conta do Mercado
	// Pago, e a plataforma retém a comissão. Há planos e limites.
	ModoSaaS = "saas"
	// ModoUnico: um negócio só. Tudo é recebido na conta da plataforma, sem
	// comissão, planos nem limites, e o cadastro público cria apenas clientes.
	ModoUnico = "unico"
)

// Plano define os limites e a comissão. A comissão de cada venda é
// TaxaFixa + TaxaPercentual do total.
type Plano struct {
	MaxAlbuns       int64 `json:"max_albuns"`       // 0 = sem limite
	ArmazenamentoMB int64 `json:"armazenamento_mb"` // 0 = sem limite
	TaxaFixa        int64 `json:"taxa_fixa"`        // centavos por venda
	TaxaPercentual  int64 `json:"taxa_percentual"`  // centésimos de porcento (250 = 2,5%)
}

type Config struct {
	Modo string `json:"modo"`

	Nome         string `json:"nome"`
	Descricao    string `json:"descricao"` // busca do Google e prévia de links
	EmailContato string `json:"email_contato"`
	Logo         string `json:"logo"` // key no armazenamento

	CorDestaque string `json:"cor_destaque"`
	CorFundo    string `json:"cor_fundo"`

	TituloInicio string `json:"titulo_inicio"`
	TextoInicio  string `json:"texto_inicio"`
	TextoLogin   string `json:"texto_login"`
	Rodape       string `json:"rodape"`
	Termos       string `json:"termos"`
	Privacidade  string `json:"privacidade"`

	CadastroClientes   bool `json:"cadastro_clientes"`
	CadastroFotografos bool `json:"cadastro_fotografos"` // só vale no modo SaaS
	BuscaFacial        bool `json:"busca_facial"`

	Gratis       Plano `json:"gratis"`
	Premium      Plano `json:"premium"`
	PremiumPreco int64 `json:"premium_preco"` // centavos por mês; 0 = plano não é vendido
}

// Padrao é a configuração de uma instalação nova.
func Padrao() Config {
	return Config{
		Modo:               ModoSaaS,
		Nome:               "Go Gallery",
		Descricao:          "Encontre as fotos do seu evento, veja álbuns de fotógrafos e compre as imagens em alta resolução.",
		CorDestaque:        "#e3a53c",
		CorFundo:           "#141310",
		TituloInicio:       "Encontre as fotos do seu evento",
		TextoInicio:        "Procure pelo nome do evento ou do fotógrafo, escolha suas fotos e baixe em alta resolução depois da compra.",
		TextoLogin:         "Acesse seus álbuns, pedidos e downloads.",
		CadastroClientes:   true,
		CadastroFotografos: true,
		BuscaFacial:        true,
		Gratis:             Plano{MaxAlbuns: 1, ArmazenamentoMB: 2 * 1024, TaxaFixa: 200},
		Premium:            Plano{MaxAlbuns: 0, ArmazenamentoMB: 100 * 1024, TaxaFixa: 50},
		PremiumPreco:       4990,
	}
}

// SaaS informa se a plataforma atende vários fotógrafos.
func (c Config) SaaS() bool { return c.Modo == ModoSaaS }

const (
	maxTextoCurto = 120
	maxTextoMedio = 500
	maxTextoLongo = 40_000
	maxReais      = 10_000_00
)

// Validar normaliza os textos e confere os valores. O erro pode ser mostrado ao usuário.
func (c *Config) Validar() error {
	if c.Modo != ModoSaaS && c.Modo != ModoUnico {
		return errors.New("modo inválido")
	}
	for _, t := range []struct {
		nome        string
		valor       *string
		max         int
		obrigatorio bool
		linhas      bool
	}{
		{"nome", &c.Nome, 40, true, false},
		{"descrição", &c.Descricao, 300, false, false},
		{"e-mail de contato", &c.EmailContato, 254, false, false},
		{"título da página inicial", &c.TituloInicio, maxTextoCurto, true, false},
		{"texto da página inicial", &c.TextoInicio, maxTextoMedio, false, true},
		{"texto do login", &c.TextoLogin, maxTextoMedio, false, true},
		{"rodapé", &c.Rodape, maxTextoMedio, false, true},
		{"termos de uso", &c.Termos, maxTextoLongo, false, true},
		{"política de privacidade", &c.Privacidade, maxTextoLongo, false, true},
	} {
		v := strings.TrimSpace(strings.ReplaceAll(*t.valor, "\r\n", "\n"))
		if t.obrigatorio && v == "" {
			return fmt.Errorf("%s: preencha o campo", t.nome)
		}
		if utf8.RuneCountInString(v) > t.max {
			return fmt.Errorf("%s: no máximo %d caracteres", t.nome, t.max)
		}
		if strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) && (r != '\n' && r != '\t' || !t.linhas) }) {
			return fmt.Errorf("%s: há caracteres inválidos", t.nome)
		}
		*t.valor = v
	}
	if c.EmailContato != "" {
		if a, err := mail.ParseAddress(c.EmailContato); err != nil || a.Address != c.EmailContato {
			return errors.New("e-mail de contato inválido")
		}
	}
	if _, err := novoTema(c.CorDestaque, c.CorFundo); err != nil {
		return err
	}
	for nome, p := range map[string]Plano{"gratuito": c.Gratis, "premium": c.Premium} {
		if p.MaxAlbuns < 0 || p.MaxAlbuns > 1_000_000 || p.ArmazenamentoMB < 0 || p.ArmazenamentoMB > 1<<30 {
			return fmt.Errorf("plano %s: limite inválido", nome)
		}
		if p.TaxaFixa < 0 || p.TaxaFixa > maxReais {
			return fmt.Errorf("plano %s: taxa fixa inválida", nome)
		}
		if p.TaxaPercentual < 0 || p.TaxaPercentual > 5000 {
			return fmt.Errorf("plano %s: a taxa percentual vai de 0%% a 50%%", nome)
		}
	}
	if c.PremiumPreco < 0 || c.PremiumPreco > maxReais {
		return errors.New("mensalidade inválida")
	}
	return nil
}

// ─── Leitura e gravação ───────────────────────────────────────────────────────

// validadeCache limita por quanto tempo outra instância do servidor ainda usa a
// configuração anterior; nesta, salvar vale na hora.
const validadeCache = 10 * time.Second

var cache struct {
	sync.Mutex
	cfg   Config
	lida  time.Time
	valor bool
}

// Atual devolve a configuração em vigor. Com o banco fora do ar, vale a última lida.
func Atual(ctx context.Context) Config {
	cache.Lock()
	defer cache.Unlock()
	if cache.valor && time.Since(cache.lida) < validadeCache {
		return cache.cfg
	}
	cfg, err := ler(ctx, db.GetDB())
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[WARN] configuração da plataforma não lida: %v", err)
		}
		if cache.valor {
			return cache.cfg
		}
		return Padrao()
	}
	cache.cfg, cache.lida, cache.valor = cfg, time.Now(), true
	return cfg
}

type consultor interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func ler(ctx context.Context, q consultor) (Config, error) {
	cfg := Padrao()
	if q == (*sql.DB)(nil) {
		return cfg, nil // servidor sem banco: só em testes
	}
	var dados []byte
	err := q.QueryRowContext(ctx, `SELECT dados FROM configuracao WHERE id = 1`).Scan(&dados)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	return cfg, json.Unmarshal(dados, &cfg)
}

// Alterar aplica alteracao (JSON com os campos a mudar) sobre a configuração
// atual, valida e grava. Um campo desconhecido é recusado, para um erro de
// digitação não parecer salvo.
func Alterar(ctx context.Context, alteracao []byte) (antes, depois Config, err error) {
	return modificar(ctx, func(c *Config) error {
		logo := c.Logo
		d := json.NewDecoder(bytes.NewReader(alteracao))
		d.DisallowUnknownFields()
		if err := d.Decode(c); err != nil {
			return errors.New("configuração inválida")
		}
		c.Logo = logo // só muda pelo envio de imagem
		return nil
	})
}

// DefinirLogo troca a key do logotipo ("" remove).
func DefinirLogo(ctx context.Context, key string) (antes, depois Config, err error) {
	return modificar(ctx, func(c *Config) error { c.Logo = key; return nil })
}

// ErroValidacao é um problema nos dados enviados; o texto pode ir para a tela.
type ErroValidacao struct{ error }

func modificar(ctx context.Context, fn func(*Config) error) (antes, depois Config, err error) {
	tx, err := db.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return antes, depois, err
	}
	defer tx.Rollback() //nolint:errcheck // sem efeito após o commit
	if _, err = tx.ExecContext(ctx, `INSERT INTO configuracao (id) VALUES (1) ON CONFLICT DO NOTHING`); err != nil {
		return antes, depois, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT 1 FROM configuracao WHERE id = 1 FOR UPDATE`); err != nil {
		return antes, depois, err
	}
	if antes, err = ler(ctx, tx); err != nil {
		return antes, depois, err
	}
	depois = antes
	if err = fn(&depois); err != nil {
		return antes, depois, ErroValidacao{err}
	}
	if err = depois.Validar(); err != nil {
		return antes, depois, ErroValidacao{err}
	}
	dados, err := json.Marshal(depois)
	if err != nil {
		return antes, depois, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE configuracao SET dados = $1, atualizado_em = NOW() WHERE id = 1`, dados); err != nil {
		return antes, depois, err
	}
	if err = tx.Commit(); err != nil {
		return antes, depois, err
	}
	cache.Lock()
	cache.cfg, cache.lida, cache.valor = depois, time.Now(), true
	cache.Unlock()
	return antes, depois, nil
}
