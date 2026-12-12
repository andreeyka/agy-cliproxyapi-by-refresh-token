// Package antigravity exchanges Google tokens and resolves Cloud Code projects.
package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const (
	clientID            = "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com"
	clientSecret        = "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"
	oauthUserAgent      = "vscode/1.X.X (Antigravity/4.3.0)"
	cloudCodeUserAgent  = "antigravity/2.25.0 windows/amd64 google-api-nodejs-client/10.3.0"
	cloudCodeAPIVersion = "v1internal"
)

type Endpoints struct {
	Token          string
	UserInfo       string
	CloudCode      string
	DailyCloudCode string
}

func defaultEndpoints() Endpoints {
	return Endpoints{
		Token:          "https://oauth2.googleapis.com/token",
		UserInfo:       "https://www.googleapis.com/oauth2/v2/userinfo?alt=json",
		CloudCode:      "https://cloudcode-pa.googleapis.com",
		DailyCloudCode: "https://daily-cloudcode-pa.googleapis.com",
	}
}

type Client struct {
	HTTP      *http.Client
	Endpoints Endpoints
	Sleep     func(time.Duration)
}

func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		Endpoints: defaultEndpoints(),
		Sleep:     time.Sleep,
	}
}

type Token struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	IDToken      string `json:"id_token"`
}

type errorResponse struct {
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
	Message          string `json:"message"`
}

func (c *Client) requestJSON(ctx context.Context, method, endpoint string, body io.Reader, headers map[string]string, target any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	response, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("request to %s failed: %w", req.URL.Hostname(), err)
	}
	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return fmt.Errorf("read response from %s: %w", req.URL.Hostname(), err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		var payload errorResponse
		_ = json.Unmarshal(data, &payload)
		code := strings.TrimSpace(payload.Error)
		description := strings.TrimSpace(payload.ErrorDescription)
		detail := code
		if description != "" && !strings.EqualFold(description, code) {
			if detail != "" {
				detail += ": "
			}
			detail += description
		}
		if detail == "" {
			detail = strings.TrimSpace(payload.Message)
		}
		if detail == "" {
			detail = response.Status
		}
		return fmt.Errorf("request to %s failed: %s (HTTP %d)", req.URL.Hostname(), detail, response.StatusCode)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("request to %s returned invalid JSON: %w", req.URL.Hostname(), err)
	}
	return nil
}

func (c *Client) refreshAccessToken(ctx context.Context, refreshToken string) (Token, error) {
	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"refresh_token": {refreshToken},
		"grant_type":    {"refresh_token"},
	}
	var token Token
	err := c.requestJSON(ctx, http.MethodPost, c.Endpoints.Token, strings.NewReader(form.Encode()), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"User-Agent":   oauthUserAgent,
	}, &token)
	if err != nil {
		return Token{}, err
	}
	if strings.TrimSpace(token.AccessToken) == "" {
		return Token{}, errors.New("Google OAuth response does not contain access_token")
	}
	if token.ExpiresIn <= 0 {
		return Token{}, errors.New("Google OAuth response contains an invalid expires_in")
	}
	token.AccessToken = strings.TrimSpace(token.AccessToken)
	if strings.TrimSpace(token.RefreshToken) == "" {
		token.RefreshToken = refreshToken
	} else {
		token.RefreshToken = strings.TrimSpace(token.RefreshToken)
	}
	return token, nil
}

func (c *Client) fetchEmail(ctx context.Context, accessToken string) (string, error) {
	var userInfo struct {
		Email string `json:"email"`
	}
	err := c.requestJSON(ctx, http.MethodGet, c.Endpoints.UserInfo, nil, map[string]string{
		"Authorization": "Bearer " + accessToken,
		"User-Agent":    oauthUserAgent,
	}, &userInfo)
	if err != nil {
		return "", err
	}
	email := strings.TrimSpace(userInfo.Email)
	if email == "" {
		return "", errors.New("Google UserInfo response does not contain email")
	}
	return email, nil
}

type Login struct {
	Token    Token
	Email    string
	IssuedAt time.Time
}

func (c *Client) Login(ctx context.Context, refreshToken string, now func() time.Time) (Login, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" || strings.IndexFunc(refreshToken, unicode.IsSpace) >= 0 {
		return Login{}, errors.New("refresh token is empty or contains whitespace")
	}
	token, err := c.refreshAccessToken(ctx, refreshToken)
	if err != nil {
		return Login{}, err
	}
	issuedAt := now().UTC()
	email, err := c.fetchEmail(ctx, token.AccessToken)
	if err != nil {
		return Login{}, err
	}
	return Login{Token: token, Email: email, IssuedAt: issuedAt}, nil
}

func (login Login) Expiry() string {
	return login.IssuedAt.Add(time.Duration(login.Token.ExpiresIn) * time.Second).Format(time.RFC3339)
}
