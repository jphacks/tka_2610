package media

import (
	"bytes"
	"encoding/binary"
)

// exifOrientation locates EXIF metadata in JPEG, PNG and WebP containers.
func exifOrientation(b []byte) int {
	if bytes.HasPrefix(b, []byte{0xff, 0xd8}) {
		for p := 2; p+4 <= len(b) && b[p] == 0xff; {
			marker := b[p+1]
			if marker == 0xff {
				p++
				continue
			}
			if marker == 0xda || marker == 0xd9 {
				break
			}
			n := int(binary.BigEndian.Uint16(b[p+2:]))
			if n < 2 || n > len(b)-p-2 {
				break
			}
			if marker == 0xe1 && bytes.HasPrefix(b[p+4:p+2+n], []byte("Exif\x00\x00")) {
				return tiffOrientation(b[p+10 : p+2+n])
			}
			p += 2 + n
		}
	}
	if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		for p := 8; p+12 <= len(b); {
			n := uint64(binary.BigEndian.Uint32(b[p:]))
			if n > uint64(len(b)-p-12) {
				break
			}
			if string(b[p+4:p+8]) == "eXIf" {
				return tiffOrientation(b[p+8 : p+8+int(n)])
			}
			p += 12 + int(n)
		}
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		for p := 12; p+8 <= len(b); {
			n := uint64(binary.LittleEndian.Uint32(b[p+4:]))
			if n > uint64(len(b)-p-8) {
				break
			}
			if string(b[p:p+4]) == "EXIF" {
				return tiffOrientation(bytes.TrimPrefix(b[p+8:p+8+int(n)], []byte("Exif\x00\x00")))
			}
			p += 8 + int(n+n%2)
		}
	}
	return 1
}

func tiffOrientation(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(b[2:]) != 42 {
		return 1
	}
	p := uint64(order.Uint32(b[4:]))
	if p+2 > uint64(len(b)) {
		return 1
	}
	count := order.Uint16(b[p:])
	p += 2
	for i := uint16(0); i < count && p+12 <= uint64(len(b)); i++ {
		tag := b[p : p+12]
		p += 12
		if order.Uint16(tag) == 0x112 && order.Uint16(tag[2:]) == 3 && order.Uint32(tag[4:]) == 1 {
			return int(order.Uint16(tag[8:]))
		}
	}
	return 1
}
