BEGIN;

CREATE TABLE IF NOT EXISTS ingredients (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    search_name TEXT NOT NULL,
    aliases JSONB NOT NULL DEFAULT '[]'::jsonb,
    state TEXT NOT NULL,
    state_label TEXT NOT NULL,
    category TEXT NOT NULL,
    avoid_tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    default_unit TEXT NOT NULL,
    supported_units JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ingredient_unit_conversions (
    ingredient_id TEXT NOT NULL REFERENCES ingredients(id) ON DELETE CASCADE,
    unit TEXT NOT NULL,
    grams_per_unit DOUBLE PRECISION NOT NULL CHECK (grams_per_unit > 0),
    basis_note TEXT NOT NULL,
    PRIMARY KEY (ingredient_id, unit)
);

CREATE TABLE IF NOT EXISTS nutrition_profiles (
    ingredient_id TEXT PRIMARY KEY REFERENCES ingredients(id) ON DELETE CASCADE,
    source_code TEXT NOT NULL,
    source_name TEXT NOT NULL,
    source_version TEXT NOT NULL,
    food_state TEXT NOT NULL,
    edible_portion_factor DOUBLE PRECISION NOT NULL DEFAULT 1.0 CHECK (edible_portion_factor > 0 AND edible_portion_factor <= 1.0),
    kcal_per_100g DOUBLE PRECISION NOT NULL CHECK (kcal_per_100g >= 0),
    protein_g_per_100g DOUBLE PRECISION NOT NULL CHECK (protein_g_per_100g >= 0),
    carbs_g_per_100g DOUBLE PRECISION NOT NULL CHECK (carbs_g_per_100g >= 0),
    fat_g_per_100g DOUBLE PRECISION NOT NULL CHECK (fat_g_per_100g >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS recipes (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    search_text TEXT NOT NULL,
    summary TEXT,
    category TEXT NOT NULL,
    difficulty TEXT,
    spice_level TEXT NOT NULL DEFAULT 'none',
    total_minutes INT CHECK (total_minutes IS NULL OR total_minutes > 0),
    default_servings INT NOT NULL CHECK (default_servings > 0),
    editorial_order INT NOT NULL DEFAULT 0,
    image_url TEXT,
    image_alt TEXT,
    image_source_url TEXT,
    image_license TEXT,
    image_attribution TEXT,
    source TEXT,
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    tips JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS recipe_ingredients (
    id TEXT PRIMARY KEY,
    recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    line_order INT NOT NULL,
    ingredient_id TEXT NOT NULL REFERENCES ingredients(id),
    display_name TEXT NOT NULL,
    quantity DOUBLE PRECISION CHECK (quantity IS NULL OR quantity > 0),
    unit TEXT,
    note TEXT,
    role TEXT NOT NULL,
    UNIQUE (recipe_id, line_order)
);

CREATE TABLE IF NOT EXISTS cooking_steps (
    id TEXT PRIMARY KEY,
    recipe_id TEXT NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    step_order INT NOT NULL CHECK (step_order > 0),
    instruction TEXT NOT NULL,
    image_url TEXT,
    UNIQUE (recipe_id, step_order)
);

CREATE TABLE IF NOT EXISTS collections (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    description TEXT,
    cover_url TEXT,
    recipe_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    editorial_order INT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_ingredients_search_name ON ingredients (search_name);
CREATE INDEX IF NOT EXISTS idx_recipes_category_minutes ON recipes (category, total_minutes);
CREATE INDEX IF NOT EXISTS idx_recipe_ingredients_recipe_id ON recipe_ingredients (recipe_id);
CREATE INDEX IF NOT EXISTS idx_recipe_ingredients_ingredient_id ON recipe_ingredients (ingredient_id);

COMMIT;
