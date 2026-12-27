BEGIN;

CREATE TABLE line_number_revisions (
    id BIGSERIAL PRIMARY KEY,
    line_number_id INTEGER NOT NULL REFERENCES line_numbers(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision > 0),
    name VARCHAR(255),
    line_number VARCHAR(50) NOT NULL,
    provider VARCHAR(32) NOT NULL,
    usage_type VARCHAR(32) NOT NULL,
    smart_targeting_color_selection TEXT NOT NULL,
    price_factor NUMERIC(10,4) NOT NULL,
    priority INTEGER,
    is_active BOOLEAN,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uk_line_number_revision UNIQUE (line_number_id, revision)
);

INSERT INTO line_number_revisions
    (line_number_id, revision, name, line_number, provider, usage_type,
     smart_targeting_color_selection, price_factor, priority, is_active, created_at, updated_at)
SELECT id, 1, name, line_number, provider, usage_type,
       smart_targeting_color_selection, price_factor, priority, is_active, created_at, updated_at
FROM line_numbers;

COMMIT;
