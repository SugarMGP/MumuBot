package agent

import (
	"fmt"

	"mumu-bot/internal/agentic"
	"mumu-bot/internal/llm"
	"mumu-bot/internal/modelprofiles"

	"github.com/bytedance/sonic"
)

// ModelTarget 保留未保存的目标档案；密钥仅用于本次构建客户端
type ModelTarget struct {
	modelprofiles.Profile
	APIKey            string
	ShrinkWindow      bool
	ReuseUsage        bool
	ConnectionChanged bool
	KeyChanged        bool
}

func lastIncompatibleMessage(messages []*agentic.Message, target ModelTarget) int {
	last := -1
	for index, message := range messages {
		if message == nil || message.Role != agentic.RoleAssistant {
			continue
		}
		changed := target.ConnectionChanged || message.EffectiveProvider() != target.Provider
		// Responses 没有摘要时，加密推理只存在于原生输出里
		if (changed || target.KeyChanged) && message.ProviderData != nil && hasNativeReasoning(message.ProviderData) {
			last = index
			continue
		}
		for _, block := range message.ContentBlocks {
			if block == nil {
				continue
			}
			switch block.Type {
			case agentic.BlockTypeReasoning:
				if changed || (target.KeyChanged && block.Reasoning != nil && block.Reasoning.Signature != "") {
					last = index
				}
			case agentic.BlockTypeFunctionToolCall:
				// Gemini 的签名也可能只在函数调用上，没有独立的推理块
				if block.FunctionToolCall != nil && block.FunctionToolCall.Signature != "" && (changed || target.KeyChanged) {
					last = index
				}
			case agentic.BlockTypeAssistantGenText:
			default:
				// 只有 Responses 能原样接管服务端工具块，Chat/Gemini 都要整理
				if target.ConnectionChanged || target.Provider != llm.ProviderResponses {
					last = index
				}
			}
		}
	}
	return last
}

func hasNativeReasoning(data *agentic.ProviderData) bool {
	var items []struct {
		Type string `json:"type"`
	}
	if sonic.Unmarshal(data.Payload, &items) != nil {
		return true
	}
	for _, item := range items {
		if item.Type == "reasoning" {
			return true
		}
	}
	return false
}

// protocolSummaryPrefix 只消费覆盖不兼容内容所需的闭合前缀
func protocolSummaryPrefix(messages []*agentic.Message, target ModelTarget) ([]*agentic.Message, error) {
	last := lastIncompatibleMessage(messages, target)
	if last < 0 {
		return nil, nil
	}
	open := map[string]bool{}
	throughID := uint(0)
	prefix := make([]*agentic.Message, 0, len(messages))
	for index, message := range messages {
		if message == nil || isHeadEntry(message) {
			continue
		}
		prefix = append(prefix, message)
		for _, block := range message.ContentBlocks {
			if block == nil {
				continue
			}
			if block.FunctionToolCall != nil {
				open[block.FunctionToolCall.CallID] = true
			}
			if block.FunctionToolResult != nil {
				delete(open, block.FunctionToolResult.CallID)
			}
		}
		throughID = max(throughID, transcriptEntryID(message))
		if index >= last && len(open) == 0 {
			end := index
			// ID 检查点必须覆盖实际读取的完整前缀，不能跨过较早入库的 pending
			for next := index + 1; next < len(messages); next++ {
				if id := transcriptEntryID(messages[next]); !isHeadEntry(messages[next]) && id > 0 && id <= throughID {
					end = next
				}
			}
			if end == index {
				return prefix, nil
			}
			last = end
		}
	}
	return nil, fmt.Errorf("incompatible history has an unfinished tool chain")
}
