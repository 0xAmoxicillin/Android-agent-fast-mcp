package aam

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestResizePNGDownscalesAndKeepsSmallImages(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 100, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			source.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	resized, width, height, err := resizePNG(encoded.Bytes(), 25)
	if err != nil {
		t.Fatal(err)
	}
	if width != 25 || height != 12 {
		t.Fatalf("unexpected resized dimensions: %dx%d", width, height)
	}
	config, err := png.DecodeConfig(bytes.NewReader(resized))
	if err != nil {
		t.Fatal(err)
	}
	if config.Width != 25 || config.Height != 12 {
		t.Fatalf("encoded dimensions: %dx%d", config.Width, config.Height)
	}
	unchanged, width, height, err := resizePNG(encoded.Bytes(), 500)
	if err != nil || width != 100 || height != 50 || len(unchanged) != len(encoded.Bytes()) {
		t.Fatalf("small image should be unchanged: %v %dx%d", err, width, height)
	}
}

func TestNearlyBlackPNG(t *testing.T) {
	black := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, black); err != nil {
		t.Fatal(err)
	}
	if !isNearlyBlackPNG(encoded.Bytes()) {
		t.Fatal("empty black image should be detected")
	}
	white := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			white.Set(x, y, color.White)
		}
	}
	encoded.Reset()
	if err := png.Encode(&encoded, white); err != nil {
		t.Fatal(err)
	}
	if isNearlyBlackPNG(encoded.Bytes()) {
		t.Fatal("white image must not be black")
	}
}
