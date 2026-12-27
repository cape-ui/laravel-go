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

	block := exifBlock(bufio.NewReader(file))
	if len(block) < 8 {
		return exif{}
	}

	var order binary.ByteOrder = binary.BigEndian
	if string(block[:2]) == "II" {
		order = binary.LittleEndian
	}
	tiff := tiffBlock{data: block, order: order}
	main := tiff.directory(order.Uint32(block[4:]))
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

func exifBlock(jpeg *bufio.Reader) []byte {
	marker := make([]byte, 4)
	if _, err := io.ReadFull(jpeg, marker[:2]); err != nil || marker[0] != 0xFF || marker[1] != 0xD8 {
		return nil
	}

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

type tiffBlock struct {
	data  []byte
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
		value = t.slice(t.order.Uint32(entry[8:]), length)
	} else {
		value = value[:length]
	}
	text, _, _ := strings.Cut(string(value), "\x00")

	return strings.TrimSpace(strings.ToValidUTF8(text, ""))
}

func (t tiffBlock) slice(start, length uint32) []byte {
	end := uint64(start) + uint64(length)
	if end > uint64(len(t.data)) {
		return nil
	}

	return t.data[start:end]
}
