package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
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

const usage = `Turn an Antigravity refresh token into a CLIProxyAPI credential,
an Orca account, or the login of the Antigravity CLI (agy).

Usage:
  agy-cliproxyapi-by-refresh-token [options]

Options:
  -t, --refresh-token <token>  Refresh token (or use ANTIGRAVITY_REFRESH_TOKEN/stdin)
  -h, --help                   Show this help

Mode (choose one; a terminal shows a menu, scripts default to --cpa):
      --cpa                    Create a CLIProxyAPI credential file
      --orca                   Add the account to Orca; agy keeps its current login
                               (signed-out agy is signed in to the new account)
      --agy                    Install the login as agy's current account

Options for --cpa:
  -o, --output <file>          Default: ./antigravity-<email>.json
      --stdout                 Print JSON instead of writing a file
      --force                  Replace an existing file

Options for --agy:
      --force                  Replace an existing agy login without asking
                               (the replaced login is always backed up)

Examples:
  agy-cliproxyapi-by-refresh-token --cpa -o auth.json
  agy-cliproxyapi-by-refresh-token --orca
  agy-cliproxyapi-by-refresh-token --agy
  printf '%s' "$ANTIGRAVITY_REFRESH_TOKEN" | agy-cliproxyapi-by-refresh-token
`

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

