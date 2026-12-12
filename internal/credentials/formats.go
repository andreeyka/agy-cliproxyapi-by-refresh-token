// Package credentials formats and stores CLIProxyAPI and agy credentials.
package credentials

import (
	"encoding/json"

	"github.com/andreeyka/agygate/internal/antigravity"
)

type ProxyCredential struct {
	Type         string `json:"type"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Timestamp    int64  `json:"timestamp"`
	Expired      string `json:"expired"`
	Email        string `json:"email"`
	ProjectID    string `json:"project_id"`
}

func Proxy(login antigravity.Login, projectID string) ProxyCredential {
	return ProxyCredential{
		Type:         "antigravity",
		AccessToken:  login.Token.AccessToken,
		RefreshToken: login.Token.RefreshToken,
		ExpiresIn:    login.Token.ExpiresIn,
		Timestamp:    login.IssuedAt.UnixMilli(),
		Expired:      login.Expiry(),
		Email:        login.Email,
		ProjectID:    projectID,
	}
}

// agy stores consumer logins in this form.
type AgyLogin struct {
	AuthMethod   string   `json:"auth_method"`
	IDTokenEmail string   `json:"id_token_email"`
	IDToken      string   `json:"id_token,omitempty"`
	Token        agyToken `json:"token"`
}

type agyToken struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	RefreshToken string `json:"refresh_token"`
	Expiry       string `json:"expiry"`
	ExpiresIn    int64  `json:"expires_in"`
}

func Agy(login antigravity.Login) AgyLogin {
	tokenType := login.Token.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return AgyLogin{
		AuthMethod:   "consumer",
		IDTokenEmail: login.Email,
		IDToken:      login.Token.IDToken,
		Token: agyToken{
			AccessToken:  login.Token.AccessToken,
			TokenType:    tokenType,
			RefreshToken: login.Token.RefreshToken,
			Expiry:       login.Expiry(),
			ExpiresIn:    login.Token.ExpiresIn,
		},
	}
}

func Marshal(credential any) ([]byte, error) {
	data, err := json.MarshalIndent(credential, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
