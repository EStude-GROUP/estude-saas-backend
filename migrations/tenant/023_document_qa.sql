-- Question answering over a PDF, with citations. Every question is stored so a
-- student keeps their history and the per-student limit can be counted.
-- Retrieval chunks now also serve students' own study documents, which live in
-- another table than teacher course materials, so the chunk table must not
-- point at learning_materials alone.
ALTER TABLE ai_document_chunks DROP CONSTRAINT IF EXISTS ai_document_chunks_material_id_fkey;

CREATE TABLE document_qa_messages (
 id uuid PRIMARY KEY,
 owner_id uuid NOT NULL REFERENCES users(id),
 source_kind text NOT NULL CHECK(source_kind IN('OWN','COURSE')),
 document_id uuid NOT NULL,
 document_name text NOT NULL CHECK(char_length(document_name)<=300),
 client_request_id text NOT NULL CHECK(char_length(client_request_id) BETWEEN 8 AND 100),
 question text NOT NULL CHECK(char_length(question) BETWEEN 3 AND 1000),
 status text NOT NULL CHECK(status IN('PENDING','ANSWERED','NOT_FOUND')),
 answer text CHECK(answer IS NULL OR char_length(answer)<=4000),
 citations jsonb NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(citations)='array'),
 created_at timestamptz NOT NULL DEFAULT now(),
 answered_at timestamptz,
 UNIQUE(owner_id,client_request_id),
 CHECK(status='PENDING' OR (answer IS NOT NULL AND answered_at IS NOT NULL))
);
CREATE INDEX document_qa_owner_recent ON document_qa_messages(owner_id,created_at DESC);
CREATE INDEX document_qa_document ON document_qa_messages(owner_id,document_id,created_at DESC);
