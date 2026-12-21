"""Build a local-only catalog fixture for Android category/API integration tests."""

import argparse
import json
from pathlib import Path


def main():
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, default=root / "bin/category-normalization/seed.json")
    args = parser.parse_args()
    dataset = json.loads((root / "data/seed.json").read_text(encoding="utf-8"))
    policy = json.loads((root / "internal/catalog/recipe_category_policy.json").read_text(encoding="utf-8"))
    for position, case in enumerate(policy["cases"]):
        recipe_id = "category-" + case["name"]
        lines = []
        for index, line in enumerate(case["ingredients"]):
            ingredient_id = f"{recipe_id}-i{index}"
            dataset["ingredients"].append({
                "id": ingredient_id, "name": line["name"], "state": "raw", "stateLabel": "Raw",
                "category": "others", "defaultUnit": "g", "supportedUnits": ["g"],
                "aliases": [], "avoidTags": [],
            })
            lines.append({
                "id": ingredient_id, "ingredientId": ingredient_id, "displayName": line["name"],
                "quantity": 100, "unit": "g", "role": "main" if line["primary"] else "optional",
            })
        if not lines:
            ingredient_id = recipe_id + "-water"
            dataset["ingredients"].append({
                "id": ingredient_id, "name": "Water", "state": "raw", "stateLabel": "Water",
                "category": "others", "defaultUnit": "ml", "supportedUnits": ["ml"],
                "aliases": [], "avoidTags": [],
            })
            lines = [{"id": ingredient_id, "ingredientId": ingredient_id, "displayName": "Water", "role": "to_taste"}]
        dataset["recipes"].append({
            "id": recipe_id, "title": case["title"], "category": case["sourceCategory"],
            "defaultServings": 2, "totalMinutes": 15, "editorialOrder": 100 + position,
            "spiceLevel": "none", "ingredients": lines,
            "steps": [{"id": recipe_id + "-step", "order": 1, "instruction": "Prepare and cook the ingredients."}],
            "tips": [], "tags": [], "source": "fixture:category-policy-v1",
        })
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(dataset, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"Wrote {len(dataset['recipes'])} recipes to {args.out}; source seed left unchanged.")


if __name__ == "__main__":
    main()
