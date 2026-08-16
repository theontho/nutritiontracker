from datetime import datetime

from app.repositories.foods import FoodRepository


def _seed(db):
    repo = FoodRepository(db)
    repo.ensure_fts()
    return repo.create(
        source="custom",
        name="Banana",
        calories_kcal=89,
        protein_g=1.1,
        carbs_g=22.8,
        fat_g=0.3,
        serving_quantity=118,
        serving_unit="g",
    )


def test_create_diary_entry(client, db):
    fid = _seed(db)
    r = client.post(
        "/diary/2026-05-19/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    assert r.status_code == 201
    assert r.json()["grams"] == 100
    assert r.json()["nutrients_total"]["calories_kcal"] == 89
    created_at = datetime.fromisoformat(r.json()["created_at"])
    assert created_at.utcoffset() is not None
    assert created_at.utcoffset().total_seconds() == 0


def test_create_diary_entry_records_measured_portion(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 118,
            "unit": "g",
            "meal_type": "breakfast",
            "amount_method": "measured",
        },
    )

    assert response.status_code == 201
    assert response.json()["amount_method"] == "measured"


def test_create_diary_entry_preserves_custom_portion(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 58.5,
            "unit": "g",
            "meal_type": "breakfast",
            "custom_quantity": 1.5,
            "custom_unit_name": "slices",
        },
    )

    assert response.status_code == 201
    assert response.json()["custom_quantity"] == 1.5
    assert response.json()["custom_unit_name"] == "slices"
    assert response.json()["amount"] == 58.5
    assert response.json()["unit"] == "g"
    assert response.json()["grams"] == 58.5


def test_create_diary_entry_rejects_incomplete_custom_portion(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 58.5,
            "unit": "g",
            "meal_type": "breakfast",
            "custom_quantity": 1.5,
        },
    )

    assert response.status_code == 422
    assert "must be provided together" in response.text


def test_create_diary_entry_preserves_explicit_occurrence_time(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 100,
            "unit": "g",
            "meal_type": "breakfast",
            "eaten_at": "2026-05-19T08:15:00-07:00",
        },
    )

    assert response.status_code == 201
    assert response.json()["created_at"] == "2026-05-19T15:15:00Z"


def test_create_diary_entry_rejects_mismatched_occurrence_date(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 100,
            "unit": "g",
            "meal_type": "breakfast",
            "eaten_at": "2026-05-18T23:15:00-07:00",
        },
    )

    assert response.status_code == 422
    assert "must match" in response.json()["detail"]


def test_list_diary(client, db):
    fid = _seed(db)
    client.post(
        "/diary/2026-05-19/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    r = client.get("/diary/2026-05-19")
    assert r.status_code == 200
    assert len(r.json()) == 1
    assert datetime.fromisoformat(r.json()[0]["created_at"]).utcoffset() is not None


def test_update_diary_entry(client, db):
    fid = _seed(db)
    r = client.post(
        "/diary/2026-05-19/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    eid = r.json()["id"]
    r2 = client.patch(f"/diary/entries/{eid}", json={"amount": 200, "unit": "g"})
    assert r2.status_code == 200
    assert r2.json()["grams"] == 200


def test_update_diary_entry_records_estimated_portion(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 1,
            "unit": "serving",
            "meal_type": "breakfast",
        },
    )
    entry_id = response.json()["id"]

    updated = client.patch(
        f"/diary/entries/{entry_id}",
        json={"amount_method": "estimated"},
    )

    assert updated.status_code == 200
    assert updated.json()["amount_method"] == "estimated"


def test_update_diary_entry_sets_and_clears_custom_portion(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 58.5,
            "unit": "g",
            "meal_type": "breakfast",
        },
    )
    entry_id = response.json()["id"]

    updated = client.patch(
        f"/diary/entries/{entry_id}",
        json={"custom_quantity": 1.5, "custom_unit_name": "slices"},
    )
    assert updated.status_code == 200
    assert updated.json()["custom_quantity"] == 1.5
    assert updated.json()["custom_unit_name"] == "slices"

    cleared = client.patch(
        f"/diary/entries/{entry_id}",
        json={"custom_quantity": None, "custom_unit_name": None},
    )
    assert cleared.status_code == 200
    assert cleared.json()["custom_quantity"] is None
    assert cleared.json()["custom_unit_name"] is None


def test_update_diary_entry_corrects_date_and_occurrence_time(client, db):
    fid = _seed(db)
    response = client.post(
        "/diary/2026-05-19/entries",
        json={
            "food_id": fid,
            "amount": 1,
            "unit": "serving",
            "meal_type": "breakfast",
        },
    )
    entry_id = response.json()["id"]

    updated = client.patch(
        f"/diary/entries/{entry_id}",
        json={"eaten_at": "2026-05-18T20:00:00-07:00"},
    )

    assert updated.status_code == 200
    assert updated.json()["date"] == "2026-05-18"
    assert updated.json()["created_at"] == "2026-05-19T03:00:00Z"


def test_delete_diary_entry(client, db):
    fid = _seed(db)
    r = client.post(
        "/diary/2026-05-19/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    eid = r.json()["id"]
    r2 = client.delete(f"/diary/entries/{eid}")
    assert r2.status_code == 204


def test_search_diary_returns_matching_entries(client, db):
    fid = _seed(db)
    client.post(
        "/diary/2026-05-01/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    r = client.get("/diary/search?q=Banana")
    assert r.status_code == 200
    assert len(r.json()) == 1
    assert r.json()[0]["food_name"] == "Banana"


def test_search_diary_is_case_insensitive(client, db):
    fid = _seed(db)
    client.post(
        "/diary/2026-05-01/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    r = client.get("/diary/search?q=banana")
    assert r.status_code == 200
    assert len(r.json()) == 1
    assert r.json()[0]["food_name"] == "Banana"


def test_search_diary_returns_empty_for_no_match(client, db):
    fid = _seed(db)
    client.post(
        "/diary/2026-05-01/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    r = client.get("/diary/search?q=xyz_no_match")
    assert r.status_code == 200
    assert r.json() == []


def test_create_entry_response_includes_food_name(client, db):
    fid = _seed(db)
    r = client.post(
        "/diary/2026-05-01/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    assert r.status_code == 201
    assert r.json()["food_name"] == "Banana"


def test_search_diary_empty_q_returns_all_entries(client, db):
    """An empty q string matches everything — intentional behavior for personal-scale use."""
    fid = _seed(db)
    client.post(
        "/diary/2026-05-01/entries",
        json={"food_id": fid, "amount": 100, "unit": "g", "meal_type": "breakfast"},
    )
    client.post(
        "/diary/2026-05-02/entries",
        json={"food_id": fid, "amount": 50, "unit": "g", "meal_type": "lunch"},
    )
    r = client.get("/diary/search?q=")
    assert r.status_code == 200
    assert len(r.json()) == 2
