package units

import (
	"math"
	"testing"
)

func TestNormalizeUnit(t *testing.T) {
	tests := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"g", Gram, true},
		{"gram", Gram, true},
		{"kg", Kilogram, true},
		{"Quả", PieceFruit, true},
		{"miếng", PieceSlice, true},
		{"thìa canh", Tablespoon, true},
		{"muỗng cà phê", Teaspoon, true},
		{"bìa", Block, true},
		{"củ", Bulb, true},
		{"tép", Clove, true},
		{"nhánh", Sprig, true},
		{"bát", "", false},
	}
	for _, tc := range tests {
		got, ok := NormalizeUnit(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("NormalizeUnit(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestConvertAndToGrams(t *testing.T) {
	// 0.2 kg -> 200 g without any ingredient-specific conversion
	got, ok := Convert(0.2, "kg", "g", nil)
	if !ok || math.Abs(got-200) > 1e-6 {
		t.Fatalf("Convert(0.2 kg -> g) = (%v, %v), want (200, true)", got, ok)
	}

	// 0.4 l -> 400 ml
	got, ok = Convert(0.4, "l", "ml", nil)
	if !ok || math.Abs(got-400) > 1e-6 {
		t.Fatalf("Convert(0.4 l -> ml) = (%v, %v), want (400, true)", got, ok)
	}

	// Ingredient-specific: egg 4 qua -> 200 g
	eggConv := map[string]float64{PieceFruit: 50}
	grams, ok := ToGrams(4, "qua", eggConv)
	if !ok || math.Abs(grams-200) > 1e-6 {
		t.Fatalf("ToGrams(4 qua) = (%v, %v), want (200, true)", grams, ok)
	}

	// Do not guess unknown piece-to-gram conversion
	if _, ok := ToGrams(2, "qua", nil); ok {
		t.Fatalf("expected ToGrams(2 qua, nil) to return false")
	}

	// Convert between piece and gram when ingredient has conversion
	pieces, ok := Convert(150, "g", "qua", eggConv)
	if !ok || math.Abs(pieces-3) > 1e-6 {
		t.Fatalf("Convert(150 g -> qua) = (%v, %v), want (3, true)", pieces, ok)
	}
}

func TestFormatQty(t *testing.T) {
	if got := FormatQty(500, "g"); got != "500 g" {
		t.Fatalf("got %q", got)
	}
	if got := FormatQty(2, "qua"); got != "2 quả" {
		t.Fatalf("got %q", got)
	}
	if got := FormatQty(1.5, "thia-canh"); got != "1.5 thìa canh" {
		t.Fatalf("got %q", got)
	}
}