type Credential struct {
	Type         string `json:"type"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Timestamp    int64  `json:"timestamp"`
	Expired      string `json:"expired"`
	Email        string `json:"email"`
	ProjectID    string `json:"project_id"`
}

type tokenResponse struct {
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

func nonEmpty(value string) string {
	return strings.TrimSpace(value)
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
		code := nonEmpty(payload.Error)
		description := nonEmpty(payload.ErrorDescription)
		detail := code
		if description != "" && !strings.EqualFold(description, code) {
			if detail != "" {
				detail += ": "
			}
			detail += description
		}
		if detail == "" {
			detail = nonEmpty(payload.Message)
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

func (c *Client) refreshAccessToken(ctx context.Context, refreshToken string) (tokenResponse, error) {
	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"refresh_token": {refreshToken},
		"grant_type":    {"refresh_token"},
	}
	var token tokenResponse
	err := c.requestJSON(ctx, http.MethodPost, c.Endpoints.Token, strings.NewReader(form.Encode()), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"User-Agent":   oauthUserAgent,
	}, &token)
	if err != nil {
		return tokenResponse{}, err
	}
	if nonEmpty(token.AccessToken) == "" {
		return tokenResponse{}, errors.New("Google OAuth response does not contain access_token")
	}
	if token.ExpiresIn <= 0 {
		return tokenResponse{}, errors.New("Google OAuth response contains an invalid expires_in")
	}
	token.AccessToken = nonEmpty(token.AccessToken)
	if nonEmpty(token.RefreshToken) == "" {
		token.RefreshToken = refreshToken
	} else {
		token.RefreshToken = nonEmpty(token.RefreshToken)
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
	email := nonEmpty(userInfo.Email)
	if email == "" {
		return "", errors.New("Google UserInfo response does not contain email")
	}
	return email, nil
}

func cloudCodeHeaders(accessToken string) map[string]string {
	return map[string]string{
		"Authorization": "Bearer " + accessToken,
		"Accept":        "*/*",
		"Content-Type":  "application/json",
		"User-Agent":    cloudCodeUserAgent,
	}
}

func extractProjectID(payload map[string]any) string {
	for _, key := range []string{"cloudaicompanionProject", "projectId", "project"} {
		value, ok := payload[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case string:
			if projectID := nonEmpty(typed); projectID != "" {
				return projectID
			}
		case map[string]any:
			if id, ok := typed["id"].(string); ok && nonEmpty(id) != "" {
				return nonEmpty(id)
			}
		}
	}
	return ""
}

func defaultTierID(loadResponse map[string]any) string {
	if tiers, ok := loadResponse["allowedTiers"].([]any); ok {
		for _, raw := range tiers {
			tier, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			isDefault, _ := tier["isDefault"].(bool)
			id, _ := tier["id"].(string)
			if isDefault && nonEmpty(id) != "" {
				return nonEmpty(id)
			}
		}
	}
	if tier, ok := loadResponse["currentTier"].(map[string]any); ok {
		if id, ok := tier["id"].(string); ok && nonEmpty(id) != "" {
			return nonEmpty(id)
		}
	}
	return "free-tier"
}

func (c *Client) onboardUser(ctx context.Context, accessToken, tierID string) (string, error) {
	body := map[string]any{
		"tier_id": tierID,
		"metadata": map[string]string{
			"ide_type":    "ANTIGRAVITY",
			"ide_version": "2.25.0",
			"ide_name":    "antigravity",
		},
	}
	encoded, _ := json.Marshal(body)
	for attempt := 0; attempt < 5; attempt++ {
		var operation map[string]any
		headers := cloudCodeHeaders(accessToken)
		headers["X-Goog-Api-Client"] = "gl-node/22.21.1"
		err := c.requestJSON(ctx, http.MethodPost, c.Endpoints.DailyCloudCode+"/"+cloudCodeAPIVersion+":onboardUser", bytes.NewReader(encoded), headers, &operation)
		if err != nil {
			return "", err
		}
		done, _ := operation["done"].(bool)
		if done {
			response, _ := operation["response"].(map[string]any)
			projectID := extractProjectID(response)
			if projectID == "" {
				return "", errors.New("onboardUser completed without project_id")
			}
			return projectID, nil
		}
		c.Sleep(2 * time.Second)
	}
	return "", errors.New("onboardUser did not complete after 5 attempts")
}

func (c *Client) fetchProjectID(ctx context.Context, accessToken string) (string, error) {
	encoded, _ := json.Marshal(map[string]any{
		"metadata": map[string]string{"ideType": "ANTIGRAVITY"},
	})
	var loadResponse map[string]any
	err := c.requestJSON(ctx, http.MethodPost, c.Endpoints.CloudCode+"/"+cloudCodeAPIVersion+":loadCodeAssist", bytes.NewReader(encoded), cloudCodeHeaders(accessToken), &loadResponse)
	if err != nil {
		return "", err
	}
	if projectID := extractProjectID(loadResponse); projectID != "" {
		return projectID, nil
	}
	return c.onboardUser(ctx, accessToken, defaultTierID(loadResponse))
}

type googleLogin struct {
	token    tokenResponse
	email    string
	issuedAt time.Time
}

func (c *Client) login(ctx context.Context, refreshToken string, now func() time.Time) (googleLogin, error) {
	refreshToken = nonEmpty(refreshToken)
	if refreshToken == "" || strings.IndexFunc(refreshToken, unicode.IsSpace) >= 0 {
		return googleLogin{}, errors.New("refresh token is empty or contains whitespace")
	}
	token, err := c.refreshAccessToken(ctx, refreshToken)
	if err != nil {
		return googleLogin{}, err
	}
	issuedAt := now().UTC()
	email, err := c.fetchEmail(ctx, token.AccessToken)
	if err != nil {
		return googleLogin{}, err
	}
	return googleLogin{token: token, email: email, issuedAt: issuedAt}, nil
}

func (login googleLogin) expiry() string {
	return login.issuedAt.Add(time.Duration(login.token.ExpiresIn) * time.Second).Format(time.RFC3339)
}

func (login googleLogin) proxyCredential(projectID string) Credential {
	return Credential{
		Type:         "antigravity",
		AccessToken:  login.token.AccessToken,
		RefreshToken: login.token.RefreshToken,
		ExpiresIn:    login.token.ExpiresIn,
		Timestamp:    login.issuedAt.UnixMilli(),
		Expired:      login.expiry(),
		Email:        login.email,
		ProjectID:    projectID,
	}
}

func credentialFileName(email string) (string, error) {
	address, err := mail.ParseAddress(email)
	if email == "" || len(email) > 240 || strings.Count(email, "@") != 1 || strings.Contains(email, "..") || strings.ContainsAny(email, `/\\:*?"<>|`) || err != nil || address.Address != email || address.Name != "" {
		return "", errors.New("Google UserInfo returned an email that is unsafe for a credential filename")
	}
	for _, char := range email {
		if char < '!' || char > '~' {
			return "", errors.New("Google UserInfo returned an email that is unsafe for a credential filename")
		}
	}
	return "antigravity-" + email + ".json", nil
}

