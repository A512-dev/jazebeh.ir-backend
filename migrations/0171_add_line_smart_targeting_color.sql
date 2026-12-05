BEGIN;

ALTER TABLE line_numbers ADD COLUMN smart_targeting_color_selection text;
UPDATE line_numbers SET smart_targeting_color_selection = CASE WHEN provider = 'candoo' THEN 'black' ELSE 'white-then-pink' END;
ALTER TABLE line_numbers ALTER COLUMN smart_targeting_color_selection SET DEFAULT 'white-then-pink', ALTER COLUMN smart_targeting_color_selection SET NOT NULL;
ALTER TABLE line_numbers ADD CONSTRAINT chk_line_smart_targeting_color_selection CHECK (smart_targeting_color_selection IN ('black', 'white-then-pink'));

COMMIT;
