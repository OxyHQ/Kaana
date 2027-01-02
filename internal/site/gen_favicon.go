//go:build ignore

// gen_favicon derives static/favicon.ico from static/logo.png. Run it through
// `go generate ./internal/site`.
//
// The logo is the wordmark; the favicon is the square colour mark at its left,
// the only part of it that is legible at 16 pixels. The mark is cropped from
// the logo (the interior of its square, without the antialiased last row and
// column that blend into the white background) and reduced to 16, 32 and 48
// pixels by averaging the source pixels under each target pixel. Each size is
// stored as a PNG inside the ICO container, which every browser that requests
// /favicon.ico reads.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
)

// The mark's square inside the 512x512 logo, in pixels, inclusive.
var mark = image.Rect(32, 214, 113, 295)

var sizes = []int{16, 32, 48}

func main() {
	file, err := os.Open("static/logo.png")
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	logo, err := png.Decode(file)
	if err != nil {
		log.Fatal(err)
	}

	frames := make([][]byte, len(sizes))
	for i, size := range sizes {
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, reduce(logo, size)); err != nil {
			log.Fatal(err)
		}
		frames[i] = encoded.Bytes()
	}
	if err := os.WriteFile("static/favicon.ico", icon(frames), 0o644); err != nil {
		log.Fatal(err)
	}
}

// reduce averages the pixels of the mark under each pixel of a size x size image.
func reduce(src image.Image, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	side := mark.Dx()
	for y := range size {
		for x := range size {
			x0, x1 := mark.Min.X+x*side/size, mark.Min.X+(x+1)*side/size
			y0, y1 := mark.Min.Y+y*side/size, mark.Min.Y+(y+1)*side/size
			var r, g, b, n uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb, _ := src.At(sx, sy).RGBA()
					r, g, b, n = r+pr>>8, g+pg>>8, b+pb>>8, n+1
				}
			}
			dst.SetNRGBA(x, y, color.NRGBA{uint8(r / n), uint8(g / n), uint8(b / n), 0xff})
		}
	}
	return dst
}

// icon lays the PNG frames out as an ICO file: a 6-byte header, one 16-byte
// directory entry per frame, then the frames.
func icon(frames [][]byte) []byte {
	var out bytes.Buffer
	put := func(v any) { _ = binary.Write(&out, binary.LittleEndian, v) }
	put([]uint16{0, 1, uint16(len(frames))}) // reserved, type 1 = icon, count
	offset := 6 + 16*len(frames)
	for i, frame := range frames {
		put([]uint8{uint8(sizes[i]), uint8(sizes[i]), 0, 0}) // width, height, palette, reserved
		put([]uint16{1, 32})                                 // colour planes, bits per pixel
		put(uint32(len(frame)))
		put(uint32(offset))
		offset += len(frame)
	}
	for _, frame := range frames {
		out.Write(frame)
	}
	return out.Bytes()
}
