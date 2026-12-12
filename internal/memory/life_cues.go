package memory

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"mumu-bot/internal/schedule"

	"gorm.io/gorm"
)

// pickLifeCue 在生活投递事务中至多抽一条背景。抽空或没有候选就留白，不换一类再试
func pickLifeCue(tx *gorm.DB, since, now time.Time) (string, error) {
	// 四分之一留白，四分之一尝试旧日记，其余轮到兴趣
	draw := rand.IntN(4)
	if draw == 0 {
		return "", nil
	}
	// 先投递的约定已在工作集，尚未投递的仍在日程里，两种顺序都要让路
	var busy bool
	err := tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM conversation_transcript
		WHERE conversation_kind=? AND target_id=? AND entry_kind='agent_message'
		AND (visible_seq IS NULL OR created_at>=?)
	) OR EXISTS (
		SELECT 1 FROM schedules WHERE target_kind=? AND target_id=? AND enabled
		AND schedule_key<>? AND next_run_at<=?
	)`, ConversationKindLife, LifeTargetID, since, ConversationKindLife, LifeTargetID, LifeNextKey, now).Scan(&busy).Error
	if err != nil || busy {
		return "", err
	}
	if draw == 1 {
		return diaryFlashback(tx, now)
	}
	return suggestInterest(tx, now)
}

// suggestInterest 先轮到没提过的兴趣，再按上次出现时间轮换；不改变版本、更新时间或遗忘曲线
func suggestInterest(tx *gorm.DB, now time.Time) (string, error) {
	var item KnowledgeRecord
	result := tx.Raw(`UPDATE knowledge_items SET suggested_at=? WHERE id=(
		SELECT id FROM knowledge_items
		WHERE subject_type='self' AND memory_type='interest' AND status='active' AND NOT pinned AND (forget_at IS NULL OR forget_at>?)
		AND (suggested_at IS NULL OR suggested_at<=?)
		AND NOT EXISTS (SELECT 1 FROM knowledge_items WHERE suggested_at>?)
		ORDER BY suggested_at NULLS FIRST, random() LIMIT 1 FOR UPDATE
	) RETURNING id, content`, now, now, now.Add(-72*time.Hour), now.Add(-6*time.Hour)).Scan(&item)
	if result.Error != nil || result.RowsAffected == 0 {
		return "", result.Error
	}
	return fmt.Sprintf("【自己的兴趣｜记忆 #%d】只是个念头，不是待办。\n%q", item.ID, previewText(item.Content, 160)), nil
}

// diaryFlashback 按上海归属日取一段原文，同一天的日记即使补写也只闪回一次
func diaryFlashback(tx *gorm.DB, now time.Time) (string, error) {
	today := now.In(schedule.Location()).Format(time.DateOnly)
	var entry DiaryEntry
	result := tx.Raw(`UPDATE diaries SET flashback_at=? WHERE diary_date=(
		SELECT diary_date FROM diaries WHERE flashback_at IS NULL
		AND diary_date BETWEEN ?::date-60 AND ?::date-7
		AND NOT EXISTS (SELECT 1 FROM diaries WHERE flashback_at>?)
		ORDER BY random() LIMIT 1
	) RETURNING diary_date, content_markdown`, now, today, today, now.Add(-24*time.Hour)).Scan(&entry)
	if result.Error != nil || result.RowsAffected == 0 {
		return "", result.Error
	}
	// 日记常以日期标题开头，从正文段落中均匀选一段
	fragment := entry.Content
	count := 0
	for line := range strings.SplitSeq(entry.Content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		count++
		if rand.IntN(count) == 0 {
			fragment = line
		}
	}
	return fmt.Sprintf("【忽然想起｜%s 私人日记节选】只代表当时的想法，不是新消息或约定，不要转发。\n%q", entry.Date(), previewText(fragment, 180)), nil
}
