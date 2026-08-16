import pytest

from app.models.diary import DiaryEntryCreate, DiaryEntryUpdate
from app.models.food import FoodCreate, NutrientsPer100
from app.models.recipe import RecipeCreate, RecipeIngredientInput
from app.models.weight import WeightEntryCreate


def test_nutrients_default_to_unknown():
    """Unset nutrients are None (not measured), never 0 (measured as zero)."""
    n = NutrientsPer100()
    assert n.calories_kcal is None
    assert n.protein_g is None
    assert n.niacin_mg is None
    assert n.caffeine_mg is None
    assert n.riboflavin_mg is None
    assert n.beta_carotene_ug is None
    assert n.vitamin_d3_ug is None
    assert n.gamma_tocopherol_mg is None


def test_nutrients_keep_explicit_zero():
    n = NutrientsPer100(calories_kcal=0, protein_g=1.5, beta_carotene_ug=0)
    assert n.calories_kcal == 0
    assert n.protein_g == 1.5
    assert n.fiber_g is None
    assert n.beta_carotene_ug == 0


def test_food_create_minimal():
    f = FoodCreate(name="Banana", source="custom")
    assert f.name == "Banana"
    assert f.brand is None


def test_food_create_rejects_invalid_source():
    with pytest.raises(ValueError):
        FoodCreate(name="X", source="invalid")


def test_diary_entry_create():
    e = DiaryEntryCreate(food_id=1, amount=1.5, unit="cup", meal_type="breakfast")
    assert e.meal_type == "breakfast"
    assert e.amount_method == "unspecified"


def test_diary_entry_create_preserves_complete_custom_unit():
    entry = DiaryEntryCreate(
        food_id=1,
        amount=58.5,
        unit="g",
        meal_type="breakfast",
        custom_quantity=1.5,
        custom_unit_name="  slices  ",
    )

    assert entry.custom_quantity == 1.5
    assert entry.custom_unit_name == "slices"


def test_diary_entry_create_rejects_incomplete_custom_unit():
    with pytest.raises(ValueError, match="must be provided together"):
        DiaryEntryCreate(
            food_id=1,
            amount=58.5,
            unit="g",
            meal_type="breakfast",
            custom_quantity=1.5,
        )


def test_diary_entry_update_rejects_partial_custom_unit_change():
    with pytest.raises(ValueError, match="must be updated together"):
        DiaryEntryUpdate(custom_unit_name="slices")


def test_diary_entry_rejects_invalid_meal_type():
    with pytest.raises(ValueError):
        DiaryEntryCreate(food_id=1, amount=1, unit="g", meal_type="brunch")


def test_recipe_create():
    r = RecipeCreate(
        name="Oatmeal",
        servings=2,
        total_weight_g=400,
        ingredients=[
            RecipeIngredientInput(food_id=1, amount=100, unit="g"),
            RecipeIngredientInput(food_id=2, amount=200, unit="ml"),
        ],
    )
    assert len(r.ingredients) == 2


def test_weight_entry_create():
    w = WeightEntryCreate(weight_kg=85.5, date="2026-05-19")
    assert w.weight_kg == 85.5
