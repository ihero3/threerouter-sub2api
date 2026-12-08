package domain

import (
	"regexp"
	"strings"
)

var (
	srtTimestampPattern = regexp.MustCompile(`(\d{2}:\d{2}:\d{2}),(\d{3})`)
	srtBlankRunPattern  = regexp.MustCompile(`\n{3,}`)
)

// SRTToVTT 把 SRT 转成浏览器 <track> 能认的 WebVTT。
// 逐字移植旧服务 server.mjs 的 srtToVtt：
// 去 BOM、统一换行、时间戳逗号改点、压缩空行、加 WEBVTT 头。
func SRTToVTT(srt string) string {
	body := strings.TrimPrefix(srt, "\uFEFF")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")

	lines := strings.Split(body, "\n")
	for i, line := range lines {
		lines[i] = srtTimestampPattern.ReplaceAllString(line, "$1.$2")
	}
	cleaned := srtBlankRunPattern.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	return "WEBVTT\n\n" + strings.TrimSpace(cleaned) + "\n"
}
