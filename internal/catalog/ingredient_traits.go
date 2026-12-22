package catalog

import "comnhalacanh-backend/internal/textnorm"

// Ingredient traits are derived when an ingredient is read, not persisted, so the reviewed
// lists below apply to existing catalogs without a re-import.

// stapleCategories are catalog categories whose ingredients are staples.
var stapleCategories = map[string]struct{}{
	"seasonings": {},
	"seasoning":  {},
	"oil":        {},
	"aromatic":   {},
}

// stapleNames are reviewed staple names, whatever the ingredient's category.
var stapleNames = []string{
	"tỏi", "củ tỏi", "tỏi củ", "tỏi tươi", "tỏi băm", "tỏi phi",
	"hành tím", "hành khô", "củ hành tím", "hành tím khô", "hành tím băm", "hành phi",
	"hành lá", "đầu hành lá", "hành boa rô",
	"gừng", "gừng tươi", "củ gừng",
	"sả", "sả cây", "cây sả", "sả băm", "riềng", "nghệ",
	"ớt", "ớt tươi", "ớt sừng", "ớt hiểm", "ớt đỏ",
	"chanh", "nước cốt chanh", "quất", "tắc",
	"rau răm", "rau mùi", "ngò", "ngò rí", "ngò gai", "lá chanh",
	"nước màu", "rượu trắng", "vani", "tinh chất vani", "baking powder", "baking soda",
	"bột năng", "bột bắp",
	"nước", "nước lọc", "nước sôi", "nước ấm", "nước lạnh", "nước nóng", "nước sạch",
	"nước sôi để nguội", "đá viên", "nước đá",
}

// stapleExceptionNames are never staples, even when their category is a staple category.
var stapleExceptionNames = []string{
	"giăm bông", "cải thảo muối", "bắp hạt", "chuối tiêu chín",
	"bột chiên giòn", "bột chiên xù", "bột báng", "bột sương sáo", "bột sương sáo đen",
	"bột milo", "bột custard", "bột lọc",
}

// ingredientMatchGroups lists reviewed names that can satisfy each other in a pantry.
// The first name of each group is its match key.
var ingredientMatchGroups = [][]string{
	{"tiêu", "tiêu xay", "tiêu đen", "hạt tiêu", "tiêu hạt", "tiêu bột", "tiêu đen xay", "hạt tiêu đen"},
	{"muối", "muối hạt", "muối hột", "muối ăn", "muối trắng", "muối tinh", "muối biển"},
	{"đường", "đường cát", "đường trắng", "đường cát trắng", "đường kính", "đường kính trắng"},
	{"hành tím", "hành khô", "củ hành tím", "hành tím khô"},
	{"tỏi", "củ tỏi", "tỏi tươi", "tỏi củ"},
	{"dầu ăn", "dầu ăn thực vật", "dầu thực vật"},
	{"nước", "nước lọc", "nước sôi", "nước ấm", "nước lạnh", "nước nóng", "nước sạch", "nước sôi để nguội"},
	{"trứng gà", "trứng", "trứng gà ta", "trứng gà tươi", "trứng gà công nghiệp"},
	{"thịt ba chỉ", "thịt ba chỉ heo", "thịt lợn ba chỉ", "thịt heo ba chỉ", "thịt ba rọi heo"},
	{"thịt heo xay", "thịt lợn xay", "thịt heo băm", "thịt lợn băm"},
	{"tôm", "tôm tươi", "tôm sú", "tôm thẻ", "tôm sú tươi"},
	{"đậu phộng rang", "lạc rang", "đậu phụng rang"},
	{"đậu phụ", "đậu hũ trắng", "đậu phụ trắng"},
	{"ớt", "ớt tươi", "ớt sừng", "ớt hiểm", "ớt đỏ"},
	{"nước dừa", "nước dừa tươi"},
	{"gà", "thịt gà", "gà ta"},
	{"nấm mèo", "mộc nhĩ", "nấm mộc nhĩ"},
	{"nấm hương", "nấm hương tươi", "nấm đông cô", "nấm đông cô tươi"},
	{"nấm hương khô", "nấm đông cô khô"},
	{"dưa leo", "dưa chuột"},
	{"gạo", "gạo tẻ"},
	{"rau mùi", "ngò", "ngò rí"},
	{"sả", "sả cây", "cây sả"},
	{"gừng", "gừng tươi", "củ gừng"},
	{"bắp cải", "cải bắp"},
	{"cà chua", "cà chua chín", "cà chua tươi"},
}

var (
	stapleNameSet      = normalizedNameSet(stapleNames)
	stapleExceptionSet = normalizedNameSet(stapleExceptionNames)
	matchKeyByName     = buildMatchKeys(ingredientMatchGroups)
)

func normalizedNameSet(names []string) map[string]struct{} {
	out := make(map[string]struct{}, len(names))
	for _, name := range names {
		out[textnorm.NormalizePreservingAccents(name)] = struct{}{}
	}
	return out
}

func buildMatchKeys(groups [][]string) map[string]string {
	out := make(map[string]string)
	for _, group := range groups {
		key := textnorm.NormalizePreservingAccents(group[0])
		for _, name := range group {
			out[textnorm.NormalizePreservingAccents(name)] = key
		}
	}
	return out
}

// enrichIngredient is the single read-time enrichment for ingredients: derived avoid tags, then
// the staple flag and match key. Every store applies it, so callers never see a partial record.
func enrichIngredient(ing Ingredient) Ingredient {
	ing = withDerivedAvoidTags(ing)
	ing.Staple, ing.MatchKey = deriveIngredientTraits(ing)
	return ing
}

// deriveIngredientTraits reports whether ing is a staple and which match key it shares. Names are
// compared accent-sensitively. Ingredients outside every reviewed group match only themselves.
func deriveIngredientTraits(ing Ingredient) (bool, string) {
	name := textnorm.NormalizePreservingAccents(ing.Name)
	staple := false
	if _, excluded := stapleExceptionSet[name]; !excluded {
		_, byCategory := stapleCategories[ing.Category]
		_, byName := stapleNameSet[name]
		staple = byCategory || byName
	}
	key, grouped := matchKeyByName[name]
	if !grouped {
		key = ing.ID
	}
	return staple, key
}
