package plataforma

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Tema traduz as duas cores escolhidas pelo administrador para as variáveis CSS
// do site, mantendo o texto legível. Os valores vêm só de números calculados
// aqui: nada digitado no painel chega ao CSS.
type Tema struct {
	Claro     bool
	Variaveis [][2]string // nome sem "--", valor "H S% L%"
}

type cor struct{ r, g, b float64 }

var formatoCor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func lerCor(s string) (cor, error) {
	if !formatoCor.MatchString(s) {
		return cor{}, errors.New("cor inválida — use o formato #RRGGBB")
	}
	n, _ := strconv.ParseUint(s[1:], 16, 32)
	return cor{float64(n>>16) / 255, float64(n>>8&255) / 255, float64(n&255) / 255}, nil
}

func (c cor) luminancia() float64 {
	f := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.r) + 0.7152*f(c.g) + 0.0722*f(c.b)
}

func contraste(a, b cor) float64 {
	x, y := a.luminancia(), b.luminancia()
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}

func (c cor) hsl() (h, s, l float64) {
	hi, lo := math.Max(c.r, math.Max(c.g, c.b)), math.Min(c.r, math.Min(c.g, c.b))
	l = (hi + lo) / 2
	if d := hi - lo; d > 0 {
		s = d / (1 - math.Abs(2*l-1))
		switch hi {
		case c.r:
			h = math.Mod((c.g-c.b)/d+6, 6)
		case c.g:
			h = (c.b-c.r)/d + 2
		default:
			h = (c.r-c.g)/d + 4
		}
	}
	return h * 60, s * 100, l * 100
}

func hsl(h, s, l float64) string {
	return fmt.Sprintf("%.0f %.0f%% %.1f%%", h, math.Max(0, math.Min(100, s)), math.Max(0, math.Min(100, l)))
}

func novoTema(destaque, fundo string) (Tema, error) {
	d, err := lerCor(destaque)
	if err != nil {
		return Tema{}, err
	}
	f, err := lerCor(fundo)
	if err != nil {
		return Tema{}, err
	}
	fh, fs, fl := f.hsl()
	if fl > 25 && fl < 85 {
		return Tema{}, errors.New("cor de fundo: escolha uma bem escura ou bem clara, para o texto ficar legível")
	}
	if contraste(d, f) < 3 {
		return Tema{}, errors.New("a cor de destaque quase não aparece sobre o fundo — escolha uma com mais contraste")
	}
	t := Tema{Claro: fl >= 85}
	// passo afasta do fundo: clareia no tema escuro, escurece no claro.
	fs = math.Min(fs, 30)
	passo := func(n float64) string {
		if t.Claro {
			return hsl(fh, fs, fl-n)
		}
		return hsl(fh, fs, fl+n)
	}
	dh, ds, dl := d.hsl()
	texto, suave, contorno := hsl(38, 22, 92), hsl(34, 9, 67), passo(33)
	estados := map[string][2]string{
		"destructive": {"8 78% 70%", "8 40% 9%"}, "success": {"142 34% 63%", "142 40% 8%"}, "warning": {"40 68% 64%", "36 50% 9%"},
	}
	cartao, secundaria, realce, borda := passo(3), passo(7), passo(10), passo(13)
	if t.Claro {
		texto, suave, contorno = hsl(fh, 12, 12), hsl(fh, 8, 36), passo(42)
		cartao, secundaria, realce, borda = hsl(fh, fs, math.Min(100, fl+3)), passo(4), passo(7), passo(13)
		estados = map[string][2]string{
			"destructive": {"8 70% 40%", "0 0% 100%"}, "success": {"142 60% 27%", "0 0% 100%"}, "warning": {"32 90% 32%", "0 0% 100%"},
		}
	}
	sobreDestaque := hsl(dh, math.Min(ds, 40), 8)
	if branco := (cor{1, 1, 1}); contraste(d, branco) > contraste(d, cor{0.05, 0.05, 0.05}) {
		sobreDestaque = "0 0% 100%"
	}
	add := func(nome, valor string) { t.Variaveis = append(t.Variaveis, [2]string{nome, valor}) }
	add("background", hsl(fh, fs, fl))
	for _, n := range []string{"foreground", "card-foreground", "popover-foreground", "secondary-foreground", "accent-foreground"} {
		add(n, texto)
	}
	add("card", cartao)
	add("popover", cartao)
	add("primary", hsl(dh, ds, dl))
	add("primary-foreground", sobreDestaque)
	add("ring", hsl(dh, ds, dl))
	add("secondary", secundaria)
	add("muted", secundaria)
	add("muted-foreground", suave)
	add("accent", realce)
	add("border", borda)
	add("input", contorno)
	for _, n := range []string{"destructive", "success", "warning"} {
		add(n, estados[n][0])
		add(n+"-foreground", estados[n][1])
	}
	return t, nil
}

// Tema da configuração. Uma cor inválida no banco cai no tema padrão.
func (c Config) Tema() Tema {
	t, err := novoTema(c.CorDestaque, c.CorFundo)
	if err != nil {
		p := Padrao()
		t, _ = novoTema(p.CorDestaque, p.CorFundo)
	}
	return t
}

// CSS devolve as declarações para o bloco :root.
func (t Tema) CSS() string {
	var b strings.Builder
	esquema := "dark"
	if t.Claro {
		esquema = "light"
	}
	b.WriteString("color-scheme:" + esquema + ";")
	for _, v := range t.Variaveis {
		b.WriteString("--" + v[0] + ":" + v[1] + ";")
	}
	return b.String()
}

// CoresBotao devolve o fundo e o texto de um botão, em hexadecimal, para os e-mails.
func (c Config) CoresBotao() (fundo, texto string) {
	d, err := lerCor(c.CorDestaque)
	if err != nil {
		c.CorDestaque = Padrao().CorDestaque
		d, _ = lerCor(c.CorDestaque)
	}
	if contraste(d, cor{1, 1, 1}) >= 4.5 {
		return c.CorDestaque, "#ffffff"
	}
	return c.CorDestaque, "#111111"
}
