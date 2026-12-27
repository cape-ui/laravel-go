package picture

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	maxPixels   = 60_000_000
	jpegQuality = 82
)

var ErrTooLarge = errors.New("picture: the image has too many pixels")

type Thumbnail struct {
	Content   []byte
	Extension string
}

func MakeThumbnail(path string, edge int) (Thumbnail, error) {
	source, err := decode(path)
	if err != nil {
		return Thumbnail{}, err
	}

	small := scaleDown(source, edge)
	oriented := turn(small, readExif(path).orientation)

	return encode(oriented)
}

func decode(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	header, _, err := image.DecodeConfig(file)
	if err != nil {
		return nil, err
	}
	if header.Width <= 0 || header.Height <= 0 || header.Width > maxPixels/header.Height {
		return nil, ErrTooLarge
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	decoded, _, err := image.Decode(file)

	return decoded, err
}

func encode(picture *image.RGBA) (Thumbnail, error) {
	var content bytes.Buffer
	if picture.Opaque() {
		err := jpeg.Encode(&content, picture, &jpeg.Options{Quality: jpegQuality})

		return Thumbnail{Content: content.Bytes(), Extension: "jpg"}, err
	}

	err := png.Encode(&content, picture)

	return Thumbnail{Content: content.Bytes(), Extension: "png"}, err
}

func scaleDown(source image.Image, edge int) *image.RGBA {
	bounds := source.Bounds()
	width, height := fit(bounds.Dx(), bounds.Dy(), edge)
	if width == bounds.Dx() && height == bounds.Dy() {
		same := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(same, same.Bounds(), source, bounds.Min, draw.Src)

		return same
	}

	return averageAreas(source, width, height)
}

func fit(width, height, edge int) (int, int) {
	longest := max(width, height)
	if longest <= edge {
		return width, height
	}

	return max(1, (width*edge+longest/2)/longest), max(1, (height*edge+longest/2)/longest)
}

func averageAreas(source image.Image, width, height int) *image.RGBA {
	bounds := source.Bounds()
	target := image.NewRGBA(image.Rect(0, 0, width, height))
	line := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), 1))
	columns := spread(bounds.Dx(), width)
	rows := spread(bounds.Dy(), height)

	narrow := make([]float32, width*4)
	sums := make([]float32, width*height*4)
	for y, targets := range rows {
		draw.Draw(line, line.Bounds(), source, image.Pt(bounds.Min.X, bounds.Min.Y+y), draw.Src)
		clear(narrow)
		for x, parts := range columns {
			for _, part := range parts {
				for channel := range 4 {
					narrow[part.index*4+channel] += float32(line.Pix[x*4+channel]) * part.weight
				}
			}
		}
		for _, part := range targets {
			sum := sums[part.index*width*4:][:width*4]
			for i, value := range narrow {
				sum[i] += value * part.weight
			}
		}
	}
	for i, value := range sums {
		target.Pix[i] = uint8(min(255, value+0.5))
	}

	return target
}

type share struct {
	index  int
	weight float32
}

func spread(from, to int) [][]share {
	shares := make([][]share, from)
	for i := range shares {
		start, end := i*to, (i+1)*to
		for index := start / from; index*from < end; index++ {
			overlap := min(end, (index+1)*from) - max(start, index*from)
			shares[i] = append(shares[i], share{index: index, weight: float32(overlap) / float32(from)})
		}
	}

	return shares
}

func turn(source *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return source
	}

	width, height := source.Rect.Dx(), source.Rect.Dy()
	turned := image.NewRGBA(image.Rect(0, 0, width, height))
	if swapsSides(orientation) {
		turned = image.NewRGBA(image.Rect(0, 0, height, width))
	}
	for y := range height {
		for x := range width {
			turnedX, turnedY := place(x, y, width, height, orientation)
			turned.SetRGBA(turnedX, turnedY, source.RGBAAt(x, y))
		}
	}

	return turned
}

func swapsSides(orientation int) bool {
	return orientation >= 5 && orientation <= 8
}

func place(x, y, width, height, orientation int) (int, int) {
	switch orientation {
	case 2:
		return width - 1 - x, y
	case 3:
		return width - 1 - x, height - 1 - y
	case 4:
		return x, height - 1 - y
	case 5:
		return y, x
	case 6:
		return height - 1 - y, x
	case 7:
		return height - 1 - y, width - 1 - x
	default:
		return y, width - 1 - x
	}
}
