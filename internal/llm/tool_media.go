package llm

import (
	"fmt"
	"strings"

	"mumu-bot/internal/agentic"

	"trpc.group/trpc-go/trpc-agent-go/model"
)

const (
	toolImageNotice = "工具返回了图片结果，图片在紧随其后的用户消息中。"
	toolMediaNotice = "工具返回了附件结果，附件在紧随其后的用户消息中。"
	toolImageLabel  = "[工具结果图片｜工具=%s｜CallID=%s]"
	toolFileLabel   = "[工具结果附件｜工具=%s｜CallID=%s]"
)

// toolOutputMessage 纯文字保持字符串，原生工具图片与前后文字按原顺序进入同一回执
func toolOutputMessage(result *agentic.FunctionToolResult) model.Message {
	out := model.NewToolMessage(result.CallID, result.Name, "")
	var texts []string
	for _, part := range result.Content {
		if part == nil {
			continue
		}
		switch {
		case part.Image != nil:
			if out.ContentParts == nil {
				for _, text := range texts {
					out.ContentParts = append(out.ContentParts, model.ContentPart{Type: model.ContentTypeText, Text: stringPtr(text)})
				}
			}
			out.ContentParts = append(out.ContentParts, imagePart(part.Image))
		case part.Text != nil:
			if out.ContentParts == nil {
				texts = append(texts, part.Text.Text)
			} else {
				out.ContentParts = append(out.ContentParts, model.ContentPart{Type: model.ContentTypeText, Text: stringPtr(part.Text.Text)})
			}
		}
	}
	if out.ContentParts == nil {
		out.Content = strings.Join(texts, "\n")
	}
	return out
}

// moveToolMedia 把工具回执里的媒体移到整组回执之后的 user 消息，Responses 保留原生工具图片
func moveToolMedia(input []*agentic.Message, nativeImages bool) []*agentic.Message {
	out := make([]*agentic.Message, 0, len(input)+1)
	pending := make([]*agentic.ContentBlock, 0)
	flush := func() {
		if len(pending) == 0 {
			return
		}
		message := &agentic.Message{Role: agentic.RoleUser, Extra: map[string]any{"source": "tool_result_media"}}
		message.ContentBlocks = append(message.ContentBlocks, pending...)
		out = append(out, message)
		pending = pending[:0]
	}
	for _, message := range input {
		if message == nil {
			continue
		}
		rewritten, media, toolOnly := rewriteToolMedia(message, nativeImages)
		if !toolOnly {
			flush()
		}
		out = append(out, rewritten)
		pending = append(pending, media...)
		if !toolOnly {
			flush()
		}
	}
	flush()
	return out
}

func rewriteToolMedia(message *agentic.Message, nativeImages bool) (*agentic.Message, []*agentic.ContentBlock, bool) {
	blocks := make([]*agentic.ContentBlock, 0, len(message.ContentBlocks))
	var media []*agentic.ContentBlock
	hasResult := false
	toolOnly := true
	changed := false
	for _, block := range message.ContentBlocks {
		if block == nil || block.FunctionToolResult == nil {
			toolOnly = false
			blocks = append(blocks, block)
			continue
		}
		hasResult = true
		result := block.FunctionToolResult
		content := make([]*agentic.FunctionToolResultContentBlock, 0, len(result.Content))
		var moved []*agentic.ContentBlock
		imageOnly := true
		for _, part := range result.Content {
			if part == nil {
				continue
			}
			switch part.Type {
			case agentic.ToolResultPartText:
				content = append(content, part)
			case agentic.ToolResultPartImage:
				if nativeImages {
					content = append(content, part)
				} else if part.Image != nil {
					moved = append(moved, agentic.NewContentBlock(part.Image))
				}
			case agentic.ToolResultPartAudio:
				if part.Audio != nil {
					imageOnly = false
					moved = append(moved, agentic.NewContentBlock(part.Audio))
				}
			case agentic.ToolResultPartVideo:
				if part.Video != nil {
					imageOnly = false
					moved = append(moved, agentic.NewContentBlock(part.Video))
				}
			case agentic.ToolResultPartFile:
				if part.File != nil {
					imageOnly = false
					moved = append(moved, agentic.NewContentBlock(part.File))
				}
			}
		}
		if len(moved) == 0 {
			blocks = append(blocks, block)
			continue
		}
		changed = true
		if len(content) == 0 {
			text := toolMediaNotice
			if imageOnly {
				text = toolImageNotice
			}
			content = append(content, &agentic.FunctionToolResultContentBlock{
				Type: agentic.ToolResultPartText,
				Text: &agentic.UserInputText{Text: text},
			})
		}
		blockCopy := *block
		resultCopy := *result
		resultCopy.Content = content
		blockCopy.FunctionToolResult = &resultCopy
		blocks = append(blocks, &blockCopy)
		label := toolImageLabel
		if !imageOnly {
			label = toolFileLabel
		}
		media = append(media, agentic.NewContentBlock(&agentic.UserInputText{Text: fmt.Sprintf(label, result.Name, result.CallID)}))
		media = append(media, moved...)
	}
	if !hasResult {
		toolOnly = false
	}
	if !changed {
		return message, nil, toolOnly
	}
	copied := *message
	copied.ContentBlocks = blocks
	return &copied, media, toolOnly
}
