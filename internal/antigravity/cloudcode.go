package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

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
			if projectID := strings.TrimSpace(typed); projectID != "" {
				return projectID
			}
		case map[string]any:
			if id, ok := typed["id"].(string); ok && strings.TrimSpace(id) != "" {
				return strings.TrimSpace(id)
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
			if isDefault && strings.TrimSpace(id) != "" {
				return strings.TrimSpace(id)
			}
		}
	}
	if tier, ok := loadResponse["currentTier"].(map[string]any); ok {
		if id, ok := tier["id"].(string); ok && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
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

func (c *Client) ProjectID(ctx context.Context, accessToken string) (string, error) {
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
