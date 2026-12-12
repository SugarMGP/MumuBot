package agent

import (
	"strings"
	"testing"

	"mumu-bot/internal/agentic"
	"mumu-bot/internal/memory"
)

func testCompactionCandidate(total int) *compactionCandidate {
	candidate := &compactionCandidate{}
	for i := 1; i <= total; i++ {
		candidate.Refs = append(candidate.Refs, compactionEntryRef{LogID: uint(i), OneBotID: int64(900000 + i)})
	}
	return candidate
}

func testTopic(ref string, ranges []string, anchors []int) CompactionTopic {
	return CompactionTopic{
		Ref: ref, Ranges: ranges, Anchors: anchors,
		Summary: memory.TopicSummary{Title: ref, Gist: ref + " 的经过"},
	}
}

func TestParseOrdinalSpans(t *testing.T) {
	cases := []struct {
		name     string
		raw      []string
		total    int
		want     []ordinalSpan
		wantWarn int
	}{
		{name: "普通区间", raw: []string{"1-3", "5"}, total: 10, want: []ordinalSpan{{1, 3}, {5, 5}}},
		{name: "中文顿号与逗号", raw: []string{"2、4，6-7"}, total: 10, want: []ordinalSpan{{2, 2}, {4, 4}, {6, 7}}},
		{name: "波浪线", raw: []string{"8~9"}, total: 10, want: []ordinalSpan{{8, 9}}},
		{name: "带井号与条", raw: []string{"#4-#5、6条"}, total: 10, want: []ordinalSpan{{4, 5}, {6, 6}}},
		{name: "笔误越界修正", raw: []string{"10-12"}, total: 10, want: []ordinalSpan{{10, 10}}, wantWarn: 1},
		{name: "零起点修正", raw: []string{"0-2"}, total: 10, want: []ordinalSpan{{1, 2}}, wantWarn: 1},
		{name: "明显越界丢弃", raw: []string{"1-40"}, total: 10, want: nil, wantWarn: 1},
		{name: "反向区间丢弃", raw: []string{"6-3"}, total: 10, want: nil, wantWarn: 1},
		{name: "无法识别丢弃", raw: []string{"abc"}, total: 10, want: nil, wantWarn: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spans, warnings := parseOrdinalSpans(tc.raw, tc.total)
			if len(spans) != len(tc.want) {
				t.Fatalf("spans = %v, want %v", spans, tc.want)
			}
			for i := range tc.want {
				if spans[i] != tc.want[i] {
					t.Fatalf("spans[%d] = %v, want %v", i, spans[i], tc.want[i])
				}
			}
			if len(warnings) != tc.wantWarn {
				t.Fatalf("warnings = %v, want %d 条", warnings, tc.wantWarn)
			}
		})
	}
}

func TestResolveCompactionTopics(t *testing.T) {
	candidate := testCompactionCandidate(20)
	topics := []CompactionTopic{
		testTopic("t1", []string{"1-10"}, []int{2, 5}),
		testTopic("new:a", []string{"8-14"}, nil),
		testTopic("new:b", []string{"15-20"}, nil),
	}
	resolved, warnings, err := resolveCompactionTopics(candidate, topics)
	if err != nil {
		t.Fatalf("resolveCompactionTopics() error = %v", err)
	}
	if len(resolved.Topics) != 3 {
		t.Fatalf("topics = %d", len(resolved.Topics))
	}
	if got := len(resolved.Topics[0].Messages); got != 10 {
		t.Fatalf("t1 messages = %d, want 10", got)
	}
	// 8-10 已被 t1 占用，只有 11-14 归 new:a
	if got := len(resolved.Topics[1].Messages); got != 4 {
		t.Fatalf("new:a messages = %d, want 4", got)
	}
	if resolved.Topics[0].Messages[1].MessageID != int64(900002) || !resolved.Topics[0].Messages[1].IsAnchor {
		t.Fatalf("t1 锚点未按编号还原: %+v", resolved.Topics[0].Messages[1])
	}
	if resolved.Topics[0].Messages[0].IsAnchor {
		t.Fatalf("非锚点被误标")
	}
	if len(warnings) == 0 {
		t.Fatalf("重叠归属应产生告警")
	}
	if resolved.Coverage != 1 {
		t.Fatalf("coverage = %v, want 1", resolved.Coverage)
	}
}

func TestResolveCompactionTopicsCoverageError(t *testing.T) {
	candidate := testCompactionCandidate(50)
	topics := []CompactionTopic{testTopic("new:a", []string{"1-20"}, nil)}
	_, _, err := resolveCompactionTopics(candidate, topics)
	if err == nil || !strings.Contains(err.Error(), "未覆盖") {
		t.Fatalf("err = %v, want 覆盖不足", err)
	}
	if !strings.Contains(err.Error(), "#21-#50") {
		t.Fatalf("err = %v, want 未覆盖区间 #21-#50", err)
	}
}

func TestResolveCompactionTopicsNewTopicWithoutMessages(t *testing.T) {
	candidate := testCompactionCandidate(5)
	topics := []CompactionTopic{testTopic("new:a", nil, nil)}
	_, _, err := resolveCompactionTopics(candidate, topics)
	if err == nil || !strings.Contains(err.Error(), "没有覆盖") {
		t.Fatalf("err = %v, want 新话题无来源", err)
	}
}

func TestResolveCompactionTopicsAnchorsOutside(t *testing.T) {
	candidate := testCompactionCandidate(10)
	topics := []CompactionTopic{testTopic("t2", []string{"1-9"}, []int{2, 10})}
	resolved, warnings, err := resolveCompactionTopics(candidate, topics)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	anchors := 0
	for _, message := range resolved.Topics[0].Messages {
		if message.IsAnchor {
			anchors++
		}
	}
	if anchors != 1 {
		t.Fatalf("anchors = %d, want 1", anchors)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want 1 条", warnings)
	}
}

func TestResolveCompactionTopicsIgnoresOtherIDs(t *testing.T) {
	candidate := testCompactionCandidate(12)
	// 把另一个会话的消息 ID 当成区间提交：明显越界应整段丢弃，不能落库
	topics := []CompactionTopic{
		testTopic("new:a", []string{"1-10"}, nil),
		testTopic("t2", []string{"-1641930026"}, nil),
	}
	resolved, warnings, err := resolveCompactionTopics(candidate, topics)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if got := len(resolved.Topics[1].Messages); got != 0 {
		t.Fatalf("外部 ID 被当成候选: %d 条", got)
	}
	if len(warnings) == 0 {
		t.Fatalf("应记录丢弃告警")
	}
}

func TestFormatOrdinalRanges(t *testing.T) {
	if got := formatOrdinalRanges([]int{1, 2, 3, 7, 9, 10}); got != "#1-#3、#7、#9-#10" {
		t.Fatalf("formatOrdinalRanges() = %q", got)
	}
}

func TestRenumberCompactionMessage(t *testing.T) {
	original := agentic.UserAgenticMessage("[-123456] 2026-11-09 12:00:00 某人(1): 你好")
	renumbered := renumberCompactionMessage(original, -123456, 7)
	if !strings.Contains(renumbered.ContentBlocks[0].UserInputText.Text, "[#7] 2026-11-09") {
		t.Fatalf("编号未写入: %q", renumbered.ContentBlocks[0].UserInputText.Text)
	}
	if !strings.Contains(original.ContentBlocks[0].UserInputText.Text, "[-123456]") {
		t.Fatalf("原始消息被修改")
	}
}
