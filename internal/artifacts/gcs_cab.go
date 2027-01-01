package artifacts

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultGoogleTokenURL = "https://oauth2.googleapis.com/token"
	DefaultGoogleSTSURL   = "https://sts.googleapis.com/v1/token"
)

// ServiceAccountKey holds parsed Google Cloud service account JSON fields for pure-Go JWT signing.
type ServiceAccountKey struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// ParseServiceAccountJSON parses and validates a GCP service account JSON key.
func ParseServiceAccountJSON(raw []byte) (ServiceAccountKey, *rsa.PrivateKey, error) {
	var sa ServiceAccountKey
	if err := json.Unmarshal(raw, &sa); err != nil {
		return sa, nil, fmt.Errorf("parse GCP service account JSON: %w", err)
	}
	if strings.TrimSpace(sa.ClientEmail) == "" || strings.TrimSpace(sa.PrivateKey) == "" {
		return sa, nil, fmt.Errorf("GCP service account JSON missing client_email or private_key")
	}
	key, err := parseRSAPEM([]byte(sa.PrivateKey))
	if err != nil {
		return sa, nil, err
	}
	return sa, key, nil
}

func parseRSAPEM(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, fmt.Errorf("invalid RSA private key PEM")
	}
	if pk, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := pk.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("private key is not RSA")
		}
		return rsaKey, nil
	}
	if rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return rsaKey, nil
	}
	return nil, fmt.Errorf("failed to parse RSA private key")
}

// SignServiceAccountJWT signs an RS256 OAuth2 assertion JWT for Google's token endpoint.
func SignServiceAccountJWT(sa ServiceAccountKey, rsaKey *rsa.PrivateKey, scope, audience string, now time.Time) (string, error) {
	if strings.TrimSpace(audience) == "" {
		audience = DefaultGoogleTokenURL
	}
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	iat := now.UTC().Unix()
	claims, _ := json.Marshal(map[string]any{
		"iss":   sa.ClientEmail,
		"scope": scope,
		"aud":   audience,
		"iat":   iat,
		"exp":   iat + 3600,
	})
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// BuildGCSCredentialAccessBoundary builds a CAB JSON policy strictly restricting a token to bucket + keyPrefix.
func BuildGCSCredentialAccessBoundary(bucket, keyPrefix string, write bool) map[string]any {
	cleanPrefix := strings.TrimLeft(strings.TrimSpace(keyPrefix), "/")
	if cleanPrefix != "" && !strings.HasSuffix(cleanPrefix, "/") {
		cleanPrefix += "/"
	}
	perms := []string{"inRole:roles/storage.objectViewer"}
	if write {
		perms = []string{"inRole:roles/storage.objectAdmin"}
	}
	escapedPrefix := strings.ReplaceAll(cleanPrefix, "'", "\\'")
	return map[string]any{
		"accessBoundary": map[string]any{
			"accessBoundaryRules": []map[string]any{
				{
					"availableResource":    "//storage.googleapis.com/projects/_/buckets/" + bucket,
					"availablePermissions": perms,
					"availabilityCondition": map[string]any{
						"title":      "osf-prefix-ceiling",
						"expression": fmt.Sprintf("resource.name.startsWith('projects/_/buckets/%s/objects/%s')", bucket, escapedPrefix),
					},
				},
			},
		},
	}
}

// ExchangeGCSDownscopedToken exchanges a GCP service account key for a prefix-scoped Credential Access Boundary token.
func ExchangeGCSDownscopedToken(
	ctx context.Context,
	client *http.Client,
	tokenURL, stsURL string,
	sa ServiceAccountKey,
	rsaKey *rsa.PrivateKey,
	bucket, keyPrefix string,
	write bool,
	now time.Time,
) (string, error) {
	if strings.TrimSpace(tokenURL) == "" {
		if strings.TrimSpace(sa.TokenURI) != "" {
			tokenURL = sa.TokenURI
		} else {
			tokenURL = DefaultGoogleTokenURL
		}
	}
	if strings.TrimSpace(stsURL) == "" {
		stsURL = DefaultGoogleSTSURL
	}
	scope := "https://www.googleapis.com/auth/devstorage.read_only"
	if write {
		scope = "https://www.googleapis.com/auth/devstorage.read_write"
	}
	jwtTok, err := SignServiceAccountJWT(sa, rsaKey, scope, tokenURL, now)
	if err != nil {
		return "", err
	}

	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", jwtTok)
	req1, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp1, err := client.Do(req1)
	if err != nil {
		return "", fmt.Errorf("GCP OAuth2 token exchange failed: %w", err)
	}
	defer resp1.Body.Close()
	body1, _ := io.ReadAll(io.LimitReader(resp1.Body, 1<<20))
	if resp1.StatusCode < 200 || resp1.StatusCode >= 300 {
		return "", fmt.Errorf("GCP OAuth2 HTTP %d: %s", resp1.StatusCode, strings.TrimSpace(string(body1)))
	}
	var tokRes struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body1, &tokRes); err != nil || tokRes.AccessToken == "" {
		return "", fmt.Errorf("GCP OAuth2 returned empty access_token")
	}

	boundary := BuildGCSCredentialAccessBoundary(bucket, keyPrefix, write)
	optionsBytes, _ := json.Marshal(boundary)
	stsPayload, _ := json.Marshal(map[string]any{
		"grantType":          "urn:ietf:params:oauth:grant-type:token-exchange",
		"requestedTokenType": "urn:ietf:params:oauth:token-type:access_token",
		"subjectTokenType":   "urn:ietf:params:oauth:token-type:access_token",
		"subjectToken":       tokRes.AccessToken,
		"options":            string(optionsBytes),
	})
	req2, err := http.NewRequestWithContext(ctx, http.MethodPost, stsURL, bytes.NewReader(stsPayload))
	if err != nil {
		return "", err
	}
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := client.Do(req2)
	if err != nil {
		return "", fmt.Errorf("GCP STS CAB exchange failed: %w", err)
	}
	defer resp2.Body.Close()
	body2, _ := io.ReadAll(io.LimitReader(resp2.Body, 1<<20))
	if resp2.StatusCode < 200 || resp2.StatusCode >= 300 {
		return "", fmt.Errorf("GCP STS HTTP %d: %s", resp2.StatusCode, strings.TrimSpace(string(body2)))
	}
	var stsRes struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body2, &stsRes); err != nil || stsRes.AccessToken == "" {
		return "", fmt.Errorf("GCP STS returned empty access_token")
	}
	return stsRes.AccessToken, nil
}

