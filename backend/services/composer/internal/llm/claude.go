package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	// Thinking counts towards the limit. The answers themselves are short.
	maxTokens   = 16_000
	callTimeout = 5 * time.Minute
	// The API sends a ping at least every 30 seconds.
	idleTimeout   = 90 * time.Second
	maxRetryAfter = 24 * time.Hour
)

// Claude calls the Claude API.
type Claude struct {
	client anthropic.Client
	model  string
}

// NewClaude returns a client that never retries by itself: the caller has its
// own schedule. Options are for tests.
func NewClaude(apiKey, model string, options ...option.RequestOption) *Claude {
	options = append([]option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithEnvironmentProduction(),
		option.WithAPIKey(apiKey),
		option.WithMaxRetries(0),
		option.WithStreamIdleTimeout(idleTimeout),
	}, options...)
	return &Claude{client: anthropic.NewClient(options...), model: model}
}

// Complete streams one answer that follows the schema.
func (c *Claude) Complete(ctx context.Context, request Request, received func(string)) (string, error) {
	// Only the top level is decoded. The properties stay raw JSON and so keep
	// their order, in which Claude writes them.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(request.Schema, &fields); err != nil {
		return "", errors.New("the schema is not valid JSON")
	}
	schema := make(map[string]any, len(fields))
	for name, value := range fields {
		schema[name] = value
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	stream := c.client.Messages.NewStreaming(callCtx, anthropic.MessageNewParams{
		Model:        c.model,
		MaxTokens:    maxTokens,
		System:       []anthropic.TextBlockParam{{Text: request.System}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(string(request.Input)))},
		OutputConfig: anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{Schema: schema}},
	})
	defer stream.Close()

	var answer strings.Builder
	var stop anthropic.StopReason
	for stream.Next() {
		switch event := stream.Current().AsAny().(type) {
		case anthropic.ContentBlockDeltaEvent:
			if delta, ok := event.Delta.AsAny().(anthropic.TextDelta); ok {
				answer.WriteString(delta.Text)
				if received != nil {
					received(answer.String())
				}
			}
		case anthropic.MessageDeltaEvent:
			stop = event.Delta.StopReason
		}
	}
	if err := stream.Err(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", apiError(err)
	}

	switch stop {
	case anthropic.StopReasonEndTurn:
		return answer.String(), nil
	case anthropic.StopReasonRefusal:
		return "", &Error{Failure: Refused, Reason: "The model declined to answer."}
	case anthropic.StopReasonMaxTokens, anthropic.StopReasonModelContextWindowExceeded:
		return "", InvalidAnswer("The answer was cut off.")
	case "":
		return "", &Error{Failure: Unavailable, Reason: "The connection to the AI service was lost."}
	default: // such as schema_enforcement_failed
		return "", InvalidAnswer("The answer did not have the required form.")
	}
}

// apiError keeps only what is safe to log. An SDK error can print the whole
// request, and the message of the API can quote it.
func apiError(err error) *Error {
	var api *anthropic.Error
	if !errors.As(err, &api) {
		return &Error{Failure: Unavailable, Reason: "The AI service could not be reached or took too long."}
	}
	result := &Error{Failure: Unavailable, Status: api.StatusCode, Type: string(api.Type()), RequestID: api.RequestID}
	if api.Response != nil {
		result.RetryAfter = retryAfter(api.Response.Header.Get("Retry-After"), time.Now())
	}
	switch {
	case rejected(api):
		result.Failure, result.Reason = Rejected, "The AI service rejected the request."
		if api.StatusCode == http.StatusUnauthorized || api.StatusCode == http.StatusForbidden {
			result.Reason = "The AI service did not accept the API key."
		}
	case api.StatusCode == http.StatusTooManyRequests || api.Type() == anthropic.ErrorTypeRateLimitError:
		result.Reason = "The AI service is limiting requests."
	default:
		result.Reason = "The AI service had a problem or is overloaded."
	}
	return result
}

// rejected reports whether sending the same request again is pointless. An error
// in the middle of a stream has only a type, because its status is 200.
func rejected(err *anthropic.Error) bool {
	switch err.StatusCode {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests:
		return false
	}
	if err.StatusCode >= 400 {
		return err.StatusCode < 500
	}
	switch err.Type() {
	case anthropic.ErrorTypeInvalidRequestError, anthropic.ErrorTypeAuthenticationError, anthropic.ErrorTypeBillingError,
		anthropic.ErrorTypePermissionError, anthropic.ErrorTypeNotFoundError:
		return true
	}
	return false
}

// retryAfter reads both formats of the header: seconds and an HTTP date.
func retryAfter(header string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(header, 10, 64); err == nil {
		return time.Duration(min(max(seconds, 0), int64(maxRetryAfter/time.Second))) * time.Second
	}
	if at, err := http.ParseTime(header); err == nil {
		return min(max(at.Sub(now), 0), maxRetryAfter)
	}
	return 0
}
