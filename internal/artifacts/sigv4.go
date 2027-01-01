package artifacts

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AWSCredentials holds static or temporary SigV4 signing credentials.
type AWSCredentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(msg))
	return mac.Sum(nil)
}

func signingKeyV4(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

func awsURIEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		isUnreserved := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~'
		if isUnreserved || (c == '/' && !encodeSlash) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func canonicalQueryString(q url.Values, excludeKey string) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		if k == excludeKey {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		ek := awsURIEncode(k, true)
		for _, v := range vals {
			parts = append(parts, ek+"="+awsURIEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}

func canonicalURI(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		return "/"
	}
	decoded, err := url.PathUnescape(p)
	if err != nil {
		return p
	}
	return awsURIEncode(decoded, false)
}

// SignRequestV4 signs req using AWS Signature Version 4 headers (`Authorization`, `X-Amz-Date`,
// `X-Amz-Content-Sha256`, and optional `X-Amz-Security-Token`).
func SignRequestV4(req *http.Request, creds AWSCredentials, region, service, payloadHash string, now time.Time) {
	if payloadHash == "" {
		payloadHash = sha256HexBytes(nil)
	}
	ts := now.UTC()
	amzDate := ts.Format("20060102T150405Z")
	dateStamp := ts.Format("20060102")

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if creds.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", creds.SessionToken)
	} else {
		req.Header.Del("X-Amz-Security-Token")
	}

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}

	canonHeaders := map[string]string{
		"host":                 strings.TrimSpace(host),
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if creds.SessionToken != "" {
		canonHeaders["x-amz-security-token"] = strings.TrimSpace(creds.SessionToken)
	}
	if ct := strings.TrimSpace(req.Header.Get("Content-Type")); ct != "" {
		canonHeaders["content-type"] = ct
	}

	headerKeys := make([]string, 0, len(canonHeaders))
	for k := range canonHeaders {
		headerKeys = append(headerKeys, k)
	}
	sort.Strings(headerKeys)

	var hdrBuf strings.Builder
	for _, k := range headerKeys {
		hdrBuf.WriteString(k)
		hdrBuf.WriteByte(':')
		hdrBuf.WriteString(canonHeaders[k])
		hdrBuf.WriteByte('\n')
	}
	signedHeaders := strings.Join(headerKeys, ";")

	canonicalReq := strings.Join([]string{
		req.Method,
		canonicalURI(req.URL),
		canonicalQueryString(req.URL.Query(), ""),
		hdrBuf.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")

	kSigning := signingKeyV4(creds.SecretAccessKey, dateStamp, region, service)
	sig := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		creds.AccessKeyID, scope, signedHeaders, sig)
	req.Header.Set("Authorization", authHeader)
}

// PresignGetV4 returns a query-signed read-only GET URL using AWS Signature Version 4.
func PresignGetV4(rawURL string, creds AWSCredentials, region, service string, ttl time.Duration, now time.Time) (string, error) {
	if creds.AccessKeyID == "" || creds.SecretAccessKey == "" {
		return "", fmt.Errorf("missing credentials for SigV4 presign")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse URL for presign: %w", err)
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
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)

	q := u.Query()
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", creds.AccessKeyID+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", strconv.FormatInt(secs, 10))
	q.Set("X-Amz-SignedHeaders", "host")
	if creds.SessionToken != "" {
		q.Set("X-Amz-Security-Token", creds.SessionToken)
	}
	u.RawQuery = canonicalQueryString(q, "")

	canonicalReq := strings.Join([]string{
		http.MethodGet,
		canonicalURI(u),
		canonicalQueryString(q, "X-Amz-Signature"),
		"host:" + u.Host + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")

	kSigning := signingKeyV4(creds.SecretAccessKey, dateStamp, region, service)
	sig := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
	q.Set("X-Amz-Signature", sig)
	u.RawQuery = canonicalQueryString(q, "")
	return u.String(), nil
}

// VerifyPresignedGetV4 verifies an incoming SigV4 query-signed GET request against secretAccessKey and TTL.
func VerifyPresignedGetV4(req *http.Request, secretAccessKey, region, service string, now time.Time) bool {
	if req.Method != http.MethodGet || secretAccessKey == "" {
		return false
	}
	q := req.URL.Query()
	if q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" {
		return false
	}
	gotSig := strings.ToLower(q.Get("X-Amz-Signature"))
	amzDate := q.Get("X-Amz-Date")
	expiresStr := q.Get("X-Amz-Expires")
	cred := q.Get("X-Amz-Credential")
	if gotSig == "" || amzDate == "" || expiresStr == "" || cred == "" {
		return false
	}
	signedAt, err := time.Parse("20060102T150405Z", amzDate)
	if err != nil {
		return false
	}
	expSecs, err := strconv.ParseInt(expiresStr, 10, 64)
	if err != nil || expSecs < 1 {
		return false
	}
	if now.UTC().After(signedAt.Add(time.Duration(expSecs) * time.Second)) {
		return false
	}
	parts := strings.SplitN(cred, "/", 2)
	if len(parts) != 2 {
		return false
	}
	scope := parts[1]
	scopeParts := strings.Split(scope, "/")
	if len(scopeParts) != 4 || scopeParts[3] != "aws4_request" {
		return false
	}
	dateStamp := scopeParts[0]
	if region == "" {
		region = scopeParts[1]
	}
	if service == "" {
		service = scopeParts[2]
	}

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	canonicalReq := strings.Join([]string{
		http.MethodGet,
		canonicalURI(req.URL),
		canonicalQueryString(q, "X-Amz-Signature"),
		"host:" + strings.TrimSpace(host) + "\n",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service),
		sha256HexBytes([]byte(canonicalReq)),
	}, "\n")
	kSigning := signingKeyV4(secretAccessKey, dateStamp, region, service)
	expectedSig := strings.ToLower(hex.EncodeToString(hmacSHA256(kSigning, stringToSign)))
	return hmac.Equal([]byte(gotSig), []byte(expectedSig))
}
