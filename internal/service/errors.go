package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/ppstory/server/internal/protocol"
)

// Error 业务错误，携带协议码与 HTTP 状态码。
type Error struct {
	Code   int
	Status int
	Msg    string
	// Data 业务错误的补充数据（写入响应信封），如最低交付量、剩余需求。
	Data any
}

func (e *Error) Error() string { return e.Msg }

func newError(code, status int, format string, args ...any) *Error {
	return &Error{Code: code, Status: status, Msg: fmt.Sprintf(format, args...)}
}

// InvalidParam 参数非法。
func InvalidParam(format string, args ...any) *Error {
	return newError(protocol.CodeInvalidParam, http.StatusBadRequest, format, args...)
}

// Unauthorized 未登录或令牌失效。
func Unauthorized() *Error {
	return newError(protocol.CodeUnauthorized, http.StatusUnauthorized, "登录状态已失效，请重新登录")
}

// Forbidden 无权限操作。
func Forbidden(format string, args ...any) *Error {
	return newError(protocol.CodeForbidden, http.StatusForbidden, format, args...)
}

// NotFound 资源不存在。
func NotFound(format string, args ...any) *Error {
	return newError(protocol.CodeNotFound, http.StatusNotFound, format, args...)
}

// Conflict 当前状态不允许该操作。
func Conflict(format string, args ...any) *Error {
	return newError(protocol.CodeConflict, http.StatusConflict, format, args...)
}

// Insufficient 金币/道具不足。
func Insufficient(format string, args ...any) *Error {
	return newError(protocol.CodeInsufficient, http.StatusBadRequest, format, args...)
}

// NoCoins 金币不足。与 Insufficient（种子/物品不足）分开，客户端按 code 分流。
func NoCoins(format string, args ...any) *Error {
	return newError(protocol.CodeNoCoins, http.StatusBadRequest, format, args...)
}

// RateLimited 操作过于频繁。
func RateLimited(format string, args ...any) *Error {
	return newError(protocol.CodeRateLimited, http.StatusTooManyRequests, format, args...)
}

// Internal 服务端内部错误。
func Internal(err error) *Error {
	return &Error{Code: protocol.CodeInternal, Status: http.StatusInternalServerError, Msg: "服务暂时不可用，请稍后重试"}
}

// TribeError 阶段 2 部落业务错误。
func TribeError(code int, format string, args ...any) *Error {
	return newError(code, http.StatusOK, format, args...)
}

// TribeErrorData 带补充数据的阶段 2 部落业务错误。
func TribeErrorData(code int, data any, format string, args ...any) *Error {
	e := newError(code, http.StatusOK, format, args...)
	e.Data = data
	return e
}

// AsError 将任意错误归一为业务错误，未知错误统一收敛为内部错误。
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Internal(err)
}
