package image

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"sync"
	"testing"
)

// jpegComOrientacao gera um JPEG 64×32 com um EXIF mínimo. O canto superior
// esquerdo armazenado é vermelho e o superior direito é verde; o resto é azul.
func jpegComOrientacao(t *testing.T, orientacao uint16, ordem binary.ByteOrder) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, 16, 16), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(48, 0, 64, 16), image.NewUniform(color.RGBA{G: 255, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}

	tiff := []byte("II*\x00")
	if ordem == binary.BigEndian {
		tiff = []byte("MM\x00*")
	}
	u16 := func(v uint16) { b := make([]byte, 2); ordem.PutUint16(b, v); tiff = append(tiff, b...) }
	u32 := func(v uint32) { b := make([]byte, 4); ordem.PutUint32(b, v); tiff = append(tiff, b...) }
	u32(8)      // offset do IFD0
	u16(1)      // uma entrada
	u16(0x0112) // Orientation
	u16(3)      // SHORT
	u32(1)
	u16(orientacao)
	u16(0)
	u32(0)

	payload := append([]byte("Exif\x00\x00"), tiff...)
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(payload)+2))
	out := append([]byte{0xFF, 0xD8}, app1...)
	out = append(out, payload...)
	return append(out, buf.Bytes()[2:]...)
}

func corDominante(c color.Color) string {
	r, g, b, _ := c.RGBA()
	switch {
	case r > g && r > b:
		return "vermelho"
	case g > r && g > b:
		return "verde"
	}
	return "azul"
}

func TestDecodeAplicaOrientacaoEXIF(t *testing.T) {
	// Cantos: SE, SD, IE, ID (superior/inferior, esquerdo/direito).
	const v, g, a = "vermelho", "verde", "azul"
	casos := map[uint16][4]string{
		1: {v, g, a, a},
		2: {g, v, a, a},
		3: {a, a, g, v},
		4: {a, a, v, g},
		5: {v, a, g, a},
		6: {a, v, a, g},
		7: {a, g, a, v},
		8: {g, a, v, a},
		9: {v, g, a, a}, // valor inválido: ignora
	}
	for _, ordem := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for orientacao, esperado := range casos {
			img, _, err := Decode(jpegComOrientacao(t, orientacao, ordem))
			if err != nil {
				t.Fatal(err)
			}
			w, h := img.Bounds().Dx(), img.Bounds().Dy()
			if trocou := h > w; trocou != (orientacao >= 5 && orientacao <= 8) {
				t.Errorf("orientação %d: dimensões %dx%d inesperadas", orientacao, w, h)
			}
			obtido := [4]string{
				corDominante(img.At(5, 5)), corDominante(img.At(w-6, 5)),
				corDominante(img.At(5, h-6)), corDominante(img.At(w-6, h-6)),
			}
			if obtido != esperado {
				t.Errorf("orientação %d (%v): cantos %v, esperado %v", orientacao, ordem, obtido, esperado)
			}
		}
	}
}

func TestOrientacaoEXIFMalformado(t *testing.T) {
	valido := jpegComOrientacao(t, 6, binary.LittleEndian)
	for n := 0; n < 60; n++ {
		orientacaoEXIF(valido[:n]) // não pode entrar em pânico
	}
	ifdInvalido := bytes.Clone(valido)
	copy(ifdInvalido[16:], []byte{0xFF, 0xFF, 0xFF, 0xFF})
	if o := orientacaoEXIF(ifdInvalido); o != 1 {
		t.Errorf("IFD fora dos limites: orientação %d, esperado 1", o)
	}
}

func TestDecodeReduzImagemGrande(t *testing.T) {
	casos := []struct{ w, h, querW, querH int }{
		{2400, 1600, 1200, 800},
		{4000, 1000, 2400, 600}, // panorâmica: preserva o lado menor
		{800, 600, 800, 600},
		{900, 3000, 900, 3000},
	}
	for _, c := range casos {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, c.w, c.h)), nil); err != nil {
			t.Fatal(err)
		}
		img, _, err := Decode(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != c.querW || b.Dy() != c.querH {
			t.Errorf("%dx%d virou %v, esperado %dx%d", c.w, c.h, b.Max, c.querW, c.querH)
		}
	}
}

// A marca é branco translúcido: só pode clarear um fundo escuro, de forma neutra.
func TestMarcaDaguaNaoCorrompeCores(t *testing.T) {
	fundo := image.NewUniform(color.RGBA{R: 200, G: 200, B: 200, A: 255})
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	draw.Draw(img, img.Bounds(), fundo, image.Point{}, draw.Src)

	marcada := ApplyWatermark(img, PreviewWatermarkText).(*image.RGBA)
	cobertos := 0
	for i := 0; i < len(marcada.Pix); i += 4 {
		r, g, b := marcada.Pix[i], marcada.Pix[i+1], marcada.Pix[i+2]
		if r != g || g != b || r < 198 {
			t.Fatalf("pixel corrompido: %d,%d,%d", r, g, b)
		}
		if r > 230 {
			cobertos++
		}
	}
	if pct := cobertos * 100 / (800 * 600); pct < 8 {
		t.Errorf("marca d'água cobre só %d%% da imagem", pct)
	}
	if img.Pix[0] != 200 {
		t.Error("ApplyWatermark alterou a imagem original")
	}
}

func TestProcessamentoConcorrente(t *testing.T) {
	dados := jpegComOrientacao(t, 6, binary.LittleEndian)
	var wg sync.WaitGroup
	for range cap(vagas) * 5 {
		wg.Go(func() {
			img, _, err := Decode(dados)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := GeneratePreview(img, ""); err != nil {
				t.Error(err)
			}
			if _, err := GenerateAvatar(img); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(vagas) != 0 {
		t.Errorf("%d vagas não liberadas", len(vagas))
	}
}
