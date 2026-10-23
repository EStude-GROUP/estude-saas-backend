-- Questions about one document form conversations, so a follow-up such as
-- "còn ví dụ thì sao?" can be understood from the questions before it.
ALTER TABLE document_qa_messages ADD COLUMN conversation_id uuid;
UPDATE document_qa_messages SET conversation_id=id;
ALTER TABLE document_qa_messages ALTER COLUMN conversation_id SET NOT NULL;
CREATE INDEX document_qa_conversation ON document_qa_messages(owner_id,document_id,conversation_id,created_at DESC);
