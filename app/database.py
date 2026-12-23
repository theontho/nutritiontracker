import sqlite3
from pathlib import Path

from app.config import settings
from app.sources import FOOD_SOURCES


def get_connection(db_path: Path | None = None) -> sqlite3.Connection:
    path = db_path or settings.db_path
    path.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(str(path), check_same_thread=False)
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA journal_mode=WAL")
    conn.execute("PRAGMA synchronous=NORMAL")
    conn.execute("PRAGMA foreign_keys=ON")
    conn.execute("PRAGMA busy_timeout=5000")
    conn.execute("PRAGMA cache_size=-65536")
    conn.execute("PRAGMA temp_store=MEMORY")
    conn.execute("PRAGMA mmap_size=268435456")
    return conn


def init_schema(conn: sqlite3.Connection) -> None:
    conn.executescript("""
        CREATE TABLE IF NOT EXISTS users (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            name TEXT NOT NULL,
            token_hash TEXT UNIQUE,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE TABLE IF NOT EXISTS food_sources (
            code TEXT PRIMARY KEY,
            label TEXT NOT NULL,
            publisher TEXT NOT NULL,
            tier INTEGER NOT NULL,
            data_method TEXT NOT NULL DEFAULT 'unspecified'
                CHECK(data_method IN ('database-matched', 'label-derived',
                    'recipe-calculated', 'user-entered', 'unspecified')),
            license TEXT NOT NULL,
            url TEXT NOT NULL DEFAULT '',
            citation TEXT,
            dataset_version TEXT,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE TABLE IF NOT EXISTS foods (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            source TEXT NOT NULL REFERENCES food_sources(code),
            source_code TEXT,
            owner_user_id INTEGER REFERENCES users(id),
            is_private INTEGER NOT NULL DEFAULT 0 CHECK(is_private IN (0, 1)),
            name TEXT NOT NULL,
            brand TEXT,
            barcode TEXT,
            image_url TEXT,
            serving_quantity REAL,
            serving_unit TEXT,
            serving_size_text TEXT,
            ingredients_text TEXT,
            allergens_tags TEXT NOT NULL DEFAULT '[]',
            dietary_tags TEXT NOT NULL DEFAULT '[]',
            categories_tags TEXT NOT NULL DEFAULT '[]',
            labels_tags TEXT NOT NULL DEFAULT '[]',
            countries_tags TEXT NOT NULL DEFAULT '[]',
            nutriscore_grade TEXT,
            nova_group INTEGER,
            product_quantity REAL,
            product_quantity_unit TEXT,
            base_quantity REAL NOT NULL DEFAULT 100,
            base_unit TEXT NOT NULL DEFAULT 'g',
            density_g_per_ml REAL,
            water_g REAL,
            ash_g REAL,
            alcohol_g REAL,
            beta_hydroxybutyrate_g REAL,
            oxalate_mg REAL,
            phytate_mg REAL,
            calories_kcal REAL,
            energy_kj REAL,
            protein_g REAL,
            carbs_g REAL,
            net_carbs_g REAL,
            starch_g REAL,
            fat_g REAL,
            sugar_g REAL,
            allulose_g REAL,
            fructose_g REAL,
            galactose_g REAL,
            glucose_g REAL,
            lactose_g REAL,
            maltose_g REAL,
            sucrose_g REAL,
            sugar_alcohol_g REAL,
            added_sugar_g REAL,
            saturated_fat_g REAL,
            trans_fat_g REAL,
            monounsaturated_fat_g REAL,
            polyunsaturated_fat_g REAL,
            omega_3_g REAL,
            alpha_linolenic_acid_g REAL,
            dha_g REAL,
            epa_g REAL,
            omega_6_g REAL,
            arachidonic_acid_g REAL,
            linoleic_acid_g REAL,
            butyric_acid_g REAL,
            caproic_acid_g REAL,
            caprylic_acid_g REAL,
            capric_acid_g REAL,
            lauric_acid_g REAL,
            myristic_acid_g REAL,
            pentadecylic_acid_g REAL,
            palmitic_acid_g REAL,
            margaric_acid_g REAL,
            stearic_acid_g REAL,
            arachidic_acid_g REAL,
            behenic_acid_g REAL,
            lignoceric_acid_g REAL,
            myristoleic_acid_g REAL,
            pentadecenoic_acid_g REAL,
            palmitoleic_acid_g REAL,
            sapienic_acid_g REAL,
            heptadecenoic_acid_g REAL,
            oleic_acid_g REAL,
            oleic_acid_cis_g REAL,
            gondoic_acid_g REAL,
            docosenoic_acid_g REAL,
            erucic_acid_g REAL,
            nervonic_acid_g REAL,
            pufa_18_2_g REAL,
            conjugated_linoleic_acid_g REAL,
            pufa_18_3_g REAL,
            gamma_linolenic_acid_g REAL,
            pufa_18_3i_g REAL,
            stearidonic_acid_g REAL,
            eicosadienoic_acid_g REAL,
            pufa_20_3_g REAL,
            eicosatrienoic_acid_g REAL,
            dihomo_gamma_linolenic_acid_g REAL,
            adrenic_acid_g REAL,
            dpa_g REAL,
            trans_monoenoic_fat_g REAL,
            trans_palmitoleic_acid_g REAL,
            trans_oleic_acid_g REAL,
            trans_erucic_acid_g REAL,
            trans_linoleic_acid_g REAL,
            trans_polyenoic_fat_g REAL,
            fiber_g REAL,
            insoluble_fiber_g REAL,
            soluble_fiber_g REAL,
            cholesterol_mg REAL,
            phytosterol_mg REAL,
            caffeine_mg REAL,
            theobromine_mg REAL,
            betaine_mg REAL,
            sodium_mg REAL,
            potassium_mg REAL,
            calcium_mg REAL,
            iron_mg REAL,
            magnesium_mg REAL,
            zinc_mg REAL,
            phosphorus_mg REAL,
            copper_mg REAL,
            manganese_mg REAL,
            selenium_ug REAL,
            chromium_ug REAL,
            fluoride_ug REAL,
            iodine_ug REAL,
            molybdenum_ug REAL,
            vitamin_a_ug REAL,
            vitamin_a_iu REAL,
            retinol_ug REAL,
            beta_carotene_ug REAL,
            cis_beta_carotene_ug REAL,
            trans_beta_carotene_ug REAL,
            alpha_carotene_ug REAL,
            gamma_carotene_ug REAL,
            beta_cryptoxanthin_ug REAL,
            alpha_cryptoxanthin_ug REAL,
            lycopene_ug REAL,
            cis_lycopene_ug REAL,
            trans_lycopene_ug REAL,
            lutein_ug REAL,
            lutein_zeaxanthin_ug REAL,
            cis_lutein_zeaxanthin_ug REAL,
            vitamin_c_mg REAL,
            vitamin_d_ug REAL,
            vitamin_d_iu REAL,
            vitamin_d2_ug REAL,
            vitamin_d3_ug REAL,
            vitamin_d3_25_hydroxy_ug REAL,
            vitamin_d4_ug REAL,
            vitamin_e_mg REAL,
            vitamin_e_added_mg REAL,
            beta_tocopherol_mg REAL,
            gamma_tocopherol_mg REAL,
            delta_tocopherol_mg REAL,
            alpha_tocotrienol_mg REAL,
            beta_tocotrienol_mg REAL,
            gamma_tocotrienol_mg REAL,
            delta_tocotrienol_mg REAL,
            vitamin_k_ug REAL,
            dihydrophylloquinone_ug REAL,
            menaquinone_4_ug REAL,
            menaquinone_7_ug REAL,
            thiamin_mg REAL,
            riboflavin_mg REAL,
            vitamin_b6_mg REAL,
            vitamin_b12_ug REAL,
            niacin_mg REAL,
            pantothenic_acid_mg REAL,
            biotin_ug REAL,
            folate_ug REAL,
            folic_acid_ug REAL,
            folate_food_ug REAL,
            folate_dfe_ug REAL,
            folate_5_mthf_ug REAL,
            folate_10_formyl_ug REAL,
            folate_5_formyl_ug REAL,
            vitamin_b12_added_ug REAL,
            choline_mg REAL,
            choline_free_mg REAL,
            choline_phosphocholine_mg REAL,
            choline_phosphatidylcholine_mg REAL,
            choline_glycerophosphocholine_mg REAL,
            choline_sphingomyelin_mg REAL,
            alanine_g REAL,
            arginine_g REAL,
            aspartic_acid_g REAL,
            cystine_g REAL,
            glutamic_acid_g REAL,
            glycine_g REAL,
            histidine_g REAL,
            hydroxyproline_g REAL,
            isoleucine_g REAL,
            leucine_g REAL,
            lysine_g REAL,
            methionine_g REAL,
            phenylalanine_g REAL,
            proline_g REAL,
            serine_g REAL,
            threonine_g REAL,
            tryptophan_g REAL,
            tyrosine_g REAL,
            valine_g REAL,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE TABLE IF NOT EXISTS diary_entries (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            date TEXT NOT NULL,
            meal_type TEXT NOT NULL CHECK(meal_type IN ('breakfast','lunch','dinner','snack')),
            food_id INTEGER NOT NULL REFERENCES foods(id),
            food_snapshot TEXT NOT NULL,
            food_name TEXT NOT NULL DEFAULT '',
            amount REAL NOT NULL,
            unit TEXT NOT NULL,
            grams REAL NOT NULL,
            amount_method TEXT NOT NULL DEFAULT 'unspecified'
                CHECK(amount_method IN ('measured','estimated','unspecified')),
            custom_quantity REAL
                CHECK(custom_quantity IS NULL OR custom_quantity > 0),
            custom_unit_name TEXT
                CHECK(custom_unit_name IS NULL OR
                    length(trim(custom_unit_name)) BETWEEN 1 AND 64),
            nutrients_total TEXT NOT NULL,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now')),
            CHECK((custom_quantity IS NULL) = (custom_unit_name IS NULL))
        );

        CREATE TABLE IF NOT EXISTS recipes (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            is_private INTEGER NOT NULL DEFAULT 0 CHECK(is_private IN (0, 1)),
            name TEXT NOT NULL,
            servings REAL NOT NULL,
            total_weight_g REAL NOT NULL,
            ingredients TEXT NOT NULL,
            nutrients_per_100 TEXT NOT NULL,
            nutrients_per_serving TEXT NOT NULL,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE TABLE IF NOT EXISTS kitchen_inventory_items (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            canonical_name TEXT NOT NULL,
            display_name TEXT NOT NULL,
            status TEXT NOT NULL CHECK(status IN ('have','use_soon','maybe','out','staple')),
            location TEXT CHECK(location IN ('fridge','freezer','pantry','other')),
            category TEXT,
            notes TEXT,
            last_confirmed_at TEXT NOT NULL DEFAULT (datetime('now')),
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now')),
            UNIQUE(user_id, canonical_name)
        );

        CREATE TABLE IF NOT EXISTS favorite_meals (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            is_private INTEGER NOT NULL DEFAULT 0 CHECK(is_private IN (0, 1)),
            name TEXT NOT NULL,
            tags TEXT NOT NULL DEFAULT '[]',
            prep_time_minutes INTEGER,
            effort TEXT CHECK(effort IN ('low','medium','high')),
            favorite_score INTEGER NOT NULL DEFAULT 0,
            nutrition_template_id INTEGER,
            last_made_at TEXT,
            times_made INTEGER NOT NULL DEFAULT 0,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE TABLE IF NOT EXISTS favorite_meal_ingredients (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            meal_id INTEGER NOT NULL REFERENCES favorite_meals(id) ON DELETE CASCADE,
            canonical_name TEXT NOT NULL,
            display_name TEXT NOT NULL,
            role TEXT NOT NULL CHECK(role IN ('required','optional','substitution')),
            category TEXT,
            created_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE TABLE IF NOT EXISTS shopping_list_items (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            canonical_name TEXT NOT NULL,
            display_name TEXT NOT NULL,
            checked INTEGER NOT NULL DEFAULT 0,
            source TEXT NOT NULL CHECK(source IN ('manual','meal_plan','inventory','staple_refresh','suggestion')),
            linked_meal_ids TEXT NOT NULL DEFAULT '[]',
            notes TEXT,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now')),
            UNIQUE(user_id, canonical_name)
        );

        CREATE INDEX IF NOT EXISTS idx_kitchen_inventory_user_status
            ON kitchen_inventory_items(user_id, status);
        CREATE INDEX IF NOT EXISTS idx_favorite_meals_user
            ON favorite_meals(user_id);
        CREATE INDEX IF NOT EXISTS idx_favorite_meal_ingredients_meal
            ON favorite_meal_ingredients(meal_id);
        CREATE INDEX IF NOT EXISTS idx_shopping_list_user_checked
            ON shopping_list_items(user_id, checked);

        CREATE TABLE IF NOT EXISTS weight_entries (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            date TEXT NOT NULL,
            weight_kg REAL NOT NULL,
            notes TEXT,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE INDEX IF NOT EXISTS idx_foods_barcode ON foods(barcode);
        CREATE INDEX IF NOT EXISTS idx_foods_source ON foods(source);
        CREATE INDEX IF NOT EXISTS idx_foods_owner ON foods(owner_user_id);
        CREATE INDEX IF NOT EXISTS idx_foods_source_code ON foods(source, source_code);
        CREATE UNIQUE INDEX IF NOT EXISTS idx_foods_source_code_unique ON foods(source, source_code) WHERE source_code IS NOT NULL;
        CREATE INDEX IF NOT EXISTS idx_diary_user_date ON diary_entries(user_id, date);
        CREATE INDEX IF NOT EXISTS idx_diary_food_name ON diary_entries(user_id, food_name);
        CREATE INDEX IF NOT EXISTS idx_weight_user_date ON weight_entries(user_id, date);

        CREATE TABLE IF NOT EXISTS journal_entries (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            date TEXT NOT NULL,
            body TEXT NOT NULL,
            tags TEXT NOT NULL DEFAULT '[]',
            mood_score INTEGER,
            stress_score INTEGER,
            sleep_quality INTEGER,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE INDEX IF NOT EXISTS idx_journal_user_date ON journal_entries(user_id, date);

        CREATE TABLE IF NOT EXISTS event_types (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            is_private INTEGER NOT NULL DEFAULT 0 CHECK(is_private IN (0, 1)),
            measurement_kind TEXT NOT NULL DEFAULT 'generic'
                CHECK(measurement_kind IN
                    ('generic', 'bristol_stool', 'urine_color', 'mood')),
            name TEXT NOT NULL,
            unit TEXT,
            notes TEXT,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE UNIQUE INDEX IF NOT EXISTS idx_event_types_user_name
            ON event_types(user_id, name);

        CREATE TABLE IF NOT EXISTS events (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            event_type_id INTEGER NOT NULL REFERENCES event_types(id),
            date TEXT NOT NULL,
            at TEXT,
            value REAL,
            unit TEXT,
            notes TEXT,
            mood TEXT CHECK(mood IS NULL OR json_valid(mood)),
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE INDEX IF NOT EXISTS idx_events_user_date ON events(user_id, date);
        CREATE INDEX IF NOT EXISTS idx_events_type ON events(event_type_id);

        CREATE TABLE IF NOT EXISTS step_observations (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            source TEXT NOT NULL,
            observed_at TEXT NOT NULL,
            local_date TEXT NOT NULL,
            period_start TEXT NOT NULL,
            period_end TEXT NOT NULL,
            steps_total_today INTEGER NOT NULL,
            timezone TEXT NOT NULL,
            raw_payload TEXT NOT NULL,
            created_at TEXT NOT NULL DEFAULT (datetime('now'))
        );

        CREATE TABLE IF NOT EXISTS daily_activity (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            user_id INTEGER NOT NULL DEFAULT 1,
            date TEXT NOT NULL,
            source TEXT NOT NULL,
            steps INTEGER NOT NULL,
            last_observed_at TEXT NOT NULL,
            anomaly_flag INTEGER NOT NULL DEFAULT 0,
            created_at TEXT NOT NULL DEFAULT (datetime('now')),
            updated_at TEXT NOT NULL DEFAULT (datetime('now')),
            UNIQUE(user_id, date, source)
        );

        CREATE INDEX IF NOT EXISTS idx_step_obs_user_date ON step_observations(user_id, local_date);
        CREATE INDEX IF NOT EXISTS idx_daily_activity_user_date ON daily_activity(user_id, date);
    """)
    seed_default_user(conn)
    seed_food_sources(conn)


