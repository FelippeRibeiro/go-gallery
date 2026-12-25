package payment

import (
	"fmt"
	"math/big"
	"strings"
)

// Centavos é um valor em dinheiro como inteiro. No JSON do Mercado Pago vira um
// número decimal (12.34), sem passar por float.
type Centavos int64

// String devolve o formato usado no banco (NUMERIC): "12.34".
func (c Centavos) String() string {
	sinal := ""
	if c < 0 {
		sinal, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sinal, c/100, c%100)
}

// ParaCentavos converte um decimal ("12.34", "10", "1e2") em centavos,
// arredondando a terceira casa (meio para cima, em módulo).
func ParaCentavos(s string) (Centavos, error) {
	s = strings.TrimSpace(s)
	// O limite evita expoentes absurdos ("1e999999999") vindos de fora.
	if s == "" || len(s) > 32 || strings.ContainsAny(s, "/_xXpPbBoO") {
		return 0, fmt.Errorf("valor inválido: %.40q", s)
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 && len(s)-i > 4 {
		return 0, fmt.Errorf("valor inválido: %.40q", s)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, fmt.Errorf("valor inválido: %.40q", s)
	}
	negativo := r.Sign() < 0
	r.Abs(r).Mul(r, big.NewRat(100, 1)).Add(r, big.NewRat(1, 2))
	n := new(big.Int).Quo(r.Num(), r.Denom())
	if !n.IsInt64() {
		return 0, fmt.Errorf("valor fora do limite: %.40q", s)
	}
	c := Centavos(n.Int64())
	if negativo {
		c = -c
	}
	return c, nil
}

func (c Centavos) MarshalJSON() ([]byte, error) { return []byte(c.String()), nil }

func (c *Centavos) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "" {
		*c = 0
		return nil
	}
	v, err := ParaCentavos(s)
	if err != nil {
		return err
	}
	*c = v
	return nil
}
