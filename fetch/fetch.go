// Package fetch gets what a caller gives the runtime by URL, such as a
// presigned GET on the caller's bucket: a skill's bundle, a file for the
// workspace, or the workspace itself, which it also puts back by a
// presigned PUT. A URL must be at one of the origins the runtime allows,
// and no redirect is followed (R-FETCH-02).
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/den-agent/harness/telemetry"
)

// Check checks that raw is an http or https URL at one of origins, each
// a scheme and host with an optional port (http://minio:9000). It returns
// what is wrong, or "" if nothing is; setting, the setting that lists the
// origins, and what, what is fetched, name them in what it says. It is
// F-FETCH-01.
func Check(origins []string, raw, what, setting string) string {
	// 1.
	if len(origins) == 0 {
		return fmt.Sprintf("this runtime fetches %s from no origin (%s)", what, setting) // E1
	}
	// 2.
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "the url is not an http or https URL with a host and no user" // E2
	}
	// 3.
	origin := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, o := range origins {
		if strings.ToLower(strings.TrimSuffix(o, "/")) == origin {
			return ""
		}
	}
	// E3
	return fmt.Sprintf("%s is not an origin this runtime fetches %s from (%s)", origin, what, setting)
}

// client follows no redirects. How long a fetch may take is the caller's
// context.
var client = &http.Client{
	Transport:     telemetry.Transport(nil),
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Get GETs raw, which Check has passed, and returns the body of a 200.
// Its errors name the URL as Shown does, and so should the caller's for
// reading the body. It is F-FETCH-02.
func Get(ctx context.Context, raw string) (io.ReadCloser, error) {
	// 1.
	if _, err := url.Parse(raw); err != nil {
		return nil, errors.New("fetch: the url does not parse") // E1
	}
	shown := Shown(raw) // R-FETCH-01
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", shown, err) // E2
	}
	resp, err := client.Do(req) // 2. client follows no redirect
	if err != nil {             // E2
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return nil, fmt.Errorf("fetch %s: %w", shown, err)
	}
	// 3.
	if resp.StatusCode != http.StatusOK { // E3 · R-FETCH-02
		_ = resp.Body.Close()
		return nil, fmt.Errorf("fetch %s: %w", shown, &StatusError{Status: resp.Status, Code: resp.StatusCode})
	}
	return resp.Body, nil
}

// Put PUTs size bytes of body to raw, which Check has passed, as a
// presigned PUT takes them: with their length, and the content type.
// Any status but 2xx is a StatusError. It is F-FETCH-03.
func Put(ctx context.Context, raw string, body io.Reader, size int64, contentType string) error {
	// 1.
	if _, err := url.Parse(raw); err != nil {
		return errors.New("fetch: the url does not parse") // E1
	}
	shown := Shown(raw) // R-FETCH-01
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, raw, body)
	if err != nil {
		return fmt.Errorf("put %s: %w", shown, err) // E2
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", contentType)
	resp, err := client.Do(req)
	if err != nil { // E2
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return fmt.Errorf("put %s: %w", shown, err)
	}
	// 2.
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 { // E3
		return fmt.Errorf("put %s: %w", shown, &StatusError{Status: resp.Status, Code: resp.StatusCode})
	}
	return nil
}

// Shown is raw as errors name it: without its query, its user or its
// fragment (R-FETCH-01).
func Shown(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "the url"
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

// StatusError is a GET that was answered with another status than 200,
// or a PUT with another than 2xx.
type StatusError struct {
	Status string // such as "403 Forbidden"
	Code   int    // such as 403
}

func (e *StatusError) Error() string { return e.Status }
