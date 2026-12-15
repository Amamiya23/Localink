package photo

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestLossyWebPContrast(t *testing.T) {
	// A 32×16 black/white WebP encoded by libwebp used to display as two grays.
	data, err := hex.DecodeString("52494646320000005745425056503820260000007002009d012a200010002e4d369b4da124242404004c4b480007b28000fefd372dffb1d00000")
	if err != nil {
		t.Fatal(err)
	}
	img, err := Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	black, _, _, _ := img.At(8, 8).RGBA()
	white, _, _, _ := img.At(24, 8).RGBA()
	if black > 257 || white < 254*257 {
		t.Fatalf("lossy WebP black and white decoded as %d and %d", black>>8, white>>8)
	}
}
