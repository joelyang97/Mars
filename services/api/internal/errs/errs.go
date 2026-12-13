package errs

import (
	"errors"
	"net/http"
)

// Code 是错误在 HTTP 层面的稳定标识，前端只应依赖它，而不是 message。
type Code string

const (
	CodeValidation         Code = "validation_failed"
	CodeInvalidCredentials Code = "invalid_credentials"
	CodeUnauthorized       Code = "unauthorized"
	CodeForbidden          Code = "forbidden"
	CodeNotFound           Code = "not_found"
	CodeConflict           Code = "conflict"
	CodeTooManyRequests    Code = "too_many_requests"
	CodeInternal           Code = "internal"
)

// Error 是唯一携带 HTTP 状态的错误类型；其他错误一律视为 500。
type Error struct {
	Code              Code
	Message           string
	Status            int
	RetryAfterSeconds int
	cause             error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.cause.Error()
	}
	return string(e.Code) + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.cause }

func New(code Code, status int, message string) *Error {
	return &Error{Code: code, Status: status, Message: message}
}

func Wrap(cause error, code Code, status int, message string) *Error {
	return &Error{Code: code, Status: status, Message: message, cause: cause}
}

func Internal(cause error) *Error {
	return &Error{Code: CodeInternal, Status: http.StatusInternalServerError, Message: "服务器内部错误", cause: cause}
}

// From 把任意 error 归一化为 *Error，保证 handler 只有一条出口。
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Internal(err)
}
