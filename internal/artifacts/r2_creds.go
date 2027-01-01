package artifacts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const DefaultCloudflareAPIBaseURL = "https://api.cloudflare.com"

type r2TempCredsRequest struct {
	Bucket            string   `json:"bucket"`
	ParentAccessKeyID string   `json:"parentAccessKeyId"`
	Permission        string   `json:"permission"`
	TTLSeconds        int      `json:"ttlSeconds"`
	Prefixes          []string `json:"prefixes,omitempty"`
}

type r2TempCredsResponse struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result struct {
		AccessKeyID     string `json:"accessKeyId"`
		SecretAccessKey string `json:"secretAccessKey"`
		SessionToken    string `json:"sessionToken"`
	} `json:"result"`
}

// MintR2TempCredentials requests prefix-scoped temporary R2 S3 credentials from Cloudflare's API.
func MintR2TempCredentials(
	ctx context.Context,
	client *http.Client,
	apiBaseURL, accountID, apiToken, parentAccessKeyID, bucket, permission string,
	prefixes []string,
	ttl time.Duration,
) (*AWSCredentials, error) {
	if strings.TrimSpace(apiBaseURL) == "" {
		apiBaseURL = DefaultCloudflareAPIBaseURL
	}
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(apiToken) == "" ||
		strings.TrimSpace(parentAccessKeyID) == "" || strings.TrimSpace(bucket) == "" {
		return nil, fmt.Errorf("r2 temp credentials require accountId, apiToken, parentAccessKeyId, and bucket")
	}
	if permission != "object-read-only" && permission != "object-read-write" {
		return nil, fmt.Errorf("unsupported r2 temp credential permission %q", permission)
	}
	ttlSecs := int(ttl.Seconds())
	if ttlSecs < 900 {
		ttlSecs = 900
	}
	if ttlSecs > 3600 {
		ttlSecs = 3600
	}

	payload := r2TempCredsRequest{
		Bucket:            bucket,
		ParentAccessKeyID: parentAccessKeyID,
		Permission:        permission,
		TTLSeconds:        ttlSecs,
		Prefixes:          prefixes,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	endpoint := fmt.Sprintf("%s/client/v4/accounts/%s/r2/temp-access-credentials",
		strings.TrimRight(apiBaseURL, "/"), accountID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Content-Type", "application/json")

	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("r2 temp credentials request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read r2 temp credentials response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("r2 temp credentials HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed r2TempCredsResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse r2 temp credentials response: %w", err)
	}
	if !parsed.Success || parsed.Result.AccessKeyID == "" || parsed.Result.SecretAccessKey == "" {
		msg := "API returned unsuccessful response"
		if len(parsed.Errors) > 0 {
			msg = parsed.Errors[0].Message
		}
		return nil, fmt.Errorf("r2 temp credentials denied: %s", msg)
	}
	return &AWSCredentials{
		AccessKeyID:     parsed.Result.AccessKeyID,
		SecretAccessKey: parsed.Result.SecretAccessKey,
		SessionToken:    parsed.Result.SessionToken,
	}, nil
}
