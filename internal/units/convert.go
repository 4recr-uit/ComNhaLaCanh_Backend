package units

import (
	"fmt"
	"math"
	"strings"

	"comnhalacanh-backend/internal/textnorm"
)

// Canonical unit codes used across catalog, pantry, recommendations, and nutrition.
const (
	Gram       = "g"
	Kilogram   = "kg"
	Milliliter = "ml"
	Liter      = "l"
	PieceFruit = "qua"
	PieceSlice = "mieng"
	Bulb       = "cu"
	Clove      = "tep"
	Sprig      = "nhanh"
	Block      = "bia"
	Tablespoon = "thia-canh"
	Teaspoon   = "thia-ca-phe"
)

var unitAliases = map[string]string{
	"g":            Gram,
	"gram":         Gram,
	"grams":        Gram,
	"gr":           Gram,
	"gam":          Gram,
	"kg":           Kilogram,
	"kilogram":     Kilogram,
	"kilograms":    Kilogram,
	"kilo":         Kilogram,
	"ml":           Milliliter,
	"milliliter":   Milliliter,
	"l":            Liter,
	"lit":          Liter,
	"liter":        Liter,
	"qua":          PieceFruit,
	"trai":         PieceFruit,
	"mieng":        PieceSlice,
	"cu":           Bulb,
	"tep":          Clove,
	"nhanh":        Sprig,
	"bia":          Block,
	"thia canh":    Tablespoon,
	"thia-canh":    Tablespoon,
	"muong canh":   Tablespoon,
	"tbsp":         Tablespoon,
	"thia ca phe":  Teaspoon,
	"thia-ca-phe":  Teaspoon,
	"muong ca phe": Teaspoon,
	"tsp":          Teaspoon,
}

var displayLabels = map[string]string{
	Gram:       "g",
	Kilogram:   "kg",
	Milliliter: "ml",
	Liter:      "l",
	PieceFruit: "quả",
	PieceSlice: "miếng",
	Bulb:       "củ",
	Clove:      "tép",
	Sprig:      "nhánh",
	Block:      "bìa",
	Tablespoon: "thìa canh",
	Teaspoon:   "thìa cà phê",
}

// NormalizeUnit maps raw unit text (including Vietnamese accents and aliases) to a canonical unit code.
func NormalizeUnit(raw string) (string, bool) {
	norm := textnorm.Normalize(strings.ReplaceAll(raw, "-", " "))
	if norm == "" {
		return "", false
	}
	code, ok := unitAliases[norm]
	return code, ok
}

// DisplayLabel returns the Vietnamese display label for a canonical unit code.
func DisplayLabel(unit string) string {
	if code, ok := NormalizeUnit(unit); ok {
		if label, exists := displayLabels[code]; exists {
			return label
		}
	}
	return unit
}

// ToGrams converts qty in unit to grams using exact mass units and explicit ingredient conversions.
// It never guesses a generic density or piece weight when conversions lack that unit.
func ToGrams(qty float64, unit string, conversions map[string]float64) (float64, bool) {
	code, ok := NormalizeUnit(unit)
	if !ok {
		return 0, false
	}

	switch code {
	case Gram:
		return qty, true
	case Kilogram:
		return qty * 1000.0, true
	}

	if conversions != nil {
		if gramsPerUnit, exists := conversions[code]; exists && gramsPerUnit > 0 {
			return qty * gramsPerUnit, true
		}
		if code == Liter {
			if gramsPerML, exists := conversions[Milliliter]; exists && gramsPerML > 0 {
				return qty * 1000.0 * gramsPerML, true
			}
		}
		if code == Tablespoon {
			if gramsPerML, exists := conversions[Milliliter]; exists && gramsPerML > 0 {
				return qty * 15.0 * gramsPerML, true
			}
		}
		if code == Teaspoon {
			if gramsPerML, exists := conversions[Milliliter]; exists && gramsPerML > 0 {
				return qty * 5.0 * gramsPerML, true
			}
		}
	}

	return 0, false
}

// Convert converts qty from fromUnit to toUnit using standard mass/volume identities
// or ingredient-specific conversions when both units map to grams for that ingredient.
func Convert(qty float64, fromUnit, toUnit string, conversions map[string]float64) (float64, bool) {
	from, okFrom := NormalizeUnit(fromUnit)
	to, okTo := NormalizeUnit(toUnit)
	if !okFrom || !okTo {
		return 0, false
	}
	if from == to {
		return qty, true
	}

	// Direct mass <-> mass.
	if fromMass, ok1 := massFactorGrams(from); ok1 {
		if toMass, ok2 := massFactorGrams(to); ok2 {
			return qty * fromMass / toMass, true
		}
	}

	// Direct volume <-> volume (1 thia canh = 15 ml, 1 thia ca phe = 5 ml, 1 l = 1000 ml).
	if fromML, ok1 := volumeFactorML(from); ok1 {
		if toML, ok2 := volumeFactorML(to); ok2 {
			return qty * fromML / toML, true
		}
	}

	// Ingredient-specific conversion through grams.
	grams, ok1 := ToGrams(qty, from, conversions)
	gramsPerTarget, ok2 := ToGrams(1, to, conversions)
	if ok1 && ok2 && gramsPerTarget > 0 {
		return grams / gramsPerTarget, true
	}

	return 0, false
}

func massFactorGrams(code string) (float64, bool) {
	switch code {
	case Gram:
		return 1, true
	case Kilogram:
		return 1000, true
	default:
		return 0, false
	}
}

func volumeFactorML(code string) (float64, bool) {
	switch code {
	case Milliliter:
		return 1, true
	case Liter:
		return 1000, true
	case Tablespoon:
		return 15, true
	case Teaspoon:
		return 5, true
	default:
		return 0, false
	}
}

// Round1 rounds a float to 1 decimal place.
func Round1(v float64) float64 {
	return math.Round(v*10) / 10
}

// FormatNumber formats a quantity concisely without trailing ".0".
func FormatNumber(qty float64) string {
	rounded := math.Round(qty*100) / 100
	if math.Abs(rounded-math.Round(rounded)) < 1e-6 {
		return fmt.Sprintf("%.0f", math.Round(rounded))
	}
	s := fmt.Sprintf("%.2f", rounded)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

// FormatQty formats quantity + Vietnamese unit display label.
func FormatQty(qty float64, unit string) string {
	label := DisplayLabel(unit)
	if label == "" {
		return FormatNumber(qty)
	}
	return fmt.Sprintf("%s %s", FormatNumber(qty), label)
}
