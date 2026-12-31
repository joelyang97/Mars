package todo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlersRejectAnonymous(t *testing.T) {
	h := &Handler{}

	cases := []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
	}{
		{"GET /api/todo/tags", h.ListTags},
		{"POST /api/todo/tags", h.CreateTag},
		{"PATCH /api/todo/tags/{id}", h.UpdateTag},
		{"DELETE /api/todo/tags/{id}", h.DeleteTag},
		{"GET /api/todo/board", h.Board},
		{"GET /api/todo/occurrences", h.Occurrences},
		{"GET /api/todo/recurring", h.ListRecurring},
		{"GET /api/todo/history", h.ListHistory},
		{"POST /api/todo/items", h.CreateItem},
		{"PATCH /api/todo/items/{id}", h.UpdateItem},
		{"DELETE /api/todo/items/{id}", h.DeleteItem},
		{"POST /api/todo/items/{id}/complete", h.CompleteOnce},
		{"POST /api/todo/items/{id}/uncomplete", h.UncompleteOnce},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/complete", h.CompleteOccurrence},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/uncomplete", h.UncompleteOccurrence},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/skip", h.SkipOccurrence},
		{"POST /api/todo/items/{id}/occurrences/{scheduledDate}/reschedule", h.RescheduleOccurrence},
		{"POST /api/todo/overdue/skip-all", h.SkipAllOverdue},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/todo/x", nil)
			tc.call(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("期望 401，实际 %d", rec.Code)
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("响应不是合法 JSON: %v", err)
			}
			if body.Error.Code != "unauthorized" {
				t.Fatalf("期望 code=unauthorized，实际 %q", body.Error.Code)
			}
		})
	}
}

func TestValidateTagAndTitleNote(t *testing.T) {
	if _, _, err := validateTagInput(TagInput{Name: "  财务  ", Color: "#2f7f96"}); err != nil {
		t.Fatalf("合法标签不应报错: %v", err)
	}
	if _, _, err := validateTagInput(TagInput{Name: "", Color: ""}); err == nil {
		t.Fatal("空标签名应报错")
	}
	if _, _, err := validateTagInput(TagInput{Name: "测试", Color: "red"}); err == nil {
		t.Fatal("非 #RRGGBB 颜色应报错")
	}
	if _, _, err := validateTitleNote("  ", ""); err == nil {
		t.Fatal("空白标题应报错")
	}
	if _, _, err := validateTitleNote("正常", "含\x00字符"); err == nil {
		t.Fatal("含 NUL 字符应报错")
	}
}