// PresignGCSGetV4 generates a GOOG4-RSA-SHA256 V4 signed read-only GET URL for a GCS object.
func PresignGCSGetV4(sa ServiceAccountKey, rsaKey *rsa.PrivateKey, bucket, objectName string, ttl time.Duration, now time.Time) (string, error) {
	if rsaKey == nil || sa.ClientEmail == "" {
		return "", fmt.Errorf("GCP service account key is required for V4 presign")
	}
	secs := int64(ttl.Seconds())
	if secs < 1 {
		secs = 60
	}
	if secs > 7*24*3600 {
		secs = 7 * 24 * 3600
	}
	ts := now.UTC()
	amzDate := ts.Format("20060102T150405Z")
	dateStamp := ts.Format("20060102")
	scope := dateStamp + "/auto/storage/goog4_request"

	host := "storage.googleapis.com"
	escapedPath := "/" + awsURIEncode(bucket, true) + "/" + awsURIEncode(strings.TrimLeft(objectName, "/"), false)

	q := url.Values{}
	q.Set("X-Goog-Algorithm", "GOOG4-RSA-SHA256")
	q.Set("X-Goog-Credential", sa.ClientEmail+"/"+scope)
	q.Set("X-Goog-Date", amzDate)
	q.Set("X-Goog-Expires", strconv.FormatInt(secs, 10))
	q.Set("X-Goog-SignedHeaders", "host")

	canonReq := strings.Join([]string{
		http.MethodGet,
		escapedPath,
		canonicalQueryString(q, ""),
		"host:" + host + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")
	stringToSign := strings.Join([]string{
		"GOOG4-RSA-SHA256",
		amzDate,
		scope,
		sha256HexBytes([]byte(canonReq)),
	}, "\n")
	digest := sha256.Sum256([]byte(stringToSign))
	sigBytes, err := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	q.Set("X-Goog-Signature", hex.EncodeToString(sigBytes))
	return "https://" + host + escapedPath + "?" + canonicalQueryString(q, ""), nil
}
