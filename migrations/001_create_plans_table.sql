CREATE TABLE IF NOT EXISTS "plans" (
  "id"              UUID   PRIMARY KEY DEFAULT gen_random_uuid(),
  "label"           VARCHAR(100) NOT NULL,
  "description"     VARCHAR(1024) NOT NULL,
  "price_in_inr"    NUMERIC NOT NULL,
  "price_in_dollar" NUMERIC NOT NULL
);