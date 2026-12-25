package mpfake

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
)

// Gerador mínimo de QR Code (modo byte, correção de erro L, versões 1 a 10),
// suficiente para o copia-e-cola do simulador sem depender de uma biblioteca.

// Codewords totais e de correção por versão no nível L, e a divisão em blocos.
var versoesQR = []struct{ ecPorBloco, blocos1, dados1, blocos2, dados2 int }{
	{7, 1, 19, 0, 0}, {10, 1, 34, 0, 0}, {15, 1, 55, 0, 0}, {20, 1, 80, 0, 0}, {26, 1, 108, 0, 0},
	{18, 2, 68, 0, 0}, {20, 2, 78, 0, 0}, {24, 2, 97, 0, 0}, {30, 2, 116, 0, 0}, {18, 2, 68, 2, 69},
}

var alinhamentoQR = [][]int{{}, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50}}

var expGF, logGF = func() (e [512]byte, l [256]int) {
	x := 1
	for i := 0; i < 255; i++ {
		e[i], e[i+255] = byte(x), byte(x)
		l[x] = i
		if x <<= 1; x > 255 {
			x ^= 0x11d
		}
	}
	return
}()

func mulGF(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return expGF[logGF[a]+logGF[b]]
}

// correcaoRS devolve os n codewords Reed-Solomon dos dados.
func correcaoRS(dados []byte, n int) []byte {
	gerador := []byte{1}
	for i := 0; i < n; i++ {
		prox := make([]byte, len(gerador)+1)
		for j, g := range gerador {
			prox[j] ^= g
			prox[j+1] ^= mulGF(g, expGF[i])
		}
		gerador = prox
	}
	resto := append(append([]byte{}, dados...), make([]byte, n)...)
	for i := range dados {
		if f := resto[i]; f != 0 {
			for j, g := range gerador {
				resto[i+j] ^= mulGF(g, f)
			}
		}
	}
	return resto[len(dados):]
}

type bitsQR struct {
	b []byte
	n int
}

func (w *bitsQR) escrever(v, bits int) {
	for i := bits - 1; i >= 0; i-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		if v>>i&1 == 1 {
			w.b[w.n/8] |= 0x80 >> (w.n % 8)
		}
		w.n++
	}
}

