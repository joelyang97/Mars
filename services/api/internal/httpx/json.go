package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/joelabx/mars/services/api/internal/errs"
)

const maxBodyBytes = 64 << 10

type errorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// errorBody 不带 omitempty：requestId 缺失时输出空串，
// 保证错误响应的形状恒定，前端不必区分「字段不存在」与「字段为空」。
type errorBody struct {
	Error     errorPayload `json:"error"`
	RequestID string       `json:"requestId"`
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError 是 handler 的唯一错误出口：所有错误都在这里变成稳定契约。
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	e := errs.From(err)
	if e.RetryAfterSeconds > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(e.RetryAfterSeconds))
	}
	reqID := RequestIDFrom(r.Context())
	if e.Status >= http.StatusInternalServerError {
		if log := loggerFrom(r.Context()); log != nil {
			cause := e.Unwrap()
			if cause != nil {
				log.Error("http internal error", "method", r.Method, "path", r.URL.Path, "err", cause, "request_id", reqID)
			} else {
				log.Error("http internal error", "method", r.Method, "path", r.URL.Path, "err", e.Message, "request_id", reqID)
			}
		}
	}
	WriteJSON(w, e.Status, errorBody{
		Error:     errorPayload{Code: string(e.Code), Message: e.Message},
		RequestID: reqID,
	})
}

func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		return errs.New(errs.CodeValidation, http.StatusUnsupportedMediaType, "Content-Type 必须是 application/json")
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "application/json" {
		return errs.New(errs.CodeValidation, http.StatusUnsupportedMediaType, "Content-Type 必须是 application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errs.New(errs.CodeValidation, http.StatusRequestEntityTooLarge, "请求体过大")
		}
		return errs.New(errs.CodeValidation, http.StatusBadRequest, "请求体不是合法 JSON")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errs.New(errs.CodeValidation, http.StatusRequestEntityTooLarge, "请求体过大")
		}
		return errs.New(errs.CodeValidation, http.StatusBadRequest, "请求体只能包含一个 JSON 对象")
	}
	return nil
}
