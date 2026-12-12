package migration

import "gorm.io/gorm"

func upgradeV21(tx *gorm.DB) error {
	// 旧标题可能包含逗号，整体保留为一个标签，不推测新的记忆类型
	return tx.Exec(`ALTER TABLE diaries ADD COLUMN flashback_at TIMESTAMPTZ;
 ALTER TABLE schedules ADD COLUMN free_time BOOLEAN NOT NULL DEFAULT false;
 ALTER TABLE knowledge_revisions ADD COLUMN changes JSONB;
 ALTER TABLE knowledge_items DROP CONSTRAINT knowledge_items_memory_type_check,
 ADD COLUMN suggested_at TIMESTAMPTZ,
 ADD COLUMN labels JSONB NOT NULL DEFAULT '[]' CHECK(jsonb_typeof(labels)='array'),
 ADD CONSTRAINT knowledge_subject_type_pair CHECK (
  memory_type IN ('profile','experience') OR
  (subject_type='self' AND subject_target='self' AND memory_type='interest') OR
  (subject_type IN ('group','object') AND memory_type='term') OR
  (subject_type='group' AND memory_type='expression')
 );
 UPDATE knowledge_items SET labels=jsonb_build_array(label) WHERE btrim(label)<>'';
 ALTER TABLE knowledge_items DROP COLUMN label;
 CREATE FUNCTION memory_labels_text(labels jsonb) RETURNS text LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
 SELECT coalesce(string_agg(value,' ' ORDER BY ord),'') FROM jsonb_array_elements_text(labels) WITH ORDINALITY AS l(value,ord)
 $$;
 CREATE INDEX idx_knowledge_search_trgm ON knowledge_items USING gin((lower(content || ' ' || memory_labels_text(labels) || ' ' || subject_target)) gin_trgm_ops);
 CREATE INDEX idx_group_phrases ON message_logs(target_id,lower(btrim(text_content))) WHERE conversation_kind='group' AND recalled_at IS NULL AND char_length(text_content)<=64;
 CREATE INDEX idx_group_replies ON message_logs(target_id, reply_to_message_id) WHERE conversation_kind='group' AND reply_to_message_id IS NOT NULL AND recalled_at IS NULL`).Error
}