func marshalCredential(credential any) ([]byte, error) {
	data, err := json.MarshalIndent(credential, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func readRefreshToken(input string, stdin io.Reader) (string, error) {
	refreshToken := nonEmpty(input)
	if refreshToken == "" {
		refreshToken = nonEmpty(os.Getenv("ANTIGRAVITY_REFRESH_TOKEN"))
	}
	if refreshToken == "" {
		if stdin == nil || isTerminal(stdin) {
			return "", errors.New("provide a refresh token with --refresh-token, ANTIGRAVITY_REFRESH_TOKEN, or stdin\n\n" + usage)
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return "", fmt.Errorf("read refresh token from stdin: %w", err)
		}
		refreshToken = nonEmpty(string(data))
	}
	return refreshToken, nil
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, client *Client, now func() time.Time) error {
	flags := flag.NewFlagSet("agy-cliproxyapi-by-refresh-token", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	var refreshToken string
	var output string
	var printStdout bool
	var force bool
	var cpa bool
	var orca bool
	var agy bool
	flags.StringVar(&refreshToken, "refresh-token", "", "")
	flags.StringVar(&refreshToken, "t", "", "")
	flags.StringVar(&output, "output", "", "")
	flags.StringVar(&output, "o", "", "")
	flags.BoolVar(&printStdout, "stdout", false, "")
	flags.BoolVar(&force, "force", false, "")
	flags.BoolVar(&cpa, "cpa", false, "")
	flags.BoolVar(&orca, "orca", false, "")
	flags.BoolVar(&agy, "agy", false, "")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err := io.WriteString(stdout, usage)
			return err
		}
		return fmt.Errorf("%w\n\n%s", err, usage)
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(flags.Args(), " "))
	}
	mode := ""
	for _, chosen := range []struct {
		set  bool
		name string
	}{{cpa, formatProxy}, {orca, formatOrca}, {agy, actionAgy}} {
		if chosen.set {
			if mode != "" {
				return errors.New("choose only one mode: --cpa, --orca or --agy")
			}
			mode = chosen.name
		}
	}
	if mode == formatOrca && (printStdout || output != "" || force) {
		return errors.New("--stdout, --output and --force are not used with --orca: it adds the account to Orca")
	}
	if mode == actionAgy && (printStdout || output != "") {
		return errors.New("--stdout and --output are for --cpa; --agy installs the login into agy itself")
	}
	if printStdout && output != "" {
		return errors.New("--stdout and --output cannot be used together")
	}
	if output != "" && isAgyTokenFile(output) {
		return errors.New("to install a login into agy use --agy instead of --output")
	}
	interactive := isTerminal(stdin) && isTerminal(stderr)
	if interactive {
		stdin = lineReader(stdin)
	}
	promptForFormat := !printStdout && output == "" && interactive && isTerminal(stdout)
	format, err := selectFormat(mode, promptForFormat, stdin, stderr)
	if err != nil {
		return err
	}
	switch format {
	case actionAgy:
		return installAgy(refreshToken, force, interactive, stdin, stderr, client, now)
	case formatOrca:
		return addToOrca(refreshToken, stdin, stderr, client, now)
	}
	ctx := context.Background()
	if output != "" {
		if _, err := mayReplaceDestination(output, force); err != nil {
			return err
		}
	}
	refreshToken, err = readRefreshToken(refreshToken, stdin)
	if err != nil {
		return err
	}
	login, err := client.login(ctx, refreshToken, now)
	if err != nil {
		return err
	}
	projectID, err := client.fetchProjectID(ctx, login.token.AccessToken)
	if err != nil {
		return err
	}
	data, err := marshalCredential(login.proxyCredential(projectID))
	if err != nil {
		return err
	}
	if printStdout {
		_, err = stdout.Write(data)
		return err
	}
	if output == "" {
		output, err = credentialFileName(login.email)
		if err != nil {
			return err
		}
	}
	destination, err := writeCredential(data, output, force)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stderr, "Saved CLIProxyAPI credential for %s: %s\n", login.email, destination)
	return err
}

// installAgy makes the login agy's current account. It touches only agy's own
// store and keeps a backup of a login it replaces.
func installAgy(refreshToken string, force, interactive bool, stdin io.Reader, stderr io.Writer, client *Client, now func() time.Time) error {
	store, err := currentAgyStore()
	if err != nil {
		return err
	}
	before, err := store.inspect()
	if err != nil {
		return err
	}
	if before.exists && !force {
		if !interactive {
			return fmt.Errorf("agy already has a login in %s. Use --force to replace it; the current login will be backed up", before.location(store))
		}
		ok, err := confirm(lineReader(stdin), stderr, fmt.Sprintf("В agy уже есть вход (%s). Он будет заменён, а резервная копия сохранится в %s. Продолжить?", before.location(store), filepath.Dir(store.path)))
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("cancelled; the current agy login was not changed")
		}
	}
	refreshToken, err = readRefreshToken(refreshToken, stdin)
	if err != nil {
		return err
	}
	login, err := client.login(context.Background(), refreshToken, now)
	if err != nil {
		return err
	}
	data, err := marshalCredential(login.agyCredential())
	if err != nil {
		return err
	}
	backup := ""
	if before.exists {
		backup, err = store.backup(before, func() string { return now().UTC().Format("20060102T150405Z") })
		if err != nil {
			return err
		}
	}
	if err := store.install(before, data); err != nil {
		return err
	}
	if backup != "" {
		if _, err := fmt.Fprintf(stderr, "Warning: replaced the previous agy login. Backup: %s\n", backup); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(stderr, "Installed agy login for %s in %s\n", login.email, before.location(store))
	return err
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, NewClient(), time.Now); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
