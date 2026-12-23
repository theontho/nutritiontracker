#!/bin/sh
set -e

DB_PATH="${NT_DB_PATH:-data/nutrition.db}"
mkdir -p "$(dirname "$DB_PATH")"

if [ ! -f "$DB_PATH" ] || [ "${NT_FORCE_SEED:-0}" = "1" ]; then
    echo "Seeding database..."

    if [ -n "$USDA_DATA_PATH" ] && [ -e "$USDA_DATA_PATH" ]; then
        echo "Importing USDA FoodData Central from $USDA_DATA_PATH..."
        nutritiontracker import usda "$USDA_DATA_PATH" --db "$DB_PATH"
    else
        echo "USDA_DATA_PATH not set or file not found, skipping USDA import."
    fi

    if [ -n "$OFF_DATA_PATH" ] && [ -e "$OFF_DATA_PATH" ]; then
        echo "Importing OpenFoodFacts from $OFF_DATA_PATH..."
        nutritiontracker import off "$OFF_DATA_PATH" --db "$DB_PATH"
    else
        echo "OFF_DATA_PATH not set or file not found, skipping OFF import."
    fi
else
    echo "Database already exists at $DB_PATH, skipping seed."
fi

echo "Starting server..."
exec nutritiontracker serve --host 0.0.0.0 --port 8000 --proxy-headers
