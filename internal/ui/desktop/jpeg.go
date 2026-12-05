package desktop

import (
	"bufio"
	"encoding/binary"
	"image"
	"io"
	"os"
)

// jpegOrientation reads the JPEG headers without decoding the original pixels.
func jpegOrientation(path string) uint16 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	return readJPEGOrientation(bufio.NewReader(f))
}

func readJPEGOrientation(r *bufio.Reader) uint16 {
	var header [2]byte
	if _, err := io.ReadFull(r, header[:]); err != nil || header != [2]byte{0xff, 0xd8} {
		return 0
	}
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil || header[0] != 0xff {
			return 0
		}
		marker := header[1]
		for marker == 0xff {
			var err error
			marker, err = r.ReadByte()
			if err != nil {
				return 0
			}
		}
		// Stop before the entropy-coded data or at an end marker.
		if marker == 0xda || marker == 0xd9 {
			return 0
		}
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return 0
		}
		size := int(binary.BigEndian.Uint16(header[:])) - 2
		if size < 0 {
			return 0
		}
		if marker == 0xe1 && size >= 6 {
			if prefix, err := r.Peek(6); err == nil && string(prefix) == "Exif\x00\x00" {
				data := make([]byte, size)
				if _, err := io.ReadFull(r, data); err == nil {
					return tiffOrientation(data[6:])
				}
				return 0
			}
		}
		if _, err := r.Discard(size); err != nil {
			return 0
		}
	}
}

func tiffOrientation(data []byte) uint16 {
	if len(data) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(data[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	offset := order.Uint32(data[4:8])
	if order.Uint16(data[2:4]) != 42 || offset < 8 || uint64(offset)+2 > uint64(len(data)) {
		return 0
	}
	entries := data[offset:]
	count := int(order.Uint16(entries[:2]))
	entries = entries[2:]
	for range min(count, len(entries)/12) {
		entry := entries[:12]
		if order.Uint16(entry[:2]) == 0x0112 && order.Uint16(entry[2:4]) == 3 && order.Uint32(entry[4:8]) == 1 {
			value := order.Uint16(entry[8:10])
			if value >= 1 && value <= 8 {
				return value
			}
			return 0
		}
		entries = entries[12:]
	}
	return 0
}

func orientPhoto(src image.Image, orientation uint16) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			dst.Set(x, y, src.At(bounds.Min.X+sx, bounds.Min.Y+sy))
		}
	}
	return dst
}
