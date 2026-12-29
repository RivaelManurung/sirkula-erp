package shared

import (
	"errors"
	"net/http"
	"regexp"
)

const (
	CodeBadRequest      = "BAD_REQUEST"
	CodeUnauthenticated = "UNAUTHENTICATED"
	CodeForbidden       = "FORBIDDEN"
	CodeNotFound        = "NOT_FOUND"
	CodeConflict        = "CONFLICT"
	CodePeriodLocked    = "PERIOD_LOCKED"
	CodeAccountLocked   = "ACCOUNT_LOCKED"
	CodeInternalError   = "INTERNAL_ERROR"
)

type AppError struct {
	HTTPStatus int
	Code       string
	Message    string
	Err        error
}

func (e *AppError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

func (e *AppError) Unwrap() error {
	return e.Err
}

func BadRequest(msg string) *AppError {
	return &AppError{HTTPStatus: http.StatusBadRequest, Code: CodeBadRequest, Message: msg}
}

func Unauthenticated(msg string) *AppError {
	return &AppError{HTTPStatus: http.StatusUnauthorized, Code: CodeUnauthenticated, Message: msg}
}

func Forbidden(msg string) *AppError {
	return &AppError{HTTPStatus: http.StatusForbidden, Code: CodeForbidden, Message: msg}
}

func NotFound(msg string) *AppError {
	return &AppError{HTTPStatus: http.StatusNotFound, Code: CodeNotFound, Message: msg}
}

func Conflict(msg string) *AppError {
	return &AppError{HTTPStatus: http.StatusConflict, Code: CodeConflict, Message: msg}
}

func PeriodLocked(msg string) *AppError {
	return &AppError{HTTPStatus: http.StatusUnprocessableEntity, Code: CodePeriodLocked, Message: msg}
}

func AccountLocked(msg string) *AppError {
	return &AppError{HTTPStatus: http.StatusTooManyRequests, Code: CodeAccountLocked, Message: msg}
}

func Internal(msg string, err error) *AppError {
	return &AppError{HTTPStatus: http.StatusInternalServerError, Code: CodeInternalError, Message: msg, Err: err}
}

func AsAppError(err error) *AppError {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return nil
}

var specCode = regexp.MustCompile(`\s*\((?:[A-Z]{1,4}-[A-Z]?\d+)(?:\s*[,/]\s*[A-Z]{1,4}-[A-Z]?\d+)*\)`)

// PublicMessage membuang kode aturan internal, mis. "(INV-T01)", dari pesan untuk pengguna.
// Kode itu tetap ada di galat internal supaya log dan test dapat menunjuk aturannya.
func PublicMessage(message string) string {
	return specCode.ReplaceAllString(message, "")
}
