package utils

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestProcessTransparentSignature_PNG(t *testing.T) {
	// Buat gambar uji 10x10 berlatar putih dengan goresan hitam di tengah (x=5)
	srcImg := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			if x == 5 {
				srcImg.Set(x, y, color.Black)
			} else {
				srcImg.Set(x, y, color.White)
			}
		}
	}

	var inBuf bytes.Buffer
	if err := png.Encode(&inBuf, srcImg); err != nil {
		t.Fatalf("Gagal encode png uji: %v", err)
	}

	var outBuf bytes.Buffer
	if err := ProcessTransparentSignature(&inBuf, &outBuf); err != nil {
		t.Fatalf("ProcessTransparentSignature gagal: %v", err)
	}

	// Decode hasil dan pastikan background putih jadi alpha=0 dan garis hitam alpha=255
	resImg, err := png.Decode(&outBuf)
	if err != nil {
		t.Fatalf("Gagal decode hasil png: %v", err)
	}

	// 1. Cek piksel background (0,0) harus transparan
	_, _, _, aBg := resImg.At(0, 0).RGBA()
	if aBg != 0 {
		t.Errorf("Piksel background seharusnya transparan penuh (alpha 0), didapat: %d", aBg)
	}

	// 2. Cek piksel garis tanda tangan (5,5) harus solid / terlihat
	_, _, _, aLine := resImg.At(5, 5).RGBA()
	if aLine == 0 {
		t.Errorf("Piksel garis tanda tangan seharusnya pekat/terlihat, didapat alpha: %d", aLine)
	}
}

func TestProcessTransparentSignature_JPEG(t *testing.T) {
	// Uji decoding berkas format JPEG
	srcImg := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			if y == 4 {
				srcImg.Set(x, y, color.Black)
			} else {
				srcImg.Set(x, y, color.White)
			}
		}
	}

	var inBuf bytes.Buffer
	if err := jpeg.Encode(&inBuf, srcImg, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatalf("Gagal encode jpeg uji: %v", err)
	}

	var outBuf bytes.Buffer
	if err := ProcessTransparentSignature(&inBuf, &outBuf); err != nil {
		t.Fatalf("ProcessTransparentSignature gagal untuk input JPEG: %v", err)
	}

	resImg, err := png.Decode(&outBuf)
	if err != nil {
		t.Fatalf("Hasil harus format PNG yang valid: %v", err)
	}

	_, _, _, aBg := resImg.At(0, 0).RGBA()
	if aBg != 0 {
		t.Errorf("Piksel background dari JPEG seharusnya transparan, didapat alpha: %d", aBg)
	}
}

func TestProcessTransparentSignature_NilSafety(t *testing.T) {
	if err := ProcessTransparentSignature(nil, nil); err == nil {
		t.Errorf("Harus mengembalikan error jika reader/writer nil")
	}
}
