package service

// input_image_count.go — 从入站请求体统计输入参考图片张数。
//
// 仅用于渠道 image/video 按次定价的「单次输入图片价格」计费：
// 总费用 = 输入参考图片张数 × 单次输入图片价 + 输出单位数 × 单次输出图片价。
// 统计失败或字段缺失时返回 0，绝不影响原有计费流程；上限 32 张防止异常请求放大费用。

import (
	"encoding/json"
	"strings"
)

const maxBillableInputImages = 32

// CountInputImagesFromJSON 从 JSON 请求体统计输入参考图片张数。
func CountInputImagesFromJSON(body []byte) int {
	if len(body) == 0 {
		return 0
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0
	}
	return CountInputImagesFromMap(parsed)
}

// CountInputImagesFromMap 从已解析的请求体统计输入参考图片张数。
// 覆盖 OpenAI images/edits、chat/responses 多模态消息、Gemini contents 与
// 视频生成常见参考图字段（image / images / image_url / first_frame / last_frame）。
func CountInputImagesFromMap(body map[string]any) int {
	if len(body) == 0 {
		return 0
	}
	count := 0
	for _, key := range []string{"image", "images", "input_images", "image_url", "first_frame", "last_frame"} {
		count += countImageValue(body[key])
	}
	// OpenAI chat/responses：messages[].content / input[].content 中的 image_url 分片。
	for _, key := range []string{"messages", "input"} {
		items, ok := body[key].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			msg, ok := item.(map[string]any)
			if !ok {
				continue
			}
			count += countImageValue(msg["image"])
			count += countImageValue(msg["image_url"])
			contents, ok := msg["content"].([]any)
			if !ok {
				continue
			}
			for _, part := range contents {
				p, ok := part.(map[string]any)
				if !ok {
					continue
				}
				partType, _ := p["type"].(string)
				if partType == "image_url" || partType == "input_image" {
					count++
					continue
				}
				count += countImageValue(p["image_url"])
				count += countImageValue(p["image"])
			}
		}
	}
	// Gemini contents[].parts[] 中的 inline_data / file_data 图片分片。
	if contents, ok := body["contents"].([]any); ok {
		for _, item := range contents {
			msg, ok := item.(map[string]any)
			if !ok {
				continue
			}
			parts, ok := msg["parts"].([]any)
			if !ok {
				continue
			}
			for _, part := range parts {
				p, ok := part.(map[string]any)
				if !ok {
					continue
				}
				if isImagePart(p["inline_data"]) || isImagePart(p["file_data"]) {
					count++
					continue
				}
				count += countImageValue(p["image_url"])
			}
		}
	}
	if count > maxBillableInputImages {
		return maxBillableInputImages
	}
	return count
}

func countImageValue(v any) int {
	switch value := v.(type) {
	case nil:
		return 0
	case string:
		if strings.TrimSpace(value) == "" {
			return 0
		}
		return 1
	case map[string]any:
		if isImagePart(value) || value["url"] != nil {
			return 1
		}
		return 0
	case []any:
		total := 0
		for _, item := range value {
			total += countImageValue(item)
		}
		return total
	default:
		return 0
	}
}

func isImagePart(v any) bool {
	part, ok := v.(map[string]any)
	if !ok {
		return false
	}
	mime, _ := part["mime_type"].(string)
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(mime)), "image/")
}
