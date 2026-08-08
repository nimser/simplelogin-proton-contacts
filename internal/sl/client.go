// Package sl is a client for the SimpleLogin API.
//
// SimpleLogin has no endpoint that searches contacts across aliases, so a full
// contact list is built by walking every alias. See docs/api.md.
package sl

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
)

const DefaultBaseURL = "https://app.simplelogin.io"

// ErrCannotCreateReverseAlias is returned when the plan forbids reverse aliases.
var ErrCannotCreateReverseAlias = errors.New("simplelogin: account cannot create reverse aliases")

type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func New(baseURL, apiKey string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: 30 * time.Second},
	}
}

type Alias struct {
	ID      int64  `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Note    string `json:"note"`
	Enabled bool   `json:"enabled"`
}

type Contact struct {
	ID                  int64  `json:"id"`
	Email               string `json:"contact"`
	ReverseAlias        string `json:"reverse_alias"`
	ReverseAliasAddress string `json:"reverse_alias_address"`
	BlockForward        bool   `json:"block_forward"`
	Existed             bool   `json:"existed"`
}

// Address returns the bare reverse alias, falling back to the address embedded
// in the display form for API versions that omit reverse_alias_address.
func (c Contact) Address() string {
	if c.ReverseAliasAddress != "" {
		return c.ReverseAliasAddress
	}
	if i := strings.LastIndex(c.ReverseAlias, "<"); i >= 0 {
		if j := strings.Index(c.ReverseAlias[i:], ">"); j > 0 {
			return c.ReverseAlias[i+1 : i+j]
		}
	}
	return c.ReverseAlias
}

type Suffix struct {
	Suffix       string `json:"suffix"`
	SignedSuffix string `json:"signed_suffix"`
	IsCustom     bool   `json:"is_custom"`
	IsPremium    bool   `json:"is_premium"`
}

type AliasOptions struct {
	CanCreate bool     `json:"can_create"`
	Suffixes  []Suffix `json:"suffixes"`
}

// Aliases returns every alias on the account.
func (c *Client) Aliases(ctx context.Context) ([]Alias, error) {
	var out []Alias
	for page := 0; ; page++ {
		var res struct {
			Aliases []Alias `json:"aliases"`
		}
		q := url.Values{"page_id": {strconv.Itoa(page)}}
		if err := c.do(ctx, http.MethodGet, "/api/v2/aliases?"+q.Encode(), nil, &res); err != nil {
			return nil, err
		}
		if len(res.Aliases) == 0 {
			return out, nil
		}
		out = append(out, res.Aliases...)
	}
}

// Contacts returns every contact of one alias.
func (c *Client) Contacts(ctx context.Context, aliasID int64) ([]Contact, error) {
	var out []Contact
	for page := 0; ; page++ {
		var res struct {
			Contacts []Contact `json:"contacts"`
		}
		path := fmt.Sprintf("/api/aliases/%d/contacts?page_id=%d", aliasID, page)
		if err := c.do(ctx, http.MethodGet, path, nil, &res); err != nil {
			return nil, err
		}
		if len(res.Contacts) == 0 {
			return out, nil
		}
		out = append(out, res.Contacts...)
	}
}

// CreateContact creates the reverse alias for email on aliasID. The call is
// idempotent: an existing contact comes back with Existed set.
func (c *Client) CreateContact(ctx context.Context, aliasID int64, email string) (Contact, error) {
	var out Contact
	body := map[string]string{"contact": email}
	path := fmt.Sprintf("/api/aliases/%d/contacts", aliasID)
	err := c.do(ctx, http.MethodPost, path, body, &out)
	return out, err
}

func (c *Client) AliasOptions(ctx context.Context) (AliasOptions, error) {
	var out AliasOptions
	err := c.do(ctx, http.MethodGet, "/api/v5/alias/options", nil, &out)
	return out, err
}

// CreateAlias creates a custom alias from a prefix and a signed suffix taken
// from AliasOptions. The signature is what stops suffix tampering.
func (c *Client) CreateAlias(ctx context.Context, prefix, signedSuffix, note string) (Alias, error) {
	var out Alias
	body := map[string]any{"alias_prefix": prefix, "signed_suffix": signedSuffix}
	if note != "" {
		body["note"] = note
	}
	err := c.do(ctx, http.MethodPost, "/api/v3/alias/custom/new", body, &out)
	return out, err
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(buf)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authentication", c.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}

	if res.StatusCode >= 300 {
		var apiErr struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &apiErr)
		if res.StatusCode == http.StatusForbidden && strings.Contains(strings.ToLower(apiErr.Error), "reverse-alias") {
			return fmt.Errorf("%w: %s", ErrCannotCreateReverseAlias, apiErr.Error)
		}
		if apiErr.Error != "" {
			return fmt.Errorf("simplelogin: %s %s: %d: %s", method, path, res.StatusCode, apiErr.Error)
		}
		return fmt.Errorf("simplelogin: %s %s: %d", method, path, res.StatusCode)
	}

	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}
