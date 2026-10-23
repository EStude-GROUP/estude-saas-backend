-- Existing restricted control login can create prices and edit catalogue settings.
ALTER TABLE platform.plans ADD COLUMN revision bigint NOT NULL DEFAULT 1 CHECK(revision > 0);
GRANT INSERT ON platform.plan_prices TO estude_control;