// QRCodePNG gera a imagem PNG do QR Code com o texto.
func QRCodePNG(texto string) ([]byte, error) {
	versao, capacidade := 0, 0
	for i, v := range versoesQR {
		dados := v.blocos1*v.dados1 + v.blocos2*v.dados2
		cabecalho := 2 // modo (4 bits) + tamanho (8 bits) + terminador
		if i+1 >= 10 {
			cabecalho = 3
		}
		if len(texto)+cabecalho <= dados {
			versao, capacidade = i+1, dados
			break
		}
	}
	if versao == 0 {
		return nil, errors.New("texto longo demais para o QR Code")
	}

	w := &bitsQR{}
	w.escrever(4, 4)
	if versao >= 10 {
		w.escrever(len(texto), 16)
	} else {
		w.escrever(len(texto), 8)
	}
	for i := 0; i < len(texto); i++ {
		w.escrever(int(texto[i]), 8)
	}
	w.escrever(0, min(4, capacidade*8-w.n))
	for enche := byte(0xec); len(w.b) < capacidade; enche ^= 0xec ^ 0x11 {
		w.b = append(w.b, enche)
	}

	// Blocos de dados e de correção intercalados.
	v := versoesQR[versao-1]
	var blocos, correcoes [][]byte
	resto := w.b
	for i := 0; i < v.blocos1+v.blocos2; i++ {
		n := v.dados1
		if i >= v.blocos1 {
			n = v.dados2
		}
		blocos = append(blocos, resto[:n])
		correcoes = append(correcoes, correcaoRS(resto[:n], v.ecPorBloco))
		resto = resto[n:]
	}
	var final []byte
	for _, grupo := range [][][]byte{blocos, correcoes} {
		for i := 0; i < len(grupo[len(grupo)-1]); i++ {
			for _, b := range grupo {
				if i < len(b) {
					final = append(final, b[i])
				}
			}
		}
	}

	lado := versao*4 + 17
	escuro, fixo := make([][]bool, lado), make([][]bool, lado)
	for i := range escuro {
		escuro[i], fixo[i] = make([]bool, lado), make([]bool, lado)
	}
	marcar := func(y, x int, v bool) {
		if y >= 0 && x >= 0 && y < lado && x < lado {
			escuro[y][x], fixo[y][x] = v, true
		}
	}
	// Localizadores nos três cantos, com a margem branca.
	for _, c := range [][2]int{{3, 3}, {3, lado - 4}, {lado - 4, 3}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				d := max(abs(dy), abs(dx))
				marcar(c[0]+dy, c[1]+dx, d != 2 && d != 4)
			}
		}
	}
	// Alinhamento.
	pos := alinhamentoQR[versao-1]
	for i, y := range pos {
		for j, x := range pos {
			if (i == 0 && j == 0) || (i == 0 && j == len(pos)-1) || (i == len(pos)-1 && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					marcar(y+dy, x+dx, max(abs(dy), abs(dx)) != 1)
				}
			}
		}
	}
	// Linhas de sincronismo.
	for i := 8; i < lado-8; i++ {
		marcar(6, i, i%2 == 0)
		marcar(i, 6, i%2 == 0)
	}
	// Formato: nível L (01) e máscara 0.
	formato := 1 << 3
	r := formato << 10
	for i := 14; i >= 10; i-- {
		if r>>i&1 == 1 {
			r ^= 0x537 << (i - 10)
		}
	}
	formato = (formato<<10 | r) ^ 0x5412
	for i := 0; i < 15; i++ {
		b := formato>>i&1 == 1
		switch {
		case i < 6:
			marcar(i, 8, b)
		case i < 8:
			marcar(i+1, 8, b)
		case i == 8:
			marcar(8, 7, b)
		default:
			marcar(8, 14-i, b)
		}
		if i < 8 {
			marcar(8, lado-1-i, b)
		} else {
			marcar(lado-15+i, 8, b)
		}
	}
	marcar(lado-8, 8, true)
	// Versão (a partir da 7).
	if versao >= 7 {
		r := versao << 12
		for i := 17; i >= 12; i-- {
			if r>>i&1 == 1 {
				r ^= 0x1f25 << (i - 12)
			}
		}
		info := versao<<12 | r
		for i := 0; i < 18; i++ {
			b := info>>i&1 == 1
			marcar(i/3, lado-11+i%3, b)
			marcar(lado-11+i%3, i/3, b)
		}
	}
	// Dados em zigue-zague, de baixo para cima, com a máscara 0.
	bit := 0
	for col := lado - 1; col > 0; col -= 2 {
		if col == 6 {
			col--
		}
		sobe := (col+1)&2 == 0
		for i := 0; i < lado; i++ {
			y := i
			if sobe {
				y = lado - 1 - i
			}
			for _, x := range []int{col, col - 1} {
				if fixo[y][x] {
					continue
				}
				b := bit < len(final)*8 && final[bit/8]>>(7-bit%8)&1 == 1
				bit++
				escuro[y][x] = b != ((y+x)%2 == 0)
			}
		}
	}

	const escala, margem = 6, 4
	img := image.NewPaletted(image.Rect(0, 0, (lado+2*margem)*escala, (lado+2*margem)*escala), color.Palette{color.White, color.Black})
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			my, mx := y/escala-margem, x/escala-margem
			if my >= 0 && mx >= 0 && my < lado && mx < lado && escuro[my][mx] {
				img.SetColorIndex(x, y, 1)
			}
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

func abs(n int) int { return max(n, -n) }
