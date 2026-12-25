package mpfake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Com QR_DIR definido grava as imagens, para conferência com um leitor externo.
func TestQRCodePNG(t *testing.T) {
	for _, n := range []int{10, 50, 100, 130, 150, 190, 230, 270} {
		png, err := QRCodePNG(strings.Repeat("Ab3@", 70)[:n])
		if err != nil || len(png) == 0 {
			t.Fatalf("%d bytes: %v", n, err)
		}
		if dir := os.Getenv("QR_DIR"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, "qr"+string(rune('a'+n/30))+".png"), png, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := QRCodePNG(strings.Repeat("x", 300)); err == nil {
		t.Error("texto acima da capacidade deveria falhar")
	}
}
