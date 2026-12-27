package picture_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/bmp"

	"github.com/cape-ui/laravel-go/internal/picture"
)

func TestAPhotoTellsWhenAndWithWhichCameraItWasTaken(t *testing.T) {
	details, err := picture.Inspect("testdata/camera.jpg")
	if err != nil {
		t.Fatal(err)
	}

	if details.TakenAt != "2026-10-12T14:03:22+02:00" || details.Camera != "Canon EOS R6" || details.Width != 64 {
		t.Errorf("got %+v", details)
	}
}

func TestAPhotoHeldUprightIsTurned(t *testing.T) {
	path := write(t, "upright.jpg", withOrientation(halves(t, 200, 100), 6))

	details, err := picture.Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	if details.Width != 100 || details.Height != 200 {
		t.Errorf("measured %dx%d", details.Width, details.Height)
	}

	small := decoded(t, thumbnail(t, path, 50))
	if small.Bounds().Dx() != 25 || small.Bounds().Dy() != 50 {
		t.Fatalf("thumbnail is %v", small.Bounds())
	}
	if !isRed(small.At(12, 5)) || isRed(small.At(12, 45)) {
		t.Error("the left half of the photo should be at the top")
	}
}

func TestWebPAndTIFFPhotosAreMeasuredAndTurned(t *testing.T) {
	for path, takenAt := range map[string]string{
		"testdata/upright.webp": "2026-10-12T14:03:22+02:00",
		"testdata/upright.tiff": "2026-10-12T14:03:22",
	} {
		details, err := picture.Inspect(path)
		if err != nil {
			t.Fatal(path, err)
		}
		expected := picture.Details{Width: 40, Height: 120, TakenAt: takenAt, Camera: "Canon EOS R6"}
		if details != expected {
			t.Errorf("%s: got %+v", path, details)
		}

		small := decoded(t, thumbnail(t, path, 60))
		if small.Bounds().Dx() != 20 || small.Bounds().Dy() != 60 {
			t.Fatalf("%s: thumbnail is %v", path, small.Bounds())
		}
		if !isRed(small.At(10, 5)) || isRed(small.At(10, 55)) {
			t.Errorf("%s: the left half of the photo should be at the top", path)
		}
	}
}

func TestABitmapGetsAThumbnail(t *testing.T) {
	source, err := jpeg.Decode(bytes.NewReader(halves(t, 200, 100)))
	if err != nil {
		t.Fatal(err)
	}
	var content bytes.Buffer
	if err := bmp.Encode(&content, source); err != nil {
		t.Fatal(err)
	}

	small := decoded(t, thumbnail(t, write(t, "halves.bmp", content.Bytes()), 50))
	if small.Bounds().Dx() != 50 || small.Bounds().Dy() != 25 || !isRed(small.At(5, 12)) || isRed(small.At(45, 12)) {
		t.Errorf("became %v", small.Bounds())
	}
}

func TestAThumbnailShrinksButNeverGrows(t *testing.T) {
	large := decoded(t, thumbnail(t, write(t, "large.jpg", halves(t, 1200, 801)), 640))
	if large.Bounds().Dx() != 640 || large.Bounds().Dy() != 427 {
		t.Errorf("large became %v", large.Bounds())
	}
	if !isRed(large.At(100, 200)) || isRed(large.At(600, 200)) {
		t.Error("colours moved")
	}

	small := decoded(t, thumbnail(t, write(t, "small.jpg", halves(t, 30, 20)), 640))
	if small.Bounds().Dx() != 30 || small.Bounds().Dy() != 20 {
		t.Errorf("small became %v", small.Bounds())
	}
}

func TestTransparencyIsKept(t *testing.T) {
	var content bytes.Buffer
	if err := png.Encode(&content, image.NewNRGBA(image.Rect(0, 0, 900, 900))); err != nil {
		t.Fatal(err)
	}

	small := thumbnail(t, write(t, "clear.png", content.Bytes()), 100)
	if small.Extension != "png" {
		t.Fatalf("encoded as %s", small.Extension)
	}
	if _, _, _, alpha := decoded(t, small).At(50, 50).RGBA(); alpha != 0 {
		t.Errorf("alpha is %d", alpha)
	}
}

func TestHugeAndBrokenPicturesAreRefused(t *testing.T) {
	for name, header := range map[string]string{
		"huge.gif":  "GIF89a\xFF\xFF\xFF\xFF\x00\x00\x00",
		"huge.webp": "RIFF\x16\x00\x00\x00WEBPVP8X\x0A\x00\x00\x00\x00\x00\x00\x00\xFF\x3F\x00\xFF\x3F\x00",
	} {
		if _, err := picture.MakeThumbnail(write(t, name, []byte(header)), 640); !errors.Is(err, picture.ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := picture.MakeThumbnail(write(t, "broken.jpg", []byte("not a picture")), 640); err == nil {
		t.Error("broken: expected an error")
	}
}

func FuzzInspect(f *testing.F) {
	for _, path := range []string{"testdata/camera.jpg", "testdata/upright.webp", "testdata/upright.tiff"} {
		photo, err := os.ReadFile(path)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(photo)
	}
	f.Fuzz(func(t *testing.T, content []byte) {
		_, _ = picture.Inspect(write(t, "any.jpg", content))
	})
}

func halves(t testing.TB, width, height int) []byte {
	t.Helper()

	source := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			shade := color.RGBA{B: 255, A: 255}
			if x < width/2 {
				shade = color.RGBA{R: 255, A: 255}
			}
			source.SetRGBA(x, y, shade)
		}
	}
	var content bytes.Buffer
	if err := jpeg.Encode(&content, source, nil); err != nil {
		t.Fatal(err)
	}

	return content.Bytes()
}

func withOrientation(photo []byte, orientation uint16) []byte {
	block := []byte("Exif\x00\x00MM\x00\x2A\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	block = binary.BigEndian.AppendUint16(block, orientation)
	block = append(block, 0, 0, 0, 0, 0, 0)

	segment := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(block)+2))

	return bytes.Join([][]byte{photo[:2], segment, block, photo[2:]}, nil)
}

func write(t testing.TB, name string, content []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func thumbnail(t testing.TB, path string, edge int) picture.Thumbnail {
	t.Helper()

	small, err := picture.MakeThumbnail(path, edge)
	if err != nil {
		t.Fatal(err)
	}

	return small
}

func decoded(t testing.TB, small picture.Thumbnail) image.Image {
	t.Helper()

	result, _, err := image.Decode(bytes.NewReader(small.Content))
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func isRed(shade color.Color) bool {
	red, _, blue, _ := shade.RGBA()

	return red > blue
}
