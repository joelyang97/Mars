package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/joelabx/mars/services/api/internal/errs"
)

func errsFrom(t *testing.T, err error) *errs.Error {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("期望 *errs.Error，实际 %T", err)
	}
	return e
}

func errsNew() error {
	return errs.New(errs.CodeValidation, http.StatusBadRequest, "参数问题")
}

func decodeOnce(t *testing.T, contentType, body string) (int, error) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	var dst struct {
		Name string `json:"name"`
	}
	err := DecodeJSON(rec, req, &dst)
	return rec.Code, err
}

func TestDecodeJSONBranches(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		wantStatus  int
	}{
		{"非 JSON Content-Type → 415", "text/plain", `{"name":"a"}`, http.StatusUnsupportedMediaType},
		{"超 64KB → 413", "application/json", `{"name":"` + strings.Repeat("a", maxBodyBytes+16) + `"}`, http.StatusRequestEntityTooLarge},
		{"对象后空白超 64KB → 413", "application/json", `{"name":"a"}` + strings.Repeat(" ", maxBodyBytes), http.StatusRequestEntityTooLarge},
		{"非法 JSON → 400", "application/json", "{\"name\":", http.StatusBadRequest},
		{"两个对象 → 400", "application/json", `{"name":"a"}{"name":"b"}`, http.StatusBadRequest},
		{"未知字段 → 400", "application/json", `{"name":"a","extra":1}`, http.StatusBadRequest},
		{"空 body → 400", "application/json", "", http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := decodeOnce(t, c.contentType, c.body)
			if err == nil {
				t.Fatal("应返回错误")
			}
			e := errsFrom(t, err)
			if e.Status != c.wantStatus {
				t.Fatalf("期望状态 %d，实际 %d", c.wantStatus, e.Status)
			}
		})
	}
}

func TestDecodeJSONRejectsMissingContentType(t *testing.T) {
	_, err := decodeOnce(t, "", `{"name":"a"}`)
	if err == nil {
		t.Fatal("缺少 Content-Type 应返回 415")
	}
	e := errsFrom(t, err)
	if e.Status != http.StatusUnsupportedMediaType || e.Code != errs.CodeValidation {
		t.Fatalf("期望 validation_failed/415，实际 %s/%d", e.Code, e.Status)
	}
}

// WriteError 的响应形状必须恒定：没有 requestID 时也要输出该字段（空串）。
func TestWriteErrorKeepsRequestIDField(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	WriteError(rec, req, errsNew())

	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	raw, ok := body["requestId"]
	if !ok {
		t.Fatal("缺少 requestId 字段，形状不恒定")
	}
	if string(raw) != `""` {
		t.Fatalf("无 requestID 时应为空串，实际 %s", raw)
	}
	if _, ok := body["error"]; !ok {
		t.Fatal("缺少 error 字段")
	}
}

func TestWriteErrorCarriesRequestIDFromContext(t *testing.T) {
	var captured string
	handler := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		WriteError(rec, r, errsNew())
		captured = rec.Body.String()
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))

	var body struct {
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal([]byte(captured), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if body.RequestID == "" {
		t.Fatal("经过 RequestID 中间件后应带上 requestID")
	}
}
