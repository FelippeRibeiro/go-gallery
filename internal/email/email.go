package email

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/FelippeRibeiro/go-gallery/internal/plataforma"
)

const (
	timeoutConexao = 10 * time.Second
	timeoutEnvio   = 45 * time.Second
)

type Config struct {
	Host string
	Port string
	User string
	Pass string
	From string
}

func loadConfig() Config {
	port := os.Getenv("SMTP_PORT")
	if port == "" {
		port = "587"
	}
	return Config{
		Host: os.Getenv("SMTP_HOST"),
		Port: port,
		User: os.Getenv("SMTP_USER"),
		Pass: os.Getenv("SMTP_PASS"),
		From: os.Getenv("SMTP_FROM"),
	}
}

// Configurado informa se há um servidor SMTP definido.
func Configurado() bool { return loadConfig().Host != "" }

// appURL devolve a URL pública do frontend, sem barra no final.
func appURL() string {
	if u := os.Getenv("APP_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "http://localhost:5173"
}

// LinkConvite monta o link de aceite de um convite.
func LinkConvite(token string) string {
	return appURL() + "/accept-invite?token=" + url.QueryEscape(token)
}

// LinkAcessoPedido é o link mágico que reabre a sessão do pedido do visitante.
func LinkAcessoPedido(token string) string {
	return appURL() + "/acesso/" + url.PathEscape(token)
}

// semControle troca quebras de linha e outros caracteres de controle por
// espaço, para que um texto do usuário não crie cabeçalhos novos.
func semControle(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// endereco valida um endereço de cabeçalho. Quebras de linha são recusadas.
func endereco(s string) (*mail.Address, error) {
	if strings.ContainsFunc(s, unicode.IsControl) {
		return nil, errors.New("endereço de e-mail inválido")
	}
	a, err := mail.ParseAddress(s)
	if err != nil {
		return nil, fmt.Errorf("endereço de e-mail inválido: %w", err)
	}
	return a, nil
}

func buildMsg(from, to *mail.Address, subject, htmlBody string) []byte {
	lines := []string{
		"From: " + from.String(),
		"To: " + to.String(),
		"Subject: " + mime.BEncoding.Encode("UTF-8", semControle(subject)),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		`Content-Type: text/html; charset="UTF-8"`,
		"Content-Transfer-Encoding: 8bit",
		"",
		htmlBody,
	}
	return []byte(strings.Join(lines, "\r\n"))
}

func send(to, subject, htmlBody string) error {
	cfg := loadConfig()
	if cfg.Host == "" {
		return errors.New("SMTP_HOST não configurado")
	}
	remetente, err := endereco(cfg.From)
	if err != nil {
		return fmt.Errorf("SMTP_FROM: %w", err)
	}
	destinatario, err := endereco(to)
	if err != nil {
		return err
	}
	return entregar(cfg, remetente.Address, destinatario.Address, buildMsg(remetente, destinatario, subject, htmlBody))
}

// entregar abre a conexão (TLS direto na porta 465, STARTTLS nas demais quando
// o servidor oferece) e envia a mensagem, com tempo limite.
func entregar(cfg Config, from, to string, msg []byte) error {
	addr := net.JoinHostPort(cfg.Host, cfg.Port)
	tlsCfg := &tls.Config{ServerName: cfg.Host}
	dialer := &net.Dialer{Timeout: timeoutConexao}

	var conn net.Conn
	var err error
	if cfg.Port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("conexão SMTP: %w", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeoutEnvio)); err != nil {
		return err
	}

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return fmt.Errorf("smtp.NewClient: %w", err)
	}
	defer client.Close()

	if cfg.Port != "465" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("STARTTLS: %w", err)
			}
		}
	}
	if cfg.User != "" {
		// PlainAuth se recusa a enviar a senha sem TLS (exceto em localhost).
		if err := client.Auth(smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	if err := client.Mail(from); err != nil {
		return fmt.Errorf("MAIL FROM: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("RCPT TO: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	// A mensagem já foi aceita; falha no QUIT não muda o resultado.
	_ = client.Quit()
	return nil
}

// ─── Modelos ──────────────────────────────────────────────────────────────────

// O html/template escapa os valores conforme o contexto (texto, atributo, URL).
var modelo = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="pt-BR"><head><meta charset="UTF-8"></head>
<body style="font-family:sans-serif;max-width:600px;margin:0 auto;padding:24px;color:#333">
  {{if .CapaURL}}<img src="{{.CapaURL}}" alt="Capa do álbum" style="width:100%;max-height:300px;object-fit:cover;border-radius:8px;margin-bottom:16px">{{end}}
  <h2 style="color:#222">{{.Titulo}}</h2>
  <p>{{.Antes}}{{if .Destaque}} <strong>{{.Destaque}}</strong>{{end}}{{.Depois}}</p>
  <p>{{.Instrucao}}</p>
  <a href="{{.Link}}" style="display:inline-block;background:{{.Cor}};color:{{.CorTexto}};padding:12px 24px;border-radius:6px;text-decoration:none;font-weight:bold">
    {{.Botao}}
  </a>
  <p style="margin-top:24px;font-size:12px;color:#888">{{.Rodape}}</p>
</body></html>`))

type conteudo struct {
	CapaURL, Titulo, Antes, Destaque, Depois, Instrucao, Link, Botao, Rodape string
	Cor, CorTexto                                                            string // preenchidos em enviar, com a identidade da plataforma
}

func montar(c conteudo) (string, error) {
	var buf bytes.Buffer
	if err := modelo.Execute(&buf, c); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func enviar(to, assunto string, c conteudo) error {
	c.Cor, c.CorTexto = plataforma.Atual(context.Background()).CoresBotao()
	body, err := montar(c)
	if err != nil {
		return err
	}
	return send(to, assunto, body)
}

func EnviarConfirmacaoPedido(toEmail, albumTitulo string, downloadURL string) error {
	return enviar(toEmail, "Pedido confirmado: "+albumTitulo, conteudo{
		Titulo:    "Pedido confirmado!",
		Antes:     "Seu pedido de fotos foi confirmado. Álbum:",
		Destaque:  albumTitulo,
		Instrucao: "Clique no botão abaixo para acessar e baixar suas fotos originais:",
		Link:      downloadURL,
		Botao:     "Baixar fotos",
		Rodape:    "Entre com a conta usada na compra para acessar o pedido.",
	})
}

// EnviarAcessoPedido manda ao comprador sem conta o link mágico e o código de
// consulta, para voltar e acessar as fotos sem criar senha.
func EnviarAcessoPedido(toEmail, albumTitulo, token, codigo string) error {
	return enviar(toEmail, "Acesso ao seu pedido: "+albumTitulo, conteudo{
		Titulo:    "Seu pedido foi criado",
		Antes:     "Guarde este e-mail para acessar as fotos do álbum",
		Destaque:  albumTitulo,
		Depois:    " sem precisar de conta.",
		Instrucao: "Clique no botão para abrir seu pedido. Ou, em " + appURL() + "/consulta, informe seu e-mail e o código " + codigo + ".",
		Link:      LinkAcessoPedido(token),
		Botao:     "Acessar meu pedido",
		Rodape:    "Qualquer pessoa com este link ou código acessa o pedido — não o compartilhe. Código: " + codigo,
	})
}

// EnviarAvisoExpiracao avisa o comprador que o álbum vai expirar e que ele deve
// baixar as fotos antes da data.
func EnviarAvisoExpiracao(toEmail, albumTitulo, prazo, link string) error {
	return enviar(toEmail, "Baixe suas fotos antes de "+prazo+": "+albumTitulo, conteudo{
		Titulo:    "Suas fotos vão sair do ar",
		Antes:     "O álbum",
		Destaque:  albumTitulo,
		Depois:    " vai expirar e as fotos serão apagadas.",
		Instrucao: "Baixe suas fotos até " + prazo + ". Depois disso o acesso é encerrado.",
		Link:      link,
		Botao:     "Baixar minhas fotos",
		Rodape:    "Você recebe este aviso porque comprou fotos deste álbum.",
	})
}

func EnviarConviteAlbum(toEmail, albumTitulo, token, capaURL string) error {
	return enviar(toEmail, "Convite para o álbum: "+albumTitulo, conteudo{
		CapaURL:   capaURL,
		Titulo:    "Você foi convidado!",
		Antes:     "Você recebeu um convite para visualizar o álbum",
		Destaque:  albumTitulo,
		Depois:    ".",
		Instrucao: "Clique no botão abaixo para entrar ou criar sua conta e acessar o álbum:",
		Link:      LinkConvite(token),
		Botao:     "Acessar álbum",
		Rodape:    "Este link expira em 7 dias.",
	})
}

func EnviarRedefinicaoSenha(toEmail, token string) error {
	nome := plataforma.Atual(context.Background()).Nome
	return enviar(toEmail, "Redefinição de senha — "+nome, conteudo{
		Titulo:    "Criar uma nova senha",
		Antes:     "Recebemos um pedido para redefinir a senha da sua conta em " + nome + ".",
		Instrucao: "Clique no botão abaixo para escolher uma nova senha:",
		Link:      appURL() + "/reset-password?token=" + url.QueryEscape(token),
		Botao:     "Redefinir senha",
		Rodape:    "O link vale por 30 minutos e só pode ser usado uma vez. Se você não fez este pedido, ignore este e-mail.",
	})
}
