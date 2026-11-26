-- THPT 2025 exam format: "Đúng/Sai" sets (4 statements judged one by one) and numeric short answers.
ALTER TABLE questions DROP CONSTRAINT questions_type_check;
ALTER TABLE questions ADD CONSTRAINT questions_type_check CHECK(type IN('SINGLE_CHOICE','MULTIPLE_CHOICE','TRUE_FALSE','TRUE_FALSE_SET','SHORT_ANSWER','ESSAY'));
