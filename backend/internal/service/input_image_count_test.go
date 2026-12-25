package service

import (
	"strings"
	"testing"
)

func TestCountInputImagesFromJSON(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{
			name: "empty and invalid json",
			body: "{not-json",
			want: 0,
		},
		{
			name: "openai images edits array and uploads",
			body: `{"image":["data:image/png;base64,aaa","data:image/png;base64,bbb"],"mask":"data:image/png;base64,ccc"}`,
			want: 2,
		},
		{
			name: "openai images edits single string",
			body: `{"image":"data:image/png;base64,aaa"}`,
			want: 1,
		},
		{
			name: "chat completions image_url parts",
			body: `{"messages":[{"role":"user","content":[{"type":"text","text":"edit"},{"type":"image_url","image_url":{"url":"https://example.com/a.png"}},{"type":"image_url","image_url":{"url":"https://example.com/b.png"}}]}]}`,
			want: 2,
		},
		{
			name: "gemini inline image parts",
			body: `{"contents":[{"parts":[{"text":"make a video"},{"inline_data":{"mime_type":"image/png","data":"aaa"}},{"file_data":{"mime_type":"image/jpeg","file_uri":"gs://bucket/c.jpg"}}]}]}`,
			want: 2,
		},
		{
			name: "video reference frames",
			body: `{"prompt":"animate","first_frame":"https://example.com/first.png","last_frame":"https://example.com/last.png"}`,
			want: 2,
		},
		{
			name: "video media array counts only image assets",
			body: `{"prompt":"animate","media":[{"type":"first_frame","url":"https://example.com/f.png"},{"type":"reference_video","url":"https://example.com/v.mp4"},{"type":"reference_audio","url":"https://example.com/a.mp3"},{"type":"reference_image","url":"https://example.com/r.png"}]}`,
			want: 2,
		},
		{
			name: "video image_urls array",
			body: `{"prompt":"animate","image_urls":["https://example.com/a.png","https://example.com/b.png"]}`,
			want: 2,
		},
		{
			name: "capped at maxBillableInputImages",
			body: `{"images":["` + strings.Join(repeatStrings("x", maxBillableInputImages+10), `","`) + `"]}`,
			want: maxBillableInputImages,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CountInputImagesFromJSON([]byte(tt.body)); got != tt.want {
				t.Fatalf("CountInputImagesFromJSON() = %d, want %d", got, tt.want)
			}
		})
	}
}

func repeatStrings(s string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = s
	}
	return out
}
