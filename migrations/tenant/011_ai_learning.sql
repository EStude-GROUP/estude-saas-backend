-- AI output is private until explicitly approved by its owning teacher.
CREATE TABLE ai_question_settings (
 owner_key text PRIMARY KEY, levels jsonb NOT NULL CHECK(jsonb_typeof(levels)='array'),
 max_questions integer NOT NULL DEFAULT 100 CHECK(max_questions BETWEEN 1 AND 100),
 default_quantity integer NOT NULL DEFAULT 5 CHECK(default_quantity BETWEEN 1 AND 100),
 updated_by uuid NOT NULL REFERENCES users(id), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ai_question_drafts (
 teacher_id uuid PRIMARY KEY REFERENCES users(id), payload jsonb NOT NULL,
 version bigint NOT NULL CHECK(version>0), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE ai_operations (
 id uuid PRIMARY KEY, owner_id uuid NOT NULL REFERENCES users(id), kind text NOT NULL,
 client_key text NOT NULL, input_hash text NOT NULL, reservation_id uuid NOT NULL,
 status text NOT NULL CHECK(status IN('RUNNING','COMPLETED','FAILED','CANCELLED')),
 lease_token uuid NOT NULL, lease_until timestamptz NOT NULL, result jsonb,
 model text NOT NULL, embedding_model text NOT NULL, input_tokens integer NOT NULL DEFAULT 0 CHECK(input_tokens>=0), output_tokens integer NOT NULL DEFAULT 0 CHECK(output_tokens>=0),
 error_code text, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(owner_id,client_key)
);
CREATE INDEX ai_operations_expired ON ai_operations(lease_until) WHERE status='RUNNING';
CREATE TABLE generated_questions (
 id uuid PRIMARY KEY, teacher_id uuid NOT NULL REFERENCES users(id), material_id uuid NOT NULL REFERENCES learning_materials(id),
 operation_id uuid NOT NULL REFERENCES ai_operations(id), subject_id uuid NOT NULL REFERENCES subjects(id), topic_id uuid REFERENCES topics(id),
 payload jsonb NOT NULL, status text NOT NULL CHECK(status IN('PENDING','APPROVED','REJECTED')),
 approved_question_id uuid UNIQUE REFERENCES questions(id), revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK((status='APPROVED')=(approved_question_id IS NOT NULL))
);
CREATE INDEX generated_owner ON generated_questions(teacher_id,material_id,created_at);
CREATE TABLE ai_document_chunks (
 id uuid PRIMARY KEY, material_id uuid NOT NULL REFERENCES learning_materials(id), owner_id uuid NOT NULL REFERENCES users(id),
 source_hash text NOT NULL, model text NOT NULL, dimensions integer NOT NULL CHECK(dimensions=768), index_version text NOT NULL,
 chunk_index integer NOT NULL, page integer NOT NULL CHECK(page>0), content text NOT NULL, content_hash text NOT NULL,
 embedding extensions.vector(768) NOT NULL,
 UNIQUE(material_id,source_hash,model,index_version,chunk_index)
);
CREATE INDEX ai_chunks_material ON ai_document_chunks(material_id,source_hash,model,index_version);
-- Exact cosine retrieval within a small (max 128 chunks) owner/material scope
-- deliberately avoids global approximate-neighbor recall and cross-tenant indexes.
CREATE TABLE ai_audits (
 id uuid PRIMARY KEY, actor_id uuid REFERENCES users(id), aggregate_id uuid NOT NULL,
 action text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE questions DROP CONSTRAINT questions_origin_check;
ALTER TABLE questions ADD CHECK(origin IN('MANUAL','AI'));
ALTER TABLE questions ADD COLUMN source_material_id uuid REFERENCES learning_materials(id);
ALTER TABLE questions ADD COLUMN source jsonb;
ALTER TABLE questions ADD CHECK(origin<>'AI' OR (source_material_id IS NOT NULL AND source IS NOT NULL AND jsonb_typeof(source)='object'));
