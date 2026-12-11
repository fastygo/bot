package botapi

import (
	"encoding/json"
	"fmt"
	"time"
)

// Response is the Bot API envelope returned by every method.
// https://core.telegram.org/bots/api#making-requests
type Response struct {
	OK          bool                `json:"ok"`
	Result      json.RawMessage     `json:"result,omitempty"`
	Description string              `json:"description,omitempty"`
	ErrorCode   int                 `json:"error_code,omitempty"`
	Parameters  *ResponseParameters `json:"parameters,omitempty"`
}

// ResponseParameters https://core.telegram.org/bots/api#responseparameters
type ResponseParameters struct {
	MigrateToChatID int64 `json:"migrate_to_chat_id,omitempty"`
	RetryAfter      int   `json:"retry_after,omitempty"`
}

// OKResult builds a successful envelope.
func OKResult(result any) Response {
	raw, err := json.Marshal(result)
	if err != nil {
		return ErrorResult(500, "Internal Server Error: marshal result")
	}
	return Response{OK: true, Result: raw}
}

// ErrorResult builds a failed envelope. HTTP status should match errorCode.
func ErrorResult(errorCode int, description string) Response {
	return Response{OK: false, ErrorCode: errorCode, Description: description}
}

// ErrorResultRetry is ErrorResult plus retry_after (HTTP 429).
func ErrorResultRetry(description string, retryAfter int) Response {
	return Response{
		OK:          false,
		ErrorCode:   429,
		Description: description,
		Parameters:  &ResponseParameters{RetryAfter: retryAfter},
	}
}

// Decode unmarshals Result into v. It is a no-op when Result is empty.
func (r Response) Decode(v any) error {
	if len(r.Result) == 0 || string(r.Result) == "null" {
		return nil
	}
	return json.Unmarshal(r.Result, v)
}

// APIError is returned by Sender.Do when the Bot API envelope has ok=false.
type APIError struct {
	Code        int
	Description string
	Method      string
	Parameters  *ResponseParameters
}

// Error implements error.
func (e *APIError) Error() string {
	if e == nil {
		return "botapi: nil error"
	}
	if e.Method != "" {
		return fmt.Sprintf("botapi: %s: %d %s", e.Method, e.Code, e.Description)
	}
	return fmt.Sprintf("botapi: %d %s", e.Code, e.Description)
}

// RetryAfter returns parameters.retry_after as a duration (429 responses).
func (e *APIError) RetryAfter() time.Duration {
	if e == nil || e.Parameters == nil || e.Parameters.RetryAfter <= 0 {
		return 0
	}
	return time.Duration(e.Parameters.RetryAfter) * time.Second
}

// MigrateToChatID returns parameters.migrate_to_chat_id, or 0.
func (e *APIError) MigrateToChatID() int64 {
	if e == nil || e.Parameters == nil {
		return 0
	}
	return e.Parameters.MigrateToChatID
}

// ErrFromResponse converts a failed envelope into an APIError.
func ErrFromResponse(method string, r Response) error {
	if r.OK {
		return nil
	}
	return &APIError{
		Code:        r.ErrorCode,
		Description: r.Description,
		Method:      method,
		Parameters:  r.Parameters,
	}
}
