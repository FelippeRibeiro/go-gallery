package image

import (
	"image"
	"image/color"
	stddraw "image/draw"
	"math"
	"slices"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"
)

// ApplyWatermark devolve uma cópia da imagem coberta pela marca d'água.
func ApplyWatermark(img image.Image, text string) image.Image {
	bounds := img.Bounds()
	rgba := image.NewRGBA(bounds)
	stddraw.Draw(rgba, bounds, img, bounds.Min, stddraw.Src)
	desenharMarca(rgba, text)
	return rgba
}

// desenharMarca aplica a marca d'água na própria imagem recebida.
func desenharMarca(rgba *image.RGBA, text string) {
	bounds := rgba.Bounds()

	face, err := loadFont(float64(bounds.Dx()) / float64(WatermarkFontSizeRatio))
	if err != nil {
		return
	}
	defer face.Close()

	drawer := &font.Drawer{Face: face}

	textWidth := drawer.MeasureString(text).Ceil()
	textHeight := face.Metrics().Height.Ceil()
	descent := face.Metrics().Descent.Ceil()

	// Espaçamento proporcional à largura: a cobertura da marca é a mesma em
	// qualquer resolução de preview. O mínimo evita laço infinito em imagens minúsculas.
	tileW := max(1, textWidth+WatermarkGapX*bounds.Dx()/watermarkLarguraBase)
	tileH := max(1, textHeight+WatermarkGapY*bounds.Dx()/watermarkLarguraBase)

	// RGBA é pré-multiplicado: branco translúcido tem os quatro canais iguais ao
	// alfa. Com canais acima do alfa o ApproxBiLinear estoura e corrompe as cores.
	alfa := uint8(WatermarkAlpha)
	tile := image.NewRGBA(image.Rect(0, 0, tileW, tileH))
	tileDrawer := &font.Drawer{
		Dst:  tile,
		Src:  image.NewUniform(color.RGBA{R: alfa, G: alfa, B: alfa, A: alfa}),
		Face: face,
	}
	tileDrawer.Dot = fixed.P(
		(tileW-textWidth)/2,
		(tileH+textHeight)/2-descent,
	)
	tileDrawer.DrawString(text)

	angle := float64(WatermarkAngle) * math.Pi / 180
	sin, cos := math.Sincos(angle)

	// As repetições só diferem por deslocamento inteiro, então a rotação é feita
	// uma única vez; cada repetição vira uma cópia simples, já recortada na imagem.
	girado := girarTile(tile, sin, cos)
	g := girado.Bounds()

	for y := bounds.Min.Y - bounds.Dy(); y < bounds.Max.Y+bounds.Dy(); y += tileH {
		for x := bounds.Min.X - bounds.Dx(); x < bounds.Max.X+bounds.Dx(); x += tileW {
			stddraw.Draw(rgba, g.Add(image.Pt(x, y)), girado, g.Min, stddraw.Over)
		}
	}
}

// girarTile rotaciona o tile em torno da origem, numa imagem do tamanho exato do resultado.
func girarTile(tile *image.RGBA, sin, cos float64) *image.RGBA {
	w, h := float64(tile.Bounds().Dx()), float64(tile.Bounds().Dy())
	xs := []float64{0, cos * w, -sin * h, cos*w - sin*h}
	ys := []float64{0, sin * w, cos * h, sin*w + cos*h}
	girado := image.NewRGBA(image.Rect(
		int(math.Floor(slices.Min(xs))), int(math.Floor(slices.Min(ys))),
		int(math.Ceil(slices.Max(xs))), int(math.Ceil(slices.Max(ys))),
	))
	draw.ApproxBiLinear.Transform(girado, f64.Aff3{cos, -sin, 0, sin, cos, 0}, tile, tile.Bounds(), draw.Src, nil)
	return girado
}

// fontePadrao é interpretada uma única vez; só a face depende do tamanho.
var fontePadrao = sync.OnceValues(func() (*opentype.Font, error) {
	return opentype.Parse(goregular.TTF)
})

// loadFont cria uma face nova a cada chamada: faces não são seguras para uso concorrente.
func loadFont(size float64) (font.Face, error) {
	ttf, err := fontePadrao()
	if err != nil {
		return nil, err
	}

	return opentype.NewFace(ttf, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}
