package agent

import (
	"context"
	"fmt"

	"mumu-bot/internal/agentic"
	"mumu-bot/internal/memory"
	"mumu-bot/internal/onebot"

	"github.com/bytedance/sonic"
)

// restoreSessions 按各会话的检查点恢复持久化工作集
func (a *Agent) restoreSessions() error {
	groups, err := a.memory.ListConversationTargets(a.ctx, memory.ConversationKindGroup, true)
	if err != nil {
		return fmt.Errorf("读取可恢复群聊失败: %w", err)
	}
	for _, group := range groups {
		if err := a.restoreTranscriptSession(memory.ConversationKindGroup, group.TargetID, 0); err != nil {
			return fmt.Errorf("恢复群 %d 工作集失败: %w", group.TargetID, err)
		}
	}
	privateTargets, err := a.memory.ListConversationTargets(a.ctx, memory.ConversationKindPrivate, true)
	if err != nil {
		return fmt.Errorf("读取可恢复私聊失败: %w", err)
	}
	for _, target := range privateTargets {
		if err := a.restoreTranscriptSession(memory.ConversationKindPrivate, target.TargetID, 0); err != nil {
			return fmt.Errorf("恢复好友 %d 工作集失败: %w", target.TargetID, err)
		}
	}
	workers, err := a.memory.ListWorkerSessions(a.ctx)
	if err != nil {
		return fmt.Errorf("读取可恢复 worker 失败: %w", err)
	}
	for _, worker := range workers {
		afterID := worker.ContextThroughID
		if worker.ContextStartID > 0 {
			afterID = max(afterID, worker.ContextStartID-1)
		}
		if err := a.restoreTranscriptSession(memory.ConversationKindWorker, int64(worker.ID), afterID); err != nil {
			return fmt.Errorf("恢复 worker %d 工作集失败: %w", worker.ID, err)
		}
	}
	lifeState, stateErr := a.memory.GetLifeState(a.ctx)
	if stateErr != nil {
		return fmt.Errorf("读取 life 状态失败: %w", stateErr)
	}
	if err := a.restoreTranscriptSession(memory.ConversationKindLife, memory.LifeTargetID, lifeState.ContextThroughID); err != nil {
		return fmt.Errorf("恢复 life 工作集失败: %w", err)
	}
	return nil
}

// restoreTranscriptSession 读取检查点、保留尾部和工作集 pending
func (a *Agent) restoreTranscriptSession(kind string, targetID int64, afterID uint) error {
	latest, err := a.memory.LatestMessageTime(a.ctx, kind, targetID, a.BotSelfID())
	if err != nil {
		return err
	}
	checkpoint, err := a.memory.GetCheckpoint(a.ctx, kind, targetID)
	if err != nil {
		return err
	}
	var after uint64
	if checkpoint != nil && checkpoint.ThroughVisibleSeq != nil {
		after = *checkpoint.ThroughVisibleSeq
	}
	visible, err := a.memory.VisibleTranscript(a.ctx, kind, targetID, after, afterID)
	if err != nil {
		return err
	}
	pending, err := a.memory.PendingInputsAfter(a.ctx, kind, targetID, afterID)
	if err != nil {
		return err
	}
	work := &Session{kind: kind, targetID: targetID, memory: a.memory, media: newMediaIndex()}
	tools := map[string]bool{}
	for _, row := range visible {
		if row.EntryKind == "tool" {
			tools[toolCallKey(row.RunID, row.ToolCallID)] = true
		}
	}
	// VisibleTranscript 已按可见序号和未回放的输出排序，待处理输入最后按 input_seq 恢复
	for _, rows := range [][]memory.TranscriptEntry{visible, pending} {
		for i := range rows {
			if err := work.restoreEntry(a.ctx, &rows[i], tools); err != nil {
				return fmt.Errorf("%s 工作集记录 %d: %w", sessionKey(kind, targetID), rows[i].ID, err)
			}
		}
	}
	work.RestoreTokenBaseFromSeen()
	session := a.sessions.get(kind, targetID)
	session.SetLastActivity(latest)
	session.mu.Lock()
	defer session.mu.Unlock()
	// 时钟可在查询期间投信；只补上快照尚未包含的来信
	for _, u := range session.pending {
		if u.IsAgentMessage && u.TranscriptID > afterID && !work.hasTranscriptLocked(u.TranscriptID) {
			u.Order = work.nextOrderLocked()
			work.pending = append(work.pending, u)
		}
	}
	session.seen, session.pending, session.nextOrder = work.seen, work.pending, work.nextOrder
	session.media, session.tokenBase = work.media, work.tokenBase
	return nil
}

