package login

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const (
	callLasts   = 15 * time.Second
	largestBody = 4 << 20
	shortWait   = 5 * time.Second // a pause up to this is waited out instead of ending the connection
	waits       = 2
	longestWait = 6 * time.Hour // so that one strange answer does not silence a service for weeks
)

// Call is one request to an online service that answers in JSON.
type Call struct {
	Method  string // GET when it is empty
	Address string
	Query   url.Values
	JSON    any           // sent as the body
	Form    url.Values    // sent as the body
	Hide    []string      // never repeated in an error, such as a key that is part of the address
	Means   map[int]error // what a status means, such as home.ErrWrongKey for 401
}

// Refused is an answer that is not a success.
type Refused struct {
	Status  int
	Reason  string // the service's own code, such as "invalid_grant"
	Message string
}

func (r *Refused) Error() string {
	text := strings.TrimSpace(strconv.Itoa(r.Status) + " " + http.StatusText(r.Status))
	for _, more := range []string{r.Reason, r.Message} {
		if more != "" {
			text += ": " + more
		}
	}
	return text
}

// Do sends the request and reads the answer into a value, unless it is nil or the answer is empty (204). A refusal is a
// *Refused, inside a *home.RetryAt when the service says when to come back. Errors name the host only, because the rest
// of an address may hold a key or an account's name.
func (c Call) Do(ctx context.Context, client *http.Client, into any) (status int, err error) {
	for wait := 0; ; wait++ {
		status, err = c.once(ctx, client, into)
		later, ok := errors.AsType[*home.RetryAt](err)
		if !ok || wait == waits {
			return status, err
		}
		refused, _ := errors.AsType[*Refused](err)
		pause := time.Until(later.At)
		// Only 429 says for sure that nothing was done, so that a skip is not made twice. Spotify asks not to repeat after
		// its QUOTA_EXCEEDED.
		if pause > shortWait || refused == nil || refused.Status != http.StatusTooManyRequests || refused.Reason == "QUOTA_EXCEEDED" {
			return status, err
		}
		select {
		case <-ctx.Done():
			return status, ctx.Err()
		case <-time.After(pause):
		}
	}
}

func (c Call) once(ctx context.Context, client *http.Client, into any) (int, error) {
	limited, cancel := context.WithTimeout(ctx, callLasts)
	defer cancel()
	request, err := c.request(limited)
	if err != nil {
		return 0, err
	}
	fail := func(err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case limited.Err() != nil:
			err = fmt.Errorf("no answer within %v: %w", callLasts, limited.Err())
		}
		if outer, ok := errors.AsType[*url.Error](err); ok {
			err = outer.Err // the outer one names the whole address
		}
		return fmt.Errorf("%s: %w", request.URL.Host, err)
	}

	// Following a redirect would hand the address, and a key in it, to another host.
	stay := *client
	stay.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	answer, err := stay.Do(request)
	if err != nil {
		return 0, fail(err)
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(io.LimitReader(answer.Body, largestBody+1))
	if err != nil {
		return answer.StatusCode, fail(err)
	}
	if len(body) > largestBody {
		return answer.StatusCode, fail(errors.New("the answer is too large"))
	}
	if answer.StatusCode < 200 || answer.StatusCode > 299 {
		return answer.StatusCode, fail(c.refusal(answer, body))
	}
	if into == nil || answer.StatusCode == http.StatusNoContent {
		return answer.StatusCode, nil
	}
	if err := json.Unmarshal(body, into); err != nil {
		return answer.StatusCode, fail(fmt.Errorf("the answer cannot be read: %w", err))
	}
	return answer.StatusCode, nil
}

func (c Call) request(ctx context.Context) (*http.Request, error) {
	var body io.Reader
	kind := ""
	switch {
	case c.JSON != nil:
		data, err := json.Marshal(c.JSON)
		if err != nil {
			return nil, err
		}
		body, kind = bytes.NewReader(data), "application/json"
	case c.Form != nil:
		body, kind = strings.NewReader(c.Form.Encode()), "application/x-www-form-urlencoded"
	}
	address, err := url.Parse(c.Address)
	if err != nil {
		return nil, errors.New("the address of the request is not valid")
	}
	if c.Query != nil {
		address.RawQuery = c.Query.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, c.Method, address.String(), body)
	if err != nil {
		return nil, errors.New("the request is not valid")
	}
	r.Header.Set("Accept", "application/json")
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	return r, nil
}

func (c Call) refusal(answer *http.Response, body []byte) error {
	r := &Refused{Status: answer.StatusCode}
	r.Reason, r.Message = explain(body)
	for _, secret := range c.Hide {
		if secret != "" {
			r.Reason = strings.ReplaceAll(r.Reason, secret, "…")
			r.Message = strings.ReplaceAll(r.Message, secret, "…")
		}
	}
	var err error = r
	if meaning := c.Means[answer.StatusCode]; meaning != nil {
		err = fmt.Errorf("%w: %w", meaning, err)
	}
	if at, ok := retryAt(answer); ok {
		return &home.RetryAt{At: at, Err: err}
	}
	return err
}

// explain finds the code and the message in the shapes the services use.
func explain(body []byte) (reason, message string) {
	var in struct {
		Error       json.RawMessage
		Description string `json:"error_description"`
		Message     string
		Detail      any
	}
	if json.Unmarshal(body, &in) != nil {
		return "", ""
	}
	var api struct {
		Message, Reason string
		Errors          []struct{ Reason string }
	}
	if json.Unmarshal(in.Error, &reason) == nil {
		message = in.Description
	} else if json.Unmarshal(in.Error, &api) == nil {
		reason, message = api.Reason, api.Message
		if reason == "" && len(api.Errors) > 0 {
			reason = api.Errors[0].Reason
		}
	}
	if message == "" {
		message = in.Message
	}
	if detail, ok := in.Detail.(string); ok && message == "" {
		message = detail
	}
	return short(reason), short(message)
}

func short(text string) string {
	const most = 200
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > most {
		return string(r[:most]) + "…"
	}
	return text
}

// retryAt reads when a service that is too busy wants to be asked again.
func retryAt(answer *http.Response) (time.Time, bool) {
	if answer.StatusCode != http.StatusTooManyRequests && answer.StatusCode != http.StatusServiceUnavailable {
		return time.Time{}, false
	}
	text := answer.Header.Get("Retry-After")
	if text == "" && answer.StatusCode == http.StatusTooManyRequests {
		text = answer.Header.Get("Ratelimit-Reset") // seconds until a quota starts again, which says nothing about a 503
	}
	latest := time.Now().Add(longestWait)
	if seconds, err := strconv.ParseFloat(text, 64); err == nil && seconds >= 0 {
		if seconds >= longestWait.Seconds() {
			return latest, true
		}
		return time.Now().Add(time.Duration(seconds * float64(time.Second))), true
	}
	if at, err := http.ParseTime(text); err == nil {
		if at.After(latest) {
			at = latest
		}
		return at, true
	}
	return time.Time{}, false
}
