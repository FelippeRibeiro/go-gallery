package email

import (
	"net/mail"
	"strings"
	"testing"
)

func TestModeloEscapaTituloDoAlbum(t *testing.T) {
	html, err := montar(conteudo{Destaque: `<script>alert(1)</script>`, Link: `javascript:alert(1)`, CapaURL: `x" onerror="alert(1)`})
	if err != nil {
		t.Fatal(err)
	}
	for _, proibido := range []string{"<script>", "javascript:alert", `" onerror="`} {
		if strings.Contains(html, proibido) {
			t.Errorf("HTML contém %q sem escape:\n%s", proibido, html)
		}
	}
}

func TestAssuntoNaoCriaCabecalho(t *testing.T) {
	de, para := &mail.Address{Address: "a@x.com"}, &mail.Address{Address: "b@x.com"}
	msg := buildMsg(de, para, "Convite\r\nBcc: vitima@x.com", "corpo")
	m, err := mail.ReadMessage(strings.NewReader(string(msg)))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Bcc") != "" {
		t.Fatal("o assunto injetou um cabeçalho Bcc")
	}
}

func TestEnderecoRecusaQuebraDeLinha(t *testing.T) {
	for _, s := range []string{"a@x.com\r\nBcc: v@x.com", "a@x.com\n", "sem-arroba"} {
		if _, err := endereco(s); err == nil {
			t.Errorf("endereco(%q) deveria falhar", s)
		}
	}
}
