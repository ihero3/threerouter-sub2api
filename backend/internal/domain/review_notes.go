package domain

import (
	"strings"
	"time"
)

// ReviewNoteInput 是一条待校验的外部评论（网页留言或随包导入）。
// 字段名与本地插件的 ReviewNote /json 载荷一致，方便 json 直接反序列化。
type ReviewNoteInput struct {
	TargetKind string `json:"targetKind"`
	TargetID   string `json:"targetId"`
	AtMs       *int64 `json:"atMs"`
	Author     string `json:"author"`
	Body       string `json:"body"`
	Resolved   bool   `json:"resolved"`
}

// ReviewNoteSkipped 是拒收原因，reason 取自 ReviewNoteReasons 六串。
type ReviewNoteSkipped struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

// ValidatedReviewNote 是通过校验、准备落库的评论。
type ValidatedReviewNote struct {
	ID         string
	TargetKind string
	TargetID   string
	AtMs       *int64
	Author     string
	Body       string
	CreatedAt  time.Time
	Resolved   bool
	Source     string
}

// ValidateReviewNotes 把一批外部评论按旧服务的口径校验。
//
// 网页留言与随包导入共用这一套，避免两条路口径不同；差别只有
// allowResolved（网页不能标记已解决）与 source。
// stored 是本包已存的条数，达到 MaxReviewNotes 后一律 too-many。
// knownTargets 的键是 "kind:targetId"，timeline 锚点不需要在集合里。
func ValidateReviewNotes(
	inputs []ReviewNoteInput,
	knownTargets map[string]struct{},
	durationMs int64,
	stored int,
	source string,
	allowResolved bool,
	now time.Time,
) ([]ValidatedReviewNote, []ReviewNoteSkipped) {
	accepted := make([]ValidatedReviewNote, 0, len(inputs))
	skipped := make([]ReviewNoteSkipped, 0)

	for index, input := range inputs {
		if stored >= MaxReviewNotes {
			skipped = append(skipped, ReviewNoteSkipped{Index: index, Reason: "too-many"})
			continue
		}
		body := strings.TrimSpace(input.Body)
		if body == "" {
			skipped = append(skipped, ReviewNoteSkipped{Index: index, Reason: "empty-body"})
			continue
		}
		// Go 的 len(string) 是字节数；JS 的 string.length 是 UTF-16 码元数。
		// 中文两者相同（1 字符 = 3 字节 ≠ 1），这里用 []rune 取字符数，
		// 结果对中文/英文都等价于 JS 的长度口径，避免中文评论被误判超长。
		if len([]rune(body)) > MaxReviewBody {
			skipped = append(skipped, ReviewNoteSkipped{Index: index, Reason: "body-too-long"})
			continue
		}
		kind := input.TargetKind
		if !IsValidReviewTargetKind(kind) {
			skipped = append(skipped, ReviewNoteSkipped{Index: index, Reason: "unknown-target-kind"})
			continue
		}
		targetID := input.TargetID
		if kind == ReviewTargetKindTimeline {
			targetID = ""
		} else {
			if _, ok := knownTargets[kind+":"+targetID]; !ok {
				skipped = append(skipped, ReviewNoteSkipped{Index: index, Reason: "unknown-target"})
				continue
			}
		}
		var atMs *int64
		if input.AtMs != nil {
			if *input.AtMs < 0 || *input.AtMs > durationMs {
				skipped = append(skipped, ReviewNoteSkipped{Index: index, Reason: "out-of-range"})
				continue
			}
			value := *input.AtMs
			atMs = &value
		}
		author := strings.TrimSpace(input.Author)
		if author == "" {
			author = "匿名"
		} else if runes := []rune(author); len(runes) > MaxReviewAuthor {
			author = string(runes[:MaxReviewAuthor])
		}
		accepted = append(accepted, ValidatedReviewNote{
			ID:         NewReviewNoteID(),
			TargetKind: kind,
			TargetID:   targetID,
			AtMs:       atMs,
			Author:     author,
			Body:       body,
			CreatedAt:  now,
			Resolved:   allowResolved && input.Resolved,
			Source:     source,
		})
		stored++
	}
	return accepted, skipped
}
