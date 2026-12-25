package image

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// fotoSintetica gera uma imagem com gradientes e textura, parecida o bastante
// com uma foto para medir tempo e tamanho de JPEG.
func fotoSintetica(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			t := 25*math.Sin(fx*60+fy*20) + 15*math.Sin(fy*140)
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(60 + 120*fx + t),
				G: uint8(70 + 100*fy + t),
				B: uint8(120 - 60*fx + t/2),
				A: 255,
			})
		}
	}
	return img
}

func BenchmarkGeneratePreview(b *testing.B) {
	img := fotoSintetica(4000, 3000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := GeneratePreview(img, "")
		if err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(out)), "jpeg_bytes")
	}
}

func BenchmarkApplyWatermark480(b *testing.B) {
	img := fotoSintetica(480, 360)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ApplyWatermark(img, PreviewWatermarkText)
	}
}

func BenchmarkApplyWatermark800(b *testing.B) {
	img := fotoSintetica(800, 600)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ApplyWatermark(img, PreviewWatermarkText)
	}
}