// restoreEntry 只向未发布的工作集写入，正文和媒体引用均来自已保存的消息
func (s *Session) restoreEntry(ctx context.Context, row *memory.TranscriptEntry, tools map[string]bool) error {
	if row.EntryKind == "tool" && (row.ToolStatus == "running" || row.ToolStatus == "planned") {
		if err := s.RepairToolTranscript(ctx, row, "unknown", toolInterruptedText); err != nil {
			return err
		}
	}
	var msg agentic.Message
	if err := sonic.Unmarshal(row.Payload, &msg); err != nil {
		return fmt.Errorf("解码消息失败: %w", err)
	}
	if msg.Role != agentic.RoleUser && msg.Role != agentic.RoleAssistant && msg.Role != agentic.RoleSystem {
		return fmt.Errorf("消息角色无效: %q", msg.Role)
	}
	tagTranscriptEntryID(&msg, row.ID)
	entry := sessionEntry{msg: &msg, transcriptID: row.ID, visibleSeq: valueOrZero(row.VisibleSeq)}
	switch row.EntryKind {
	case "user":
		if row.MessageLogID == nil {
			return fmt.Errorf("缺少原文编号")
		}
		log, err := s.memory.WithContext(ctx).GetMessageLogByInternalID(*row.MessageLogID)
		if err != nil {
			return fmt.Errorf("读取原文 %d 失败: %w", *row.MessageLogID, err)
		}
		entry.user = s.newUserLocked(&onebot.ConversationMessage{MessageID: log.OneBotMessageID, UserID: log.UserID, Nickname: log.Nickname, Content: log.TextContent, IsMentioned: log.IsMentioned, Time: log.MessageTime}, log.ID, log.MediaRefs)
		entry.user.AtOther, _ = msg.Extra["at_other"].(bool)
	case "observation":
		entry.user = &sessionUser{IsObservation: true, Order: s.nextOrderLocked()}
	case "agent_message":
		if row.VisibleSeq == nil {
			entry.user = &sessionUser{IsAgentMessage: true, Wake: payloadWake(&msg), AllowSleep: payloadAllowSleep(&msg), Order: s.nextOrderLocked()}
		}
	case "system_note":
		kind := messageKind(&msg)
		if row.VisibleSeq == nil && (kind == "maintenance_hint" || kind == "life_self_check") {
			entry.user = &sessionUser{IsMaintenanceHint: kind == "maintenance_hint", IsSelfCheck: kind == "life_self_check", Order: s.nextOrderLocked()}
		}
	}
	if u := entry.user; u != nil {
		u.Msg, u.Text, u.TranscriptID = &msg, agenticMessageText(&msg), row.ID
		if row.VisibleSeq == nil {
			s.pending = append(s.pending, u)
			return nil
		}
	}
	s.seen = append(s.seen, entry)
	if row.EntryKind != "assistant" {
		return nil
	}
	for _, block := range msg.ContentBlocks {
		if block == nil || block.FunctionToolCall == nil {
			continue
		}
		call := block.FunctionToolCall
		key := toolCallKey(row.RunID, call.CallID)
		if tools[key] {
			continue
		}
		extra, created, err := s.AppendNotExecutedTool(ctx, row.RunID, call.CallID, call.Name, toolNotExecutedText)
		if err != nil {
			return err
		}
		tools[key] = true
		if created {
			if err := s.appendSeenToolResult(extra.ID, extra.Payload); err != nil {
				return err
			}
		}
	}
	return nil
}

func toolCallKey(runID, callID string) string {
	return runID + "\x00" + callID
}

func valueOrZero(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}

// payloadAllowSleep 读取“允许在睡眠中启动”的持久标记，缺省不允许
func payloadAllowSleep(payload *agentic.Message) bool {
	if payload == nil || payload.Extra == nil {
		return false
	}
	value, ok := payload.Extra["allow_asleep"].(bool)
	return ok && value
}

// payloadWake 读取内部消息持久化的唤醒标记，缺省按需要处理
func payloadWake(payload *agentic.Message) bool {
	if payload == nil || payload.Extra == nil {
		return true
	}
	value, ok := payload.Extra["wake"].(bool)
	if !ok {
		return true
	}
	return value
}
