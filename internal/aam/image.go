package aam

import (
	"bytes"
	"image"
	"image/png"
)

// resizePNG downscales a screenshot to at most maxWidth pixels wide using
// nearest-neighbor sampling. Screenshots are for visual evidence, not
// publication, so this keeps full-device metadata while bounding transfer and
// token cost. maxWidth <= 0 returns the original bytes.
func pngDimensions(data []byte) (int, int) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return config.Width, config.Height
}

func isNearlyBlackPNG(data []byte) bool {
	imageData, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	bounds := imageData.Bounds()
	if bounds.Dx() == 0 || bounds.Dy() == 0 {
		return true
	}
	dark, total := 0, 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 8 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 8 {
			r, g, b, _ := imageData.At(x, y).RGBA()
			total++
			if r>>8 < 12 && g>>8 < 12 && b>>8 < 12 {
				dark++
			}
		}
	}
	return total > 0 && dark*100/total >= 99
}

func resizePNG(data []byte, maxWidth int) ([]byte, int, int, error) {
	if maxWidth <= 0 {
		return data, 0, 0, nil
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	if config.Width <= maxWidth {
		return data, config.Width, config.Height, nil
	}
	source, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	bounds := source.Bounds()
	width := maxWidth
	height := bounds.Dy() * maxWidth / bounds.Dx()
	if height < 1 {
		height = 1
	}
	target := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		sourceY := bounds.Min.Y + y*bounds.Dy()/height
		for x := 0; x < width; x++ {
			sourceX := bounds.Min.X + x*bounds.Dx()/width
			target.Set(x, y, source.At(sourceX, sourceY))
		}
	}
	var encoded bytes.Buffer
	// Default PNG compression is far slower than the screenshot itself on a
	// 1440x2560 frame; BestSpeed keeps the resize in the low tens of ms.
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&encoded, target); err != nil {
		return nil, 0, 0, err
	}
	return encoded.Bytes(), width, height, nil
}
