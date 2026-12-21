"""Validate OpenAPI and the shared auth examples; optionally check Android's copy.

Install scripts/requirements-contract.txt, then run:
  python scripts/validate_auth_contract.py --android ../ComNhaLaCanh
"""
import argparse
import json
from pathlib import Path

import yaml
from jsonschema import Draft202012Validator, FormatChecker
from openapi_spec_validator import validate


class UniqueKeyLoader(yaml.SafeLoader):
    pass


def mapping(loader, node, deep=False):
    result = {}
    for key_node, value_node in node.value:
        key = loader.construct_object(key_node, deep=deep)
        if key in result:
            raise ValueError(f"Duplicate OpenAPI key: {key}")
        result[key] = loader.construct_object(value_node, deep=deep)
    return result


UniqueKeyLoader.add_constructor(yaml.resolver.BaseResolver.DEFAULT_MAPPING_TAG, mapping)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--android", type=Path)
    parser.add_argument("--dataset", type=Path, help="Check the Python pipeline category policy copy")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    spec = yaml.load((root / "openapi.yaml").read_text(encoding="utf-8"), Loader=UniqueKeyLoader)
    validate(spec)
    chat = spec["paths"]["/v1/chat"]["post"]
    assert chat["security"] == [{"BearerAuth": []}], "Chat must require an account"
    assert chat["responses"]["401"]["$ref"].endswith("/AuthUnauthenticated")
    for path, method in (("/v1/ingredients", "get"), ("/v1/recipes", "get"),
                         ("/v1/recipes/{id}", "get"), ("/v1/recommendations", "post")):
        assert not spec["paths"][path][method].get("security", spec.get("security", [])), f"Guest access changed: {path}"
    fixture = json.loads((root / "contracts/auth-v1.json").read_text(encoding="utf-8"))
    auth_count = len(fixture["cases"])
    notebook = json.loads((root / "contracts/notebook-v1.json").read_text(encoding="utf-8"))
    fixture["cases"].extend(notebook["cases"])
    offline = json.loads((root / "contracts/offline-recipes-v1.json").read_text(encoding="utf-8"))
    offline_schema = {"$ref": "#/components/schemas/RecipeDetail", "components": spec["components"]}
    offline_validator = Draft202012Validator(offline_schema, format_checker=FormatChecker())
    offline_count = 0
    for recipe in offline["recipes"]:
        offline_validator.validate(recipe["base"])
        for case in recipe["cases"]:
            offline_validator.validate({**recipe["base"], "selectedServings": case["servings"], "ingredients": case["ingredients"], "nutrition": case["nutrition"]})
            offline_count += 1
    for case in fixture["cases"]:
        operation = spec["paths"][case["path"]][case["method"].lower()]
        assert str(case["status"]) in operation["responses"], case["operation"]
        for direction in ("request", "response"):
            schema_name = case.get(direction + "Schema")
            if schema_name:
                schema = {"$ref": f"#/components/schemas/{schema_name}", "components": spec["components"]}
                Draft202012Validator(schema, format_checker=FormatChecker()).validate(case[direction])
        if "requestSchema" in case:
            expected_ref = f"#/components/schemas/{case['requestSchema']}"
            assert operation["requestBody"]["content"]["application/json"]["schema"]["$ref"] == expected_ref
        if "responseSchema" in case:
            response = operation["responses"][str(case["status"])]
            if "$ref" in response:
                response = spec["components"]["responses"][response["$ref"].rsplit("/", 1)[1]]
            assert response["content"]["application/json"]["schema"]["$ref"] == f"#/components/schemas/{case['responseSchema']}"
    categories = json.loads((root / "internal/catalog/recipe_category_policy.json").read_text(encoding="utf-8"))
    assert categories["version"] == 1 and categories["cases"]
    expected_categories = {"main", "soup", "vegetable", "other"}
    for schema_name in ("RecipeSummary", "RecipeDetail"):
        fields = spec["components"]["schemas"][schema_name]["properties"]
        assert set(fields["category"]["enum"]) == expected_categories
        assert fields["sourceCategory"]["type"] == "string"
    if args.dataset:
        target = args.dataset / "src/recipe_dataset/processing/recipe_category_policy.json"
        assert categories == json.loads(target.read_text(encoding="utf-8")), "Pipeline category policy drift"
    if args.android:
        for name in ("auth-v1.json", "auth-policy.json", "notebook-v1.json", "offline-recipes-v1.json"):
            source = json.loads((root / "contracts" / name).read_text(encoding="utf-8"))
            target = json.loads((args.android / "app/src/test/resources/contracts" / name).read_text(encoding="utf-8"))
            assert source == target, f"Android fixture drift: {name}"
    print(f"OpenAPI valid; {auth_count} auth, {len(notebook['cases'])} notebook and {offline_count} offline cases valid; Android fixture check: {bool(args.android)}")


if __name__ == "__main__":
    main()