def seed_default_user(conn: sqlite3.Connection) -> None:
    """Ensure the user every unowned row is attributed to actually exists.

    Owned rows carry ``owner_user_id = settings.default_user_id``, and that
    column has a foreign key onto ``users``. Seeding a hardcoded id 1 while the
    deployment is configured for a different one leaves the configured user
    missing, so every write fails the constraint.
    """
    conn.execute(
        "INSERT OR IGNORE INTO users (id, name) VALUES (?, 'Default user')",
        (settings.default_user_id,),
    )
    conn.commit()


def seed_food_sources(conn: sqlite3.Connection) -> None:
    """Upsert the built-in data-source registry.

    Runs on every startup so a deployment picks up newly registered sources
    and refreshed licence or dataset-version metadata without a migration.
    """
    conn.executemany(
        """
        INSERT INTO food_sources
            (code, label, publisher, tier, data_method, license, url, citation,
             dataset_version)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(code) DO UPDATE SET
            label = excluded.label,
            publisher = excluded.publisher,
            tier = excluded.tier,
            data_method = excluded.data_method,
            license = excluded.license,
            url = excluded.url,
            citation = excluded.citation,
            dataset_version = excluded.dataset_version,
            updated_at = datetime('now')
        """,
        [
            (
                s.code,
                s.label,
                s.publisher,
                s.tier,
                s.data_method,
                s.license,
                s.url,
                s.citation,
                s.dataset_version,
            )
            for s in FOOD_SOURCES
        ],
    )
    conn.commit()
