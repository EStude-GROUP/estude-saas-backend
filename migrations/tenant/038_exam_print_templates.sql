CREATE TABLE exam_print_templates (
 id uuid PRIMARY KEY,
 name text NOT NULL CHECK(char_length(name) BETWEEN 2 AND 100),
 config jsonb NOT NULL CHECK(jsonb_typeof(config)='object'),
 is_default boolean NOT NULL DEFAULT false,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 deleted_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX exam_print_template_name ON exam_print_templates(lower(name)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX exam_print_template_default ON exam_print_templates((true)) WHERE is_default AND deleted_at IS NULL;
CREATE TABLE exam_print_template_state(id integer PRIMARY KEY CHECK(id=1));
INSERT INTO exam_print_template_state VALUES(1);
CREATE TABLE exam_print_template_audits (
 id uuid PRIMARY KEY, template_id uuid NOT NULL REFERENCES exam_print_templates(id),
 actor_id uuid NOT NULL REFERENCES users(id), action text NOT NULL CHECK(action IN('SAVED','DELETED')),
 snapshot jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO exam_print_templates(id,name,is_default,config)
SELECT gen_random_uuid(),name,is_default,
 jsonb_build_object('title',title,'subtitle','','schoolMode','CURRENT','customSchoolName','',
  'dateMode','EXAM','customDate','','timeMode','HIDDEN','customTime','','durationMinutes',0,'fontSize',13,
  'showCandidateInfo',true,'showCode',true,'showQuestionCount',true,'showAnswerSheet',true,'showAnswerKey',true,
  'footerText','Thí sinh không được sử dụng tài liệu. Cán bộ coi kiểm tra không giải thích gì thêm.')
FROM (VALUES ('Mẫu đề chung','',true),('Kiểm tra giữa kỳ','KIỂM TRA GIỮA HỌC KỲ',false),('Kiểm tra cuối kỳ','KIỂM TRA CUỐI HỌC KỲ',false)) AS defaults(name,title,is_default);
