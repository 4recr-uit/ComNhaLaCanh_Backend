package recommendation

import "comnhalacanh-backend/internal/catalog"

// legacyIngredientIDs maps slug IDs that installed apps still send in pantry
// requests to their canonical catalog IDs.
var legacyIngredientIDs = map[string]string{
	"thit-ba-chi":  "ing-a072a0284dae",
	"trung-ga":     "ing-7018987212d6",
	"nuoc-dua":     "ing-ac59641469a1",
	"hanh-tim":     "ing-c9a0be549bd6",
	"nuoc-mam":     "ing-2c79bf90c1dd",
	"duong":        "ing-01ec403e2ea2",
	"tieu":         "ing-e9a0dc8f9017",
	"rau-ngot":     "ing-93a87710f168",
	"tom-tuoi":     "ing-e1cc5b23f0fd",
	"nuoc":         "ing-4c2b0da7c2a2",
	"dau-an":       "ing-01e5e9881960",
	"muoi":         "ing-8ecf82a44066",
	"rau-muong":    "ing-f0bbffdd1d47",
	"toi":          "ing-617715c8e254",
	"nuoc-tuong":   "ing-0d22d0036aad",
	"dau-hu-chien": "ing-33b97a0e94fc",
	"dau-hu-trang": "ing-a741c5ccfb0d",
	"ca-chua":      "ing-eb577d4dc426",
	"hanh-la":      "ing-2b941607b627",
	"nam-huong":    "ing-0e5018a21a8b",
	"dau-phong":    "ing-6aa89b404c88",
	"ot-tuoi":      "ing-468b2967144b",
	"chanh":        "ing-bce7ce8f8f76",
}

// resolvePantryItem rewrites a legacy slug ID to its canonical ID when the slug
// is absent from ingMap and the canonical ID is present. Items are returned by
// value so the caller's slice is never mutated. The stored State is cleared
// because the canonical catalog state is authoritative.
func resolvePantryItem(item PantryItem, ingMap map[string]catalog.Ingredient) PantryItem {
	if _, ok := ingMap[item.IngredientID]; ok {
		return item
	}
	canonical, ok := legacyIngredientIDs[item.IngredientID]
	if !ok {
		return item
	}
	if _, ok := ingMap[canonical]; !ok {
		return item
	}
	item.IngredientID = canonical
	item.State = ""
	return item
}
