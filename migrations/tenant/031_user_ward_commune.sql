-- Keep historical province/city and specific address values intact.
ALTER TABLE users ADD COLUMN ward_commune text;
