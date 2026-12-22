package catalog

import (
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"comnhalacanh-backend/internal/textnorm"
)

// Derived avoid tags are computed when an ingredient is read, not persisted, so rule
// fixes apply to existing catalogs without a re-import.
const (
	avoidTagShrimp   = "shrimp"
	avoidTagPeanut   = "peanut"
	avoidTagMushroom = "mushroom"
)

// derivedAvoidTagOrder is the order derived tags are appended after stored tags.
var derivedAvoidTagOrder = []string{avoidTagShrimp, avoidTagPeanut, avoidTagMushroom}

// avoidSegmentSeparators splits names into segments that are judged independently.
// "và" and "hoặc" are split later, on whole words.
var avoidSegmentSeparators = strings.NewReplacer(" - ", "|", "/", "|", ",", "|", ";", "|", "+", "|", "(", "|", ")", "|")

var (
	shrimpNegatedTepNeighbors = []string{"tỏi", "hành"}
	shrimpNegatedRuocNext     = []string{"gà", "heo", "lợn", "thịt", "bò", "cá", "nấm", "bông"}
	peanutNegatedLacPrev      = []string{"cá", "dây"}
	peanutNegatedLacNext      = []string{"đà", "tiên", "xá"}
	mushroomNegatedNamNext    = []string{"men", "kefir", "sữa"}
	mushroomSingleWords       = []string{"truffle", "shiitake", "shimeji", "enoki"}
	mushroomNhiPrefixes       = []string{"mộc", "tuyết", "ngân"}
)

// withDerivedAvoidTags returns ing with AvoidTags set to its stored tags followed by the
// derived tags not already present. It always allocates a new slice, so the stored slice
// (which may be shared with a caller or cache) is never modified.
func withDerivedAvoidTags(ing Ingredient) Ingredient {
	derived := deriveAvoidTags(ing.Name, ing.Aliases)
	out := make([]string, 0, len(ing.AvoidTags)+len(derived))
	seen := make(map[string]struct{}, len(ing.AvoidTags)+len(derived))
	for _, tag := range ing.AvoidTags {
		key := textnorm.Normalize(tag)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, tag)
	}
	for _, tag := range derived {
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	ing.AvoidTags = out
	return ing
}

// IsDerivedAvoidTag reports whether tag is one of the tags derived from names and titles.
func IsDerivedAvoidTag(tag string) bool {
	return slices.Contains(derivedAvoidTagOrder, tag)
}

// deriveAvoidTags returns the avoid tags (shrimp, peanut, mushroom) matched by name or any alias,
// in that fixed order. Matching is accent-aware, case-insensitive, and on whole words.
func deriveAvoidTags(name string, aliases []string) []string {
	return avoidTagsFromTexts(false, append([]string{name}, aliases...))
}

// RecipeTitleAvoidTags returns the avoid tags named by a recipe title. Recipes often leave the
// named food out of their ingredient list, so titles are checked too. Titles are stricter about
// shrimp: "chay" anywhere cancels it, and a bare "ruốc" is meat or fish floss unless it is "mắm ruốc".
// "truffle" in a title is the chocolate confection, not the mushroom.
func RecipeTitleAvoidTags(title string) []string {
	return avoidTagsFromTexts(true, []string{title})
}

func avoidTagsFromTexts(title bool, texts []string) []string {
	var segs [][]string
	chayAnywhere := false
	for _, text := range texts {
		for _, piece := range strings.Split(avoidSegmentSeparators.Replace(norm.NFC.String(text)), "|") {
			words := strings.Fields(textnorm.NormalizePreservingAccents(piece))
			chayAnywhere = chayAnywhere || slices.Contains(words, "chay")
			segs = append(segs, splitOnConjunctions(words)...)
		}
	}

	found := make(map[string]bool, len(derivedAvoidTagOrder))
	for _, seg := range segs {
		if !(title && chayAnywhere) && isShrimpSegment(seg, title) {
			found[avoidTagShrimp] = true
		}
		if isPeanutSegment(seg) {
			found[avoidTagPeanut] = true
		}
		if isMushroomSegment(seg, title) {
			found[avoidTagMushroom] = true
		}
	}

	out := make([]string, 0, len(derivedAvoidTagOrder))
	for _, tag := range derivedAvoidTagOrder {
		if found[tag] {
			out = append(out, tag)
		}
	}
	return out
}

// splitOnConjunctions splits a word list at the whole words "và" and "hoặc".
func splitOnConjunctions(words []string) [][]string {
	var out [][]string
	start := 0
	for i, w := range words {
		if w == "và" || w == "hoặc" {
			out = append(out, words[start:i])
			start = i + 1
		}
	}
	return append(out, words[start:])
}

// hasNeighbor reports whether the word before or after index i is one of want.
func hasNeighbor(words []string, i int, want []string) bool {
	if i > 0 && slices.Contains(want, words[i-1]) {
		return true
	}
	return i+1 < len(words) && slices.Contains(want, words[i+1])
}

func isShrimpSegment(w []string, title bool) bool {
	if slices.Contains(w, "chay") {
		return false
	}
	for i, word := range w {
		switch word {
		case "tôm":
			return true
		case "tép":
			if !hasNeighbor(w, i, shrimpNegatedTepNeighbors) {
				return true
			}
		case "ruốc":
			if title {
				if i > 0 && w[i-1] == "mắm" {
					return true
				}
				continue
			}
			if i > 0 && w[i-1] == "ốc" {
				continue
			}
			if i+1 < len(w) && slices.Contains(shrimpNegatedRuocNext, w[i+1]) {
				continue
			}
			return true
		}
	}
	return false
}

func isPeanutSegment(w []string) bool {
	for i, word := range w {
		switch word {
		case "đậu":
			if i+1 < len(w) && (w[i+1] == "phộng" || w[i+1] == "phụng") {
				return true
			}
		case "lạc":
			if i > 0 && slices.Contains(peanutNegatedLacPrev, w[i-1]) {
				continue
			}
			if i+1 < len(w) && slices.Contains(peanutNegatedLacNext, w[i+1]) {
				continue
			}
			return true
		}
	}
	return false
}

func isMushroomSegment(w []string, title bool) bool {
	for i, word := range w {
		switch {
		case word == "nấm":
			if i+1 < len(w) && slices.Contains(mushroomNegatedNamNext, w[i+1]) {
				continue
			}
			if i > 0 && w[i-1] == "hình" {
				continue
			}
			return true
		case title && word == "truffle":
			// In titles this is nearly always the chocolate confection.
			continue
		case slices.Contains(mushroomSingleWords, word):
			return true
		case slices.Contains(mushroomNhiPrefixes, word):
			if i+1 < len(w) && w[i+1] == "nhĩ" {
				return true
			}
		case word == "đông":
			if i+1 < len(w) && w[i+1] == "cô" {
				return true
			}
		case word == "linh":
			if i+1 < len(w) && w[i+1] == "chi" {
				return true
			}
		}
	}
	return false
}
