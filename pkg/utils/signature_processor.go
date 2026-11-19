package utils

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // Mendaftarkan decoder JPEG/JPG
	"image/png"
	"io"
)

// ProcessTransparentSignature membaca gambar tanda tangan (PNG atau JPEG) dari src,
// menghapus latar belakang putih/kertas hingga 100% transparan, menghaluskan goresan tinta
// hitam (anti-aliasing), lalu meng-encode hasilnya sebagai PNG transparan ke dst.
func ProcessTransparentSignature(src io.Reader, dst io.Writer) error {
	if src == nil || dst == nil {
		return fmt.Errorf("source atau destination tidak boleh nil")
	}

	img, _, err := image.Decode(src)
	if err != nil {
		return fmt.Errorf("gagal decode format gambar tanda tangan: %w", err)
	}

	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	if width <= 0 || height <= 0 {
		return fmt.Errorf("dimensi gambar tidak valid (%dx%d)", width, height)
	}

	outImg := image.NewNRGBA(image.Rect(0, 0, width, height))

	// Konversi piksel:
	// Tanda tangan kertas adalah goresan gelap di atas background putih/abu-abu terang.
	// Jika luminance mendekati putih (lum >= 220), jadikan alpha 0 (transparan).
	// Jika luminance gelap (lum <= 90), jadikan goresan tinta hitam pekat (#111827).
	// Di antara 90 dan 220, terapkan transisi alpha halus (antialiasing) agar goresan tidak bergerigi.
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := img.At(x, y)
			r, g, b, a := c.RGBA()

			// Jika piksel aslinya sudah transparan penuh, pertahankan
			if a == 0 {
				outImg.Set(x-bounds.Min.X, y-bounds.Min.Y, color.NRGBA{0, 0, 0, 0})
				continue
			}

			// Hitung greyscale / luminance standar ITU-R BT.601 (0..255)
			r8 := float64(r >> 8)
			g8 := float64(g >> 8)
			b8 := float64(b >> 8)
			lum := 0.299*r8 + 0.587*g8 + 0.114*b8

			if lum >= 220 {
				// Background kertas putih -> 100% transparan
				outImg.Set(x-bounds.Min.X, y-bounds.Min.Y, color.NRGBA{0, 0, 0, 0})
			} else if lum <= 90 {
				// Tinta hitam pekat resmi
				outImg.Set(x-bounds.Min.X, y-bounds.Min.Y, color.NRGBA{17, 24, 39, 255})
			} else {
				// Transisi alpha halus (antialiasing)
				factor := (220.0 - lum) / (220.0 - 90.0)
				alpha := uint8(factor * 255.0)
				outImg.Set(x-bounds.Min.X, y-bounds.Min.Y, color.NRGBA{17, 24, 39, alpha})
			}
		}
	}

	if err := png.Encode(dst, outImg); err != nil {
		return fmt.Errorf("gagal encode gambar tanda tangan ke PNG: %w", err)
	}

	return nil
}
