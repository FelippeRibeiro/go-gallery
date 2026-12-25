package image

import (
	"bytes"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"runtime"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// Decode reduz imagens maiores que isto. Cobre o maior derivado
	// gerado pelos handlers (capa com 1200px de largura; avatar de 300px).
	decodeMaxWidth = 1200
	decodeMinLado  = 600
)

// vagas limita quantas imagens são processadas ao mesmo tempo: uma foto de
// 12 MP ocupa dezenas de MB descomprimida, e uploads em paralelo esgotariam a
// memória. Nunca é adquirida de forma aninhada.
var vagas = make(chan struct{}, max(1, min(runtime.GOMAXPROCS(0), 4)))

func ocuparVaga() (liberar func()) {
	vagas <- struct{}{}
	return func() { <-vagas }
}

// Decode decodifica a imagem já na orientação correta (EXIF) e, se for grande,
// reduzida a um tamanho suficiente para gerar preview, capa e avatar. Assim o
// bitmap em resolução total só existe aqui dentro, sob o limite de vagas — as
// dimensões devolvidas NÃO são as do arquivo original.
func Decode(data []byte) (image.Image, string, error) {
	defer ocuparVaga()()

	img, formato, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, formato, err
	}
	orientacao := 1
	if formato == "jpeg" {
		orientacao = orientacaoEXIF(data)
	}

	b := img.Bounds()
	largura, altura := b.Dx(), b.Dy()
	if orientacao >= 5 {
		largura, altura = altura, largura
	}
	if menor := min(largura, altura); largura > decodeMaxWidth && menor > decodeMinLado {
		escala := max(decodeMaxWidth/float64(largura), decodeMinLado/float64(menor))
		img = redimensionar(img, b, int(float64(b.Dx())*escala), int(float64(b.Dy())*escala))
	}
	return aplicarOrientacao(img, orientacao), formato, nil
}

func Resize(img image.Image, maxWidth int) image.Image {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	if width <= maxWidth {
		return img
	}
	return redimensionar(img, bounds, maxWidth, height*maxWidth/width)
}

// redimensionar escala o recorte sr da imagem para w×h.
func redimensionar(img image.Image, sr image.Rectangle, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, max(1, w), max(1, h)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, sr, draw.Src, nil)
	return dst
}

// paraRGBA devolve a imagem como RGBA com origem em (0,0), sem copiar se já for.
func paraRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok && rgba.Rect.Min == (image.Point{}) {
		return rgba
	}
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	return rgba
}

func ResizeSquare(img image.Image, size int) image.Image {
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	x0 := b.Min.X + (b.Dx()-side)/2
	y0 := b.Min.Y + (b.Dy()-side)/2
	return redimensionar(img, image.Rect(x0, y0, x0+side, y0+side), size, size)
}

func GenerateAvatar(img image.Image) ([]byte, error) {
	defer ocuparVaga()()
	return codificarJPEG(ResizeSquare(img, 300), 80)
}

// GeneratePreview gera o preview com marca d'água. texto é o texto da marca
// (o nome da plataforma); vazio cai no padrão PreviewWatermarkText.
func GeneratePreview(img image.Image, texto string) ([]byte, error) {
	defer ocuparVaga()()

	if texto == "" {
		texto = PreviewWatermarkText
	}
	reduzida := Resize(img, PreviewMaxWidth)
	if reduzida == img {
		// Resize não copiou: a marca não pode ser desenhada na imagem do chamador.
		return codificarJPEG(ApplyWatermark(img, texto), PreviewJPEGQuality)
	}
	rgba := paraRGBA(reduzida)
	desenharMarca(rgba, texto)
	return codificarJPEG(rgba, PreviewJPEGQuality)
}

func codificarJPEG(img image.Image, qualidade int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: qualidade}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
