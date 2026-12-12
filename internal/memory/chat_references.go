package memory

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ChatReferences 只读取本次实际送入模型的真人原文，不从昵称、引用头或媒体占位里找词，也不强化记忆
func (m *Manager) ChatReferences(ctx context.Context, kind string, target, selfID int64, logIDs []uint) ([]string, error) {
	if len(logIDs) == 0 || (kind != ConversationKindGroup && kind != ConversationKindPrivate) {
		return nil, nil
	}
	db := m.db.WithContext(ctx)
	var messages []MessageLog
	if err := db.Select("id,text_content").Where("conversation_kind=? AND target_id=? AND id IN ? AND user_id<>? AND recalled_at IS NULL AND text_content<>''", kind, target, logIDs, selfID).Order("id DESC").Limit(12).Find(&messages).Error; err != nil {
		return nil, err
	}
	if len(messages) == 0 {
		return nil, nil
	}
	var texts []string
	for _, msg := range messages {
		texts = append(texts, strings.Join(strings.Fields(msg.TextContent), " "))
	}
	group := ""
	if kind == ConversationKindGroup {
		group = strconv.FormatInt(target, 10)
	}
	// 每条消息单独归一化，以换行分隔，不让两个人各说半个词拼出命中
	text := strings.ToLower(strings.Join(texts, "\n"))
	var hits []struct {
		ID                                      uint
		Label, SubjectType, MemoryType, Content string
		Pinned                                  bool
	}
	err := db.Raw(`SELECT k.id,k.subject_type,k.memory_type,k.pinned,l.value AS label,left(k.content,161) AS content
 FROM knowledge_items k CROSS JOIN LATERAL jsonb_array_elements_text(k.labels) l(value)
 WHERE k.status='active' AND (k.pinned OR k.forget_at IS NULL OR k.forget_at>?)
 AND ((k.subject_type='object' AND k.memory_type IN ('profile','term')) OR
      (k.subject_type='group' AND k.subject_target=? AND k.memory_type IN ('term','expression')))
 AND char_length(l.value) BETWEEN 2 AND 64 AND strpos(?,lower(l.value))>0
 ORDER BY char_length(l.value) DESC,k.subject_type='group' DESC,k.memory_type='term' DESC,k.updated_at DESC,k.id DESC,l.value`, time.Now(), group, text).Scan(&hits).Error
	if err != nil {
		return nil, err
	}
	var lines []string
	remaining := []byte(text)
	meanings := 0
	expression := false
	seen := map[uint]bool{}
	for _, hit := range hits {
		if !chatLabel(hit.Label) {
			continue
		}
		label := strings.ToLower(hit.Label)
		if hit.MemoryType == "expression" {
			if expression || !matchChatLabel([]byte(text), label, false) {
				continue
			}
			expression = true
		} else {
			// 同一条记忆的其他别名也要遮住，不能据此再召回更短的词义
			if meanings == 3 || !matchChatLabel(remaining, label, true) || seen[hit.ID] {
				continue
			}
			seen[hit.ID] = true
			meanings++
		}
		if hit.SubjectType == SubjectGroup && hit.Pinned {
			continue
		}
		scope := "事物"
		if hit.SubjectType == SubjectGroup {
			scope = "本群词义"
		}
		if hit.MemoryType == "expression" {
			scope = "本群接法"
		}
		lines = append(lines, fmt.Sprintf("%s #%d %q：%q", scope, hit.ID, hit.Label, previewText(hit.Content, 160)))
	}
	if !expression && kind == ConversationKindGroup && selfID > 0 {
		sample, err := m.groupReplyExample(ctx, target, selfID, messages[len(messages)-1].ID, texts[0])
		if err != nil {
			return nil, err
		}
		if sample != "" {
			lines = append(lines, sample)
		}
	}
	return lines, nil
}

// matchChatLabel 只遮住实际命中的长词，保留别处独立出现的短词。英文缩写要有单词边界
func matchChatLabel(text []byte, label string, consume bool) bool {
	word := func(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' }
	matched := false
	for start := 0; start < len(text); {
		pos := bytes.Index(text[start:], []byte(label))
		if pos < 0 {
			break
		}
		pos += start
		end := pos + len(label)
		if (pos > 0 && word(label[0]) && word(text[pos-1])) || (end < len(text) && word(label[len(label)-1]) && word(text[end])) {
			start = pos + 1
			continue
		}
		if !consume {
			return true
		}
		clear(text[pos:end])
		matched = true
		start = end
	}
	return matched
}

// groupReplyExample 同一句短话在不同场合被不同真人用同一种方式接过，才算本群已有的接法
func (m *Manager) groupReplyExample(ctx context.Context, group, selfID int64, before uint, text string) (string, error) {
	if len([]rune(text)) > 32 || !chatLabel(text) {
		return "", nil
	}
	var reply string
	err := m.db.WithContext(ctx).Raw(`SELECT btrim(r.text_content) AS reply FROM message_logs q
 JOIN message_logs r ON r.conversation_kind='group' AND r.target_id=q.target_id AND r.reply_to_message_id=q.one_bot_message_id
 WHERE q.conversation_kind='group' AND q.target_id=? AND q.id<? AND r.id<?
 AND q.recalled_at IS NULL AND r.recalled_at IS NULL AND q.user_id<>? AND r.user_id<>? AND q.user_id<>r.user_id
 AND char_length(q.text_content)<=64 AND lower(btrim(q.text_content))=lower(?) AND char_length(btrim(r.text_content)) BETWEEN 2 AND 24
 AND lower(btrim(r.text_content))<>lower(?) AND r.text_content !~ '[[:cntrl:]0-9@]' AND r.text_content NOT LIKE '%://%'
 GROUP BY btrim(r.text_content) HAVING count(DISTINCT r.user_id)>=2 AND count(DISTINCT q.id)>=2
 ORDER BY count(DISTINCT r.user_id) DESC,max(r.id) DESC LIMIT 1`, group, before, before, selfID, selfID, text, text).Scan(&reply).Error
	if err != nil || reply == "" {
		return "", err
	}
	return fmt.Sprintf("本群以前有人这样接话：%q → %q。只参考语气，别照搬。", text, reply), nil
}
