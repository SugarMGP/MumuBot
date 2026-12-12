package memory

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrMemoryClassification = errors.New("记忆分类或标签无效")

// MemoryTypes 是写入、检索和管理后台共用的主体分类表
var MemoryTypes = map[string][]string{
	SubjectSelf:   {"profile", "interest", "experience"},
	SubjectUser:   {"profile", "experience"},
	SubjectGroup:  {"profile", "term", "expression", "experience"},
	SubjectObject: {"profile", "term", "experience"},
}

// ValidateMemoryFilter 允许只按类型跨主体查找，不允许不存在的组合
func ValidateMemoryFilter(subject, kind string) error {
	if subject == "" {
		if kind == "" {
			return nil
		}
		for _, types := range MemoryTypes {
			if slices.Contains(types, kind) {
				return nil
			}
		}
	} else if types, ok := MemoryTypes[subject]; ok {
		if kind == "" || slices.Contains(types, kind) {
			return nil
		}
		return fmt.Errorf("%w：%s 只支持 %s", ErrMemoryClassification, subject, strings.Join(types, "/"))
	}
	return fmt.Errorf("%w：没有 %s/%s", ErrMemoryClassification, subject, kind)
}

// classify 按修改后的主体判断，不能只在显式传入类型时校验
func (item *KnowledgeRecord) classify(labels []string) error {
	if item.MemoryType == "" {
		return fmt.Errorf("%w：请提供 memory_type", ErrMemoryClassification)
	}
	if err := ValidateMemoryFilter(item.SubjectType, item.MemoryType); err != nil {
		return err
	}
	if labels != nil || item.Labels == nil {
		item.Labels = make([]string, 0, len(labels))
		seen := map[string]bool{}
		for _, raw := range labels {
			label := strings.Join(strings.Fields(raw), " ")
			key := strings.ToLower(label)
			if key == "" || seen[key] {
				continue
			}
			if len(item.Labels) >= 12 || utf8.RuneCountInString(label) > 64 {
				return fmt.Errorf("%w：最多 12 个标签，每个最多 64 字", ErrMemoryClassification)
			}
			seen[key] = true
			item.Labels = append(item.Labels, label)
		}
	}
	if item.MemoryType == "term" || item.MemoryType == "expression" {
		for _, label := range item.Labels {
			if chatLabel(label) {
				return nil
			}
		}
		return fmt.Errorf("%w：黑话和表达方式至少需要一个包含文字、长度不小于两字的叫法或场景短语", ErrMemoryClassification)
	}
	return nil
}

func chatLabel(label string) bool {
	return utf8.RuneCountInString(label) >= 2 && strings.IndexFunc(label, unicode.IsLetter) >= 0
}
