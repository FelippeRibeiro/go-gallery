package image

import (
	"bytes"
	"encoding/binary"
	"image"
)

// orientacaoEXIF lê a tag Orientation (0x0112) de um JPEG. Celulares gravam a
// foto "deitada" e indicam a rotação nessa tag; o decoder do Go a ignora.
// Devolve 1 (sem transformação) quando não há EXIF ou ele é inválido.
func orientacaoEXIF(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 1
		}
		marcador := data[i+1]
		if marcador == 0xFF { // byte de preenchimento
			i++
			continue
		}
		if marcador == 0xDA || marcador == 0xD9 { // início dos dados da imagem / fim
			return 1
		}
		tamanho := int(binary.BigEndian.Uint16(data[i+2:]))
		fim := i + 2 + tamanho
		if tamanho < 2 || fim > len(data) {
			return 1
		}
		segmento := data[i+4 : fim]
		if marcador == 0xE1 && bytes.HasPrefix(segmento, []byte("Exif\x00\x00")) {
			return orientacaoTIFF(segmento[6:])
		}
		i = fim
	}
	return 1
}

// orientacaoTIFF procura a tag Orientation no primeiro IFD do bloco TIFF.
func orientacaoTIFF(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var ordem binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		ordem = binary.LittleEndian
	case "MM":
		ordem = binary.BigEndian
	default:
		return 1
	}
	ifd := int64(ordem.Uint32(tiff[4:]))
	if ifd+2 > int64(len(tiff)) {
		return 1
	}
	entradas := tiff[ifd+2:]
	for n := int(ordem.Uint16(tiff[ifd:])); n > 0 && len(entradas) >= 12; n-- {
		if ordem.Uint16(entradas) == 0x0112 {
			if o := int(ordem.Uint16(entradas[8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
		entradas = entradas[12:]
	}
	return 1
}

// aplicarOrientacao gira/espelha a imagem conforme o valor EXIF (1 a 8).
func aplicarOrientacao(img image.Image, orientacao int) image.Image {
	if orientacao <= 1 || orientacao > 8 {
		return img
	}
	src := paraRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()

	largura, altura := w, h
	if orientacao >= 5 { // 5 a 8 trocam largura e altura
		largura, altura = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, largura, altura))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientacao {
			case 2: // espelhada na horizontal
				dx, dy = w-1-x, y
			case 3: // 180°
				dx, dy = w-1-x, h-1-y
			case 4: // espelhada na vertical
				dx, dy = x, h-1-y
			case 5: // transposta
				dx, dy = y, x
			case 6: // precisa girar 90° no sentido horário
				dx, dy = h-1-y, x
			case 7: // transversa
				dx, dy = h-1-y, w-1-x
			case 8: // precisa girar 90° no sentido anti-horário
				dx, dy = y, w-1-x
			}
			s, d := src.PixOffset(x, y), dst.PixOffset(dx, dy)
			copy(dst.Pix[d:d+4], src.Pix[s:s+4])
		}
	}
	return dst
}
