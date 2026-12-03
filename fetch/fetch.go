// Package fetch gets what a caller gives the runtime by URL, such as a
// presigned GET on the caller's bucket: a skill's bundle, or a file for
// the workspace. A URL must be at one of the origins the runtime allows,
// so a caller cannot point the runtime at its own network, and no
// redirect is followed, so a URL cannot lead elsewhere.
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
// origins, and what, what is fetched, name them in what it says.
func Check(origins []string, raw, what, setting string) string {
	if len(origins) == 0 {
		return fmt.Sprintf("this runtime fetches %s from no origin (%s)", what, setting)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "the url is not an http or https URL with a host and no user"
	}
	origin := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, o := range origins {
		if strings.ToLower(strings.TrimSuffix(o, "/")) == origin {
			return ""
		}
	}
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
// reading the body.
func Get(ctx context.Context, raw string) (io.ReadCloser, error) {
	if _, err := url.Parse(raw); err != nil {
		return nil, errors.New("fetch: the url does not parse")
	}
	shown := Shown(raw)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", shown, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return nil, fmt.Errorf("fetch %s: %w", shown, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("fetch %s: %w", shown, &StatusError{Status: resp.Status})
	}
	return resp.Body, nil
}

// Shown is raw as errors name it: without its query, which holds a
// presigned URL's signature, or its user and fragment.
func Shown(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "the url"
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

// StatusError is a GET that was answered with another status than 200.
type StatusError struct {
	Status string // such as "403 Forbidden"
}

func (e *StatusError) Error() string { return e.Status }
