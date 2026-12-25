package handler

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidarPreco(t *testing.T) {
	validos := map[string]string{"": "0.00", "10": "10.00", "10.5": "10.50", "10,50": "10.50", " 0.99 ": "0.99", "007": "7.00", "100000": "100000.00"}
	for entrada, esperado := range validos {
		if v, err := validarPreco(entrada); err != nil || v != esperado {
			t.Errorf("validarPreco(%q) = %q, %v; esperado %q", entrada, v, err, esperado)
		}
	}
	for _, entrada := range []string{"-1", "+1", "1e5", "NaN", "Infinity", "10.999", "1.000,00", "100000.01", "999999999", "abc", ".5", "0x10"} {
		if v, err := validarPreco(entrada); err == nil {
			t.Errorf("validarPreco(%q) aceitou como %q", entrada, v)
		}
	}
}

func TestValidarEmail(t *testing.T) {
	if e, err := validarEmail("  Ana@Exemplo.COM "); err != nil || e != "ana@exemplo.com" {
		t.Errorf("normalização: %q, %v", e, err)
	}
	for _, s := range []string{"", "ana", "Ana <ana@x.com>", "a@x.com\r\nBcc: b@x.com", "a@x.com, b@x.com", strings.Repeat("a", 250) + "@x.com"} {
		if e, err := validarEmail(s); err == nil {
			t.Errorf("validarEmail(%q) aceitou como %q", s, e)
		}
	}
}

func TestValidarSenha(t *testing.T) {
	for s, ok := range map[string]bool{"12345": false, "123456": true, strings.Repeat("x", 72): true, strings.Repeat("x", 73): false} {
		if (validarSenha(s) == nil) != ok {
			t.Errorf("validarSenha com %d bytes: esperado ok=%v", len(s), ok)
		}
	}
}

func TestLimitador(t *testing.T) {
	l := novoLimitador(2, 50*time.Millisecond)
	if !l.permitir("a") || !l.permitir("a") || l.permitir("a") {
		t.Fatal("deveria permitir exatamente duas tentativas")
	}
	if !l.permitir("b") {
		t.Fatal("chaves diferentes não podem se afetar")
	}
	time.Sleep(60 * time.Millisecond)
	if !l.permitir("a") {
		t.Fatal("deveria liberar depois da janela")
	}
}

// pngDeclarando monta um PNG minúsculo cujo cabeçalho declara o tamanho dado.
func pngDeclarando(largura, altura uint32) []byte {
	ihdr := []byte("IHDR")
	ihdr = binary.BigEndian.AppendUint32(ihdr, largura)
	ihdr = binary.BigEndian.AppendUint32(ihdr, altura)
	ihdr = append(ihdr, 8, 6, 0, 0, 0)
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	b.Write(binary.BigEndian.AppendUint32(nil, 13))
	b.Write(ihdr)
	b.Write(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(ihdr)))
	return b.Bytes()
}

func TestDecodificarImagemRecusaDimensoesAbusivas(t *testing.T) {
	for _, d := range [][2]uint32{{60000, 60000}, {10000, 10000}, {20000, 10}} {
		w := httptest.NewRecorder()
		if _, ok := decodificarImagem(w, pngDeclarando(d[0], d[1])); ok || !strings.Contains(w.Body.String(), "megapixels") {
			t.Errorf("%dx%d deveria ser recusada pelas dimensões, resposta: %s", d[0], d[1], w.Body)
		}
	}
}
