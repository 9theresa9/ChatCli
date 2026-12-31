package textsafe

import "testing"

func TestDisplay(t *testing.T) {
	if !Printable("朋友", 6) || Printable("朋友", 5) || Printable("x\x1b[31m", 30) || Printable("y\u202e", 30) {
		t.Fatal("display validation")
	}
}
