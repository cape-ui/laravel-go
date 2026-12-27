package picture

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"strings"
)

const (
	tagMaker         = 0x010F
	tagModel         = 0x0110
	tagOrientation   = 0x0112
	tagChanged       = 0x0132
	tagExifDirectory = 0x8769
	tagTaken         = 0x9003
	tagTakenOffset   = 0x9011

	typeText  = 2
	typeShort = 3
	typeLong  = 4

	maxBlockBytes = 1 << 20
	maxTextBytes  = 1 << 10
)

type exif struct {
	orientation int
	maker       string
	model       string
	takenAt     string
	offset      string
}

func readExif(path string) exif {
	file, err := os.Open(path)
	if err != nil {
		return exif{}
	}
	defer file.Close()

	tiff := tiffBlock{data: exifBlock(file), order: binary.BigEndian}
	header := tiff.slice(0, 8)
	if header == nil {
		return exif{}
	}
	if string(header[:2]) == "II" {
		tiff.order = binary.LittleEndian
	}
	main := tiff.directory(tiff.order.Uint32(header[4:]))
	details := tiff.directory(tiff.number(main[tagExifDirectory]))

	taken := tiff.text(details[tagTaken])
	if taken == "" {
		taken = tiff.text(main[tagChanged])
	}

	return exif{
		orientation: int(tiff.number(main[tagOrientation])),
		maker:       tiff.text(main[tagMaker]),
		model:       tiff.text(main[tagModel]),
		takenAt:     taken,
		offset:      tiff.text(details[tagTakenOffset]),
	}
}

func exifBlock(file *os.File) io.ReaderAt {
	start := make([]byte, 12)
	_, _ = file.ReadAt(start, 0)

	var block []byte
	content := bufio.NewReader(file)
	switch {
	case bytes.HasPrefix(start, []byte("II*\x00")), bytes.HasPrefix(start, []byte("MM\x00*")):
		return file
	case bytes.HasPrefix(start, []byte{0xFF, 0xD8}):
		block = exifOfJPEG(content)
	case bytes.HasPrefix(start, []byte("RIFF")) && bytes.HasSuffix(start, []byte("WEBP")):
		block = exifOfWebP(content)
	}

	return bytes.NewReader(block)
}

func exifOfJPEG(jpeg *bufio.Reader) []byte {
	if _, err := jpeg.Discard(2); err != nil {
		return nil
	}

	marker := make([]byte, 4)
	for {
		if _, err := io.ReadFull(jpeg, marker); err != nil || marker[0] != 0xFF || marker[1] == 0xDA {
			return nil
		}
		length := int(binary.BigEndian.Uint16(marker[2:])) - 2
		if length < 0 {
			return nil
		}
		if marker[1] != 0xE1 {
			if _, err := jpeg.Discard(length); err != nil {
				return nil
			}

			continue
		}

		segment := make([]byte, length)
		if _, err := io.ReadFull(jpeg, segment); err != nil {
			return nil
		}
		if block, ok := bytes.CutPrefix(segment, []byte("Exif\x00\x00")); ok {
			return block
		}
	}
}

func exifOfWebP(webp *bufio.Reader) []byte {
	if _, err := webp.Discard(12); err != nil {
		return nil
	}

	header := make([]byte, 8)
	for {
		if _, err := io.ReadFull(webp, header); err != nil {
			return nil
		}
		length := int64(binary.LittleEndian.Uint32(header[4:]))
		if string(header[:4]) != "EXIF" {
			if _, err := io.CopyN(io.Discard, webp, length+length%2); err != nil {
				return nil
			}

			continue
		}

		block, err := io.ReadAll(io.LimitReader(webp, min(length, maxBlockBytes)))
		if err != nil {
			return nil
		}

		return bytes.TrimPrefix(block, []byte("Exif\x00\x00"))
	}
}

type tiffBlock struct {
	data  io.ReaderAt
	order binary.ByteOrder
}

func (t tiffBlock) directory(start uint32) map[uint16][]byte {
	if start == 0 {
		return nil
	}
	count := t.slice(start, 2)
	if count == nil {
		return nil
	}

	entries := map[uint16][]byte{}
	for i := range uint32(t.order.Uint16(count)) {
		entry := t.slice(start+2+i*12, 12)
		if entry == nil {
			break
		}
		entries[t.order.Uint16(entry)] = entry
	}

	return entries
}

func (t tiffBlock) number(entry []byte) uint32 {
	if entry == nil {
		return 0
	}
	switch t.order.Uint16(entry[2:]) {
	case typeShort:
		return uint32(t.order.Uint16(entry[8:]))
	case typeLong:
		return t.order.Uint32(entry[8:])
	default:
		return 0
	}
}

func (t tiffBlock) text(entry []byte) string {
	if entry == nil || t.order.Uint16(entry[2:]) != typeText {
		return ""
	}

	length := t.order.Uint32(entry[4:])
	value := entry[8:]
	if length > 4 {
		value = t.slice(t.order.Uint32(entry[8:]), min(length, maxTextBytes))
	} else {
		value = value[:length]
	}
	text, _, _ := strings.Cut(string(value), "\x00")

	return strings.TrimSpace(strings.ToValidUTF8(text, ""))
}

func (t tiffBlock) slice(start, length uint32) []byte {
	content := make([]byte, length)
	if read, _ := t.data.ReadAt(content, int64(start)); read < len(content) {
		return nil
	}

	return content
}
