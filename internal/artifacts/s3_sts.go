package artifacts

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BuildPrefixSessionPolicy returns a strict IAM inline policy scoping temporary STS credentials
// exclusively to bucket + keyPrefix (read-only or read-write).
func BuildPrefixSessionPolicy(bucket, keyPrefix string, write bool) (string, error) {
	if strings.TrimSpace(bucket) == "" {
		return "", fmt.Errorf("bucket is required for STS session policy")
	}
	cleanPrefix := strings.TrimLeft(strings.TrimSpace(keyPrefix), "/")
	if cleanPrefix != "" && !strings.HasSuffix(cleanPrefix, "/") {
		cleanPrefix += "/"
	}
	actions := []string{"s3:GetObject"}
	if write {
		actions = []string{"s3:GetObject", "s3:PutObject", "s3:DeleteObject"}
	}
	doc := map[string]any{
		"Version": "2012-10-17",
		"Statement": []map[string]any{
			{
				"Effect":   "Allow",
				"Action":   []string{"s3:ListBucket"},
				"Resource": fmt.Sprintf("arn:aws:s3:::%s", bucket),
				"Condition": map[string]any{
					"StringLike": map[string]any{
						"s3:prefix": []string{cleanPrefix + "*"},
					},
				},
			},
			{
				"Effect":   "Allow",
				"Action":   actions,
				"Resource": fmt.Sprintf("arn:aws:s3:::%s/%s*", bucket, cleanPrefix),
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

type stsAssumeRoleXML struct {
	Result struct {
		Credentials struct {
			AccessKeyID     string `xml:"AccessKeyId"`
			SecretAccessKey string `xml:"SecretAccessKey"`
			SessionToken    string `xml:"SessionToken"`
		} `xml:"Credentials"`
	} `xml:"AssumeRoleResult"`
}

// AssumeRoleS3 exchanges parent AWS credentials for prefix-scoped STS temporary credentials.
func AssumeRoleS3(
	ctx context.Context,
	client *http.Client,
	stsEndpoint, region string,
	callerCreds AWSCredentials,
	roleARN, sessionName, sessionPolicy string,
	ttl time.Duration,
	now time.Time,
) (*AWSCredentials, error) {
	if strings.TrimSpace(roleARN) == "" {
		return nil, fmt.Errorf("roleArn is required for STS AssumeRole")
	}
	if strings.TrimSpace(region) == "" {
		region = "us-east-1"
	}
	if strings.TrimSpace(stsEndpoint) == "" {
		stsEndpoint = fmt.Sprintf("https://sts.%s.amazonaws.com", region)
	}
	if strings.TrimSpace(sessionName) == "" {
		sessionName = "osf-artifact-broker"
	}
	secs := int64(ttl.Seconds())
	if secs < 900 {
		secs = 900
	}
	if secs > 3600 {
		secs = 3600
	}

	form := url.Values{}
	form.Set("Action", "AssumeRole")
	form.Set("Version", "2011-06-15")
	form.Set("RoleArn", roleARN)
	form.Set("RoleSessionName", sessionName)
	form.Set("DurationSeconds", strconv.FormatInt(secs, 10))
	if strings.TrimSpace(sessionPolicy) != "" {
		form.Set("Policy", sessionPolicy)
	}
	bodyBytes := []byte(form.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, stsEndpoint, strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	SignRequestV4(req, callerCreds, region, "sts", sha256HexBytes(bodyBytes), now)

	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("STS AssumeRole request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read STS AssumeRole response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("STS AssumeRole HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	var parsed stsAssumeRoleXML
	if err := xml.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse STS AssumeRole XML: %w", err)
	}
	creds := parsed.Result.Credentials
	if creds.AccessKeyID == "" || creds.SecretAccessKey == "" {
		return nil, fmt.Errorf("STS AssumeRole returned empty credentials")
	}
	return &AWSCredentials{
		AccessKeyID:     creds.AccessKeyID,
		SecretAccessKey: creds.SecretAccessKey,
		SessionToken:    creds.SessionToken,
	}, nil
}
