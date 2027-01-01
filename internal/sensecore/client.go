package sensecore

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrNotFound    = errors.New("SenseCore resource not found")
	ErrDenied      = errors.New("SenseCore request denied")
	ErrUnavailable = errors.New("SenseCore API temporarily unavailable")
)

type Client struct {
	scope  Scope
	ak, sk string
	http   *http.Client
}

func NewClient(scope Scope, ak, sk string) (*Client, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(ak) == "" || strings.TrimSpace(sk) == "" || strings.ContainsAny(ak, "\"\\\r\n") {
		return nil, errors.New("invalid or missing SenseCore credentials")
	}
	return &Client{
		scope: scope, ak: ak, sk: sk,
		http: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// query signs only requests to fixed control-plane services.
func (c *Client) query(ctx context.Context, host, path string, params url.Values, body, result any) error {
	switch host {
	case "cci." + c.scope.Region() + ".sensecore.cn", "aec2." + c.scope.Region() + ".sensecoreapi.cn",
		"management.sensecoreapi.cn", "monitor.sensecoreapi.cn":
	default:
		return errors.New("invalid SenseCore API host")
	}
	u := url.URL{Scheme: "https", Host: host, Path: path, RawQuery: params.Encode()}
	return c.request(ctx, u, true, body, result)
}

var logHost = regexp.MustCompile(`^monitor-data\.([a-z0-9-]+)[a-z]\.sensecoreapi\.cn$`)

// poll uses the scoped log token only. Never send access-key signatures here.
func (c *Client) poll(ctx context.Context, endpoint, resourceID string, body, result any) error {
	// CMS may select a different availability zone within the same region.
	if match := logHost.FindStringSubmatch(endpoint); match == nil || match[1] != c.scope.Region() || !ValidName(resourceID) {
		return errors.New("invalid SenseCore log endpoint")
	}
	u := url.URL{Scheme: "https", Host: endpoint, Path: "/v1/polling/resources/" + resourceID}
	return c.request(ctx, u, false, body, result)
}

func (c *Client) sign(req *http.Request) {
	date := time.Now().UTC().Format(http.TimeFormat)
	mac := hmac.New(sha256.New, []byte(c.sk))
	fmt.Fprintf(mac, "date: %s\nhost: %s\n@request-target: %s %s", date, req.URL.Host, strings.ToLower(req.Method), req.URL.RequestURI())
	req.Header.Set("Date", date)
	req.Header.Set("X-Date", date)
	req.Header.Set("Authorization", fmt.Sprintf(`hmac accesskey="%s", algorithm="hmac-sha256", headers="date host @request-target", signature="%s"`, c.ak, base64.StdEncoding.EncodeToString(mac.Sum(nil))))
}

// All operations are read-only, including CMS token and log queries.
func (c *Client) request(ctx context.Context, u url.URL, signed bool, body, result any) error {
	var data []byte
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return errors.New("cannot encode SenseCore request")
		}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(data))
		if err != nil {
			return errors.New("invalid SenseCore request")
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if signed {
			c.sign(req)
		}
		err = c.do(req, result)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, ErrUnavailable) || attempt >= 2 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond << attempt):
		}
	}
}

func (c *Client) do(req *http.Request, result any) error {
	ctx, cancel := context.WithTimeout(req.Context(), 15*time.Second)
	defer cancel()
	resp, err := c.http.Do(req.WithContext(ctx))
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrDenied
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		return ErrUnavailable
	default:
		if resp.StatusCode >= 500 {
			return ErrUnavailable
		}
		return fmt.Errorf("SenseCore returned HTTP %d", resp.StatusCode)
	}

	// Bound memory use and keep raw platform responses out of diagnostics.
	const maxSize = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return ErrUnavailable
	}
	if len(raw) > maxSize || json.Unmarshal(raw, result) != nil {
		return errors.New("invalid SenseCore response")
	}
	return nil
}
