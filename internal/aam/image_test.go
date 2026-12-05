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
