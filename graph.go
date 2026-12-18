package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	graphBase = "https://graph.microsoft.com/beta"
	loginBase = "https://login.microsoftonline.com"
)

// Credentials are the app registration used for the export. The secret is only ever sent to the token endpoint
// and passed to terraform through its environment; it is never written to disk or printed.
type Credentials struct {
	TenantID     string
	ClientID     string
	ClientSecret string
}

// ErrNotReadOnly is returned when anything tries a Graph call other than GET.
var ErrNotReadOnly = errors.New("tuneformer only reads from MS Graph: refusing a non-GET request")

// GraphClient is a read-only MS Graph client: Get and ListAll are the only calls it offers, and do refuses any other method.
type GraphClient struct {
	http  *http.Client
	token string
	base  string // graphBase; a test server's URL in tests
	// OnRead, when set, hears about each read ("/deviceAppManagement/mobileApps, page 2"), for the progress display.
	OnRead func(what string)
}

func (g *GraphClient) reading(path string, page int) {
	if g.OnRead == nil {
		return
	}
	what := logPathOnly(path)
	if page > 1 {
		what += fmt.Sprintf(", page %d", page)
	}
	g.OnRead(what)
}

// NewGraphClient gets an app-only token with the client credentials flow.
func NewGraphClient(ctx context.Context, c Credentials) (*GraphClient, error) {
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {c.ClientID},
		"client_secret": {c.ClientSecret},
		"scope":         {"https://graph.microsoft.com/.default"},
	}
	tokenURL := fmt.Sprintf("%s/%s/oauth2/v2.0/token", loginBase, url.PathEscape(c.TenantID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	hc := &http.Client{Timeout: 60 * time.Second}
	started := time.Now()
	resp, err := hc.Do(req)
	if err != nil {
		logf("sign-in: token request failed after %s: %v", time.Since(started).Round(time.Millisecond), err)
		return nil, fmt.Errorf("token request: %w", err)
	}
	logf("sign-in: tenant %s, app %s: HTTP %d in %s", c.TenantID, c.ClientID, resp.StatusCode, time.Since(started).Round(time.Millisecond))
	defer resp.Body.Close()
	var body struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("token response: %w", err)
	}
	if body.AccessToken == "" {
		// error_description never contains the secret; trim it to its first line (it carries trace ids after that)
		desc, _, _ := strings.Cut(body.Description, "\r\n")
		logf("sign-in: refused: %s %s", body.Error, desc)
		return nil, fmt.Errorf("sign-in failed: %s %s", body.Error, desc)
	}
	return &GraphClient{http: hc, token: body.AccessToken, base: graphBase}, nil
}

// Roles returns the application permissions in the token (names only), for the permission hints in the summary.
func (g *GraphClient) Roles() []string {
	parts := strings.Split(g.token, ".")
	if len(parts) < 2 {
		return nil
	}
	raw, err := decodeSegment(parts[1])
	if err != nil {
		return nil
	}
	var claims struct {
		Roles []string `json:"roles"`
	}
	_ = json.Unmarshal(raw, &claims)
	return claims.Roles
}

// GraphError is an HTTP error from MS Graph, with the status code so callers can tell 403 from 400.
type GraphError struct {
	Status  int
	Message string
}

func (e *GraphError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message) }

// Get GETs one MS Graph path into out.
func (g *GraphClient) Get(ctx context.Context, path string, out any) error {
	g.reading(path, 1)
	return g.do(ctx, http.MethodGet, g.baseURL()+path, out)
}

// ListAll GETs a collection and follows @odata.nextLink until every page is read.
func (g *GraphClient) ListAll(ctx context.Context, path string) ([]map[string]any, error) {
	next := g.baseURL() + path
	var all []map[string]any
	for page := 1; next != ""; page++ {
		g.reading(path, page)
		var page struct {
			Value    []map[string]any `json:"value"`
			NextLink string           `json:"@odata.nextLink"`
		}
		if err := g.do(ctx, http.MethodGet, next, &page); err != nil {
			return all, err
		}
		all = append(all, page.Value...)
		next = page.NextLink
	}
	return all, nil
}

func (g *GraphClient) do(ctx context.Context, method, rawURL string, out any) error {
	if method != http.MethodGet {
		return ErrNotReadOnly
	}
	// the bearer token only ever goes to MS Graph, even if a nextLink points somewhere else
	if !strings.HasPrefix(rawURL, g.baseURL()+"/") {
		return fmt.Errorf("refusing a request outside %s", g.baseURL())
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+g.token)
		req.Header.Set("User-Agent", "tuneformer")
		started := time.Now()
		resp, err := g.http.Do(req)
		path := logPathOnly(strings.TrimPrefix(rawURL, g.baseURL()))
		if err != nil {
			logf("graph: %s %s failed after %s: %v", method, path, time.Since(started).Round(time.Millisecond), err)
			return err
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		logf("graph: %s %s: HTTP %d, %d bytes in %s (attempt %d)", method, path, resp.StatusCode, len(body), time.Since(started).Round(time.Millisecond), attempt+1)
		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) && attempt < maxRetries {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryDelay(resp, attempt)):
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			ge := &GraphError{Status: resp.StatusCode, Message: graphErrorMessage(body)}
			logf("graph: %s %s: %v", method, path, ge)
			return ge
		}
		return json.Unmarshal(body, out)
	}
}

// baseURL is the MS Graph base the client talks to (graphBase unless a test set another).
func (g *GraphClient) baseURL() string {
	if g.base == "" {
		return graphBase
	}
	return g.base
}

// maxRetries is how often a throttled (429) or failed (5xx) request is retried.
const maxRetries = 4

func retryDelay(resp *http.Response, attempt int) time.Duration {
	if s := resp.Header.Get("Retry-After"); s != "" {
		if d, err := time.ParseDuration(s + "s"); err == nil && d < time.Minute {
			return d
		}
	}
	return time.Duration(1<<attempt) * time.Second
}

func graphErrorMessage(body []byte) string {
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil || e.Error.Code == "" {
		return strings.TrimSpace(string(body))
	}
	msg := e.Error.Message
	if strings.HasPrefix(msg, "{") { // Intune wraps a JSON blob with trace ids; the code says enough
		msg = ""
	}
	return strings.TrimSpace(e.Error.Code + " " + msg)
}

func decodeSegment(seg string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(seg, "="))
}
