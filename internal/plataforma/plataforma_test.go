package plataforma

import (
	"strings"
	"testing"
	"time"
)

func TestTaxaNuncaPassaDaMetade(t *testing.T) {
	p := Plano{TaxaFixa: 200, TaxaPercentual: 250}
	for total, esperado := range map[int64]int64{0: 0, 1: 0, 100: 50, 400: 200, 1000: 225, 10000: 450} {
		if v := p.Taxa(total); v != esperado {
			t.Errorf("taxa de %d = %d, esperado %d", total, v, esperado)
		}
	}
}

func TestTemaLegivelESoComNumeros(t *testing.T) {
	for _, c := range [][2]string{{"#92bfd8", "#131110"}, {"#7c2d12", "#ffffff"}, {"#ffcc00", "#000000"}, {"#1d4ed8", "#f5f5f0"}} {
		tema, err := novoTema(c[0], c[1])
		if err != nil {
			t.Errorf("%v: %v", c, err)
		}
		if css := tema.CSS(); strings.ContainsAny(css, "<>{}\"'\\") || strings.Contains(css, "NaN") {
			t.Errorf("%v: %s", c, css)
		}
	}
	for _, c := range [][2]string{{"red", "#000000"}, {"#fff", "#000000"}, {"#111111", "#000000"}, {"#ffffff", "#777777"}} {
		if _, err := novoTema(c[0], c[1]); err == nil {
			t.Errorf("%v aceito", c)
		}
	}
}

func TestValidadeDaAssinatura(t *testing.T) {
	agora := time.Now()
	if v := (EstadoAssinatura{Status: "authorized"}).validade(agora, false); !v.Equal(agora.Add(carenciaInicial)) {
		t.Errorf("primeira carência: %v", v)
	}
	// Assinar de novo com um cartão que não paga não renova o plano.
	if v := (EstadoAssinatura{Status: "authorized"}).validade(agora, true); !v.IsZero() {
		t.Errorf("segunda carência: %v", v)
	}
	if v := (EstadoAssinatura{Status: "pending"}).validade(agora, false); !v.IsZero() {
		t.Errorf("pendente: %v", v)
	}
	if v := (EstadoAssinatura{Status: "cancelled", UltimaCobranca: agora}).validade(agora, true); !v.Equal(agora.AddDate(0, 1, 0)) {
		t.Errorf("cancelada: %v", v)
	}
}

func TestCofre(t *testing.T) {
	t.Setenv("JWT_SECRET", "a")
	c, err := cifrar("token")
	if err != nil {
		t.Fatal(err)
	}
	if s, err := decifrar(c); err != nil || s != "token" {
		t.Fatalf("%q %v", s, err)
	}
	t.Setenv("JWT_SECRET", "b")
	if _, err := decifrar(c); err == nil {
		t.Error("decifrou com outra chave")
	}
}
