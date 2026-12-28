package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	s3Service              = "s3"
	s3Algorithm            = "AWS4-HMAC-SHA256"
	s3RootDir              = "qterm-backup/v1/"
	s3TimeFormat           = "20060102T150405Z"
	s3DateScopeFormat      = "20060102"
	s3DefaultTimeout       = 10 * time.Minute
	s3MaxPages             = 10000
	s3ProbeBody            = "qterm-backup-probe"
	s3ProbeKeyPrefix       = ".qterm-write-test-"
	s3MaxAccessKeyIDBytes  = 256
	s3MaxSecretAccessBytes = 1024
	s3MaxErrorCodeBytes    = 64

	s3MaxLogMessageBytes = 512
	s3MaxLogFieldBytes   = 256

	s3MaxUserDetailBytes  = 200
	s3MaxUserMessageBytes = 120
)

type S3Store struct {
	base            *url.URL
	region          string
	bucket          string
	root            string
	accessKeyID     string
	secretAccessKey string
	virtualHost     bool
	client          *http.Client
	now             func() time.Time
}

var _ Store = (*S3Store)(nil)

func NewS3Store(endpoint, region, bucket, prefix, accessKeyID, secretAccessKey string) (*S3Store, error) {
	return newS3Store(endpoint, region, bucket, prefix, accessKeyID, secretAccessKey, false)
}

func NewS3StoreWithVirtualHost(endpoint, region, bucket, prefix, accessKeyID, secretAccessKey string, virtualHost bool) (*S3Store, error) {
	return newS3Store(endpoint, region, bucket, prefix, accessKeyID, secretAccessKey, virtualHost)
}

func newS3Store(endpoint, region, bucket, prefix, accessKeyID, secretAccessKey string, virtualHost bool) (*S3Store, error) {
	base, err := parseS3Endpoint(endpoint)
	if err != nil {
		return nil, err
	}
	if !validS3Region(region) || !validS3Bucket(bucket) {
		return nil, ErrInvalidInput
	}
	if virtualHost && !s3VirtualHostEndpointValid(base.String()) {
		return nil, ErrInvalidInput
	}
	if strings.TrimSpace(prefix) != prefix {
		return nil, ErrInvalidInput
	}
	normalizedPrefix := normalizeS3Prefix(prefix)
	if !validateS3Prefix(normalizedPrefix) {
		return nil, ErrInvalidInput
	}
	if !validS3AccessKeyID(accessKeyID) || !validS3SecretAccessKey(secretAccessKey) {
		return nil, ErrInvalidInput
	}
	root := s3RootDir
	if normalizedPrefix != "" {
		root = normalizedPrefix + "/" + s3RootDir
	}
	store := &S3Store{
		base:            base,
		region:          region,
		bucket:          bucket,
		root:            root,
		accessKeyID:     accessKeyID,
		secretAccessKey: secretAccessKey,
		virtualHost:     virtualHost,
		now:             time.Now,
		client: &http.Client{
			Timeout: s3DefaultTimeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {

				return http.ErrUseLastResponse
			},
		},
	}
	return store, nil
}

func s3VirtualHostEndpointValid(endpoint string) bool {
	u, err := parseS3Endpoint(endpoint)
	if err != nil {
		return false
	}
	if u.Path != "" {
		return false
	}
	host := u.Hostname()
	if host == "" || strings.Contains(host, "%") || net.ParseIP(host) != nil {
		return false
	}

	if !strings.Contains(host, ".") {
		return false
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

func parseS3Endpoint(endpoint string) (*url.URL, error) {
	if endpoint == "" || strings.TrimSpace(endpoint) != endpoint {
		return nil, ErrInvalidInput
	}

	if strings.ContainsAny(endpoint, "?#") {
		return nil, ErrInvalidInput
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Opaque != "" {
		return nil, ErrInvalidInput
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, ErrInvalidInput
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, ErrInvalidInput
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u, nil
}

func validS3CredentialPart(value string, maxBytes int) bool {
	if value == "" || len(value) > maxBytes || strings.TrimSpace(value) == "" {
		return false
	}
	return !strings.ContainsAny(value, "\r\n\x00")
}

func validS3AccessKeyID(value string) bool {
	return validS3CredentialPart(value, s3MaxAccessKeyIDBytes)
}

func validS3SecretAccessKey(value string) bool {
	return validS3CredentialPart(value, s3MaxSecretAccessBytes)
}

func (s *S3Store) basePath() string {
	path := strings.TrimRight(s.base.Path, "/")
	if path == "" {
		return ""
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

func (s *S3Store) objectPath(key string) string {
	if s.virtualHost {
		return "/" + s.root + key
	}
	return s.basePath() + "/" + s.bucket + "/" + s.root + key
}

func (s *S3Store) listPath() string {
	if s.virtualHost {

		return "/"
	}

	return s.basePath() + "/" + s.bucket
}

func (s *S3Store) requestHost() string {
	if !s.virtualHost {
		return strings.ToLower(s.base.Host)
	}
	host := strings.ToLower(s.bucket) + "." + strings.ToLower(s.base.Hostname())
	if port := s.base.Port(); port != "" {
		return net.JoinHostPort(host, port)
	}
	return host
}

func (s *S3Store) signAndDo(ctx context.Context, method, decodedPath string, query url.Values, body []byte) ([]byte, int, error) {
	req, err := s.newSignedRequest(ctx, method, decodedPath, query, body)
	if err != nil {
		return nil, 0, newTargetTransportError(err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, newTargetTransportError(err)
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, storeMaxObjectBytes+1)
	data, readErr := io.ReadAll(limited)
	if readErr != nil {
		return nil, resp.StatusCode, newTargetTransportError(readErr)
	}
	if int64(len(data)) > storeMaxObjectBytes {
		return nil, resp.StatusCode, fmt.Errorf("%w: response too large", ErrTargetRejected)
	}
	return data, resp.StatusCode, nil
}

func (s *S3Store) newSignedRequest(ctx context.Context, method, decodedPath string, query url.Values, body []byte) (*http.Request, error) {
	now := s.now().UTC()
	amzDate := now.Format(s3TimeFormat)
	dateScope := now.Format(s3DateScopeFormat)
	payloadHash := sha256HexValue(body)
	canonicalURI := encodeS3Path(decodedPath)
	canonicalQuery := canonS3Query(query)
	host := s.requestHost()
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := "host:" + strings.TrimSpace(host) + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	canonicalRequest := method + "\n" +
		canonicalURI + "\n" +
		canonicalQuery + "\n" +
		canonicalHeaders + "\n" +
		signedHeaders + "\n" +
		payloadHash
	credentialScope := dateScope + "/" + s.region + "/" + s3Service + "/aws4_request"
	stringToSign := s3Algorithm + "\n" +
		amzDate + "\n" +
		credentialScope + "\n" +
		sha256HexString(canonicalRequest)
	signature := s3SignatureHex(s.secretAccessKey, dateScope, s.region, stringToSign)
	authorization := s3Algorithm + " Credential=" + s.accessKeyID + "/" + credentialScope +
		", SignedHeaders=" + signedHeaders + ", Signature=" + signature

	target := *s.base
	target.Host = host
	target.Path = decodedPath
	target.RawPath = canonicalURI
	target.RawQuery = canonicalQuery
	target.ForceQuery = false
	target.Fragment = ""
	target.RawFragment = ""
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return nil, err
	}
	req.Host = host
	req.Header.Set("x-amz-content-sha256", payloadHash)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("Authorization", authorization)
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	return req, nil
}

func sha256HexValue(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sha256HexString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func s3SigningKey(secretAccessKey, dateScope, region string) []byte {
	dateKey := hmacSHA256([]byte("AWS4"+secretAccessKey), dateScope)
	regionKey := hmacSHA256(dateKey, region)
	serviceKey := hmacSHA256(regionKey, s3Service)
	return hmacSHA256(serviceKey, "aws4_request")
}

func s3SignatureHex(secretAccessKey, dateScope, region, stringToSign string) string {
	return hex.EncodeToString(hmacSHA256(s3SigningKey(secretAccessKey, dateScope, region), stringToSign))
}

func encodeS3Path(path string) string {
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return encodeS3Component(path, false)
}

func encodeS3Component(value string, encodeSlash bool) string {
	var b strings.Builder
	b.Grow(len(value))
	const hexDigits = "0123456789ABCDEF"
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte('/')
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		}
	}
	return b.String()
}

func canonS3Query(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	type queryPair struct {
		name  string
		value string
	}
	pairs := make([]queryPair, 0, len(values))
	for name, vals := range values {
		encodedName := encodeS3Component(name, true)
		if len(vals) == 0 {
			pairs = append(pairs, queryPair{name: encodedName})
			continue
		}
		for _, value := range vals {
			pairs = append(pairs, queryPair{name: encodedName, value: encodeS3Component(value, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].name != pairs[j].name {
			return pairs[i].name < pairs[j].name
		}
		return pairs[i].value < pairs[j].value
	})
	var b strings.Builder
	for i, pair := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(pair.name)
		b.WriteByte('=')
		b.WriteString(pair.value)
	}
	return b.String()
}

type s3ErrorResponseXML struct {
	Code          string `xml:"Code"`
	Message       string `xml:"Message"`
	Resource      string `xml:"Resource"`
	RequestID     string `xml:"RequestId"`
	HostID        string `xml:"HostId"`
	BucketName    string `xml:"BucketName"`
	Key           string `xml:"Key"`
	Region        string `xml:"Region"`
	ArgumentName  string `xml:"ArgumentName"`
	ArgumentValue string `xml:"ArgumentValue"`
	Details       string `xml:"Details"`
}

var s3SensitiveLogPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)authorization\s*[:=]\s*[^\s][^\r\n]*`),
	regexp.MustCompile(`(?i)(?:x-amz-)?signature\s*[:=]\s*[0-9a-f]+`),
	regexp.MustCompile(`(?i)x-amz-credential\s*[:=]\s*\S+`),
	regexp.MustCompile(`(?i)x-amz-security-token\s*[:=]\s*\S+`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`),
}

type s3HTTPStatusError struct {
	kind   error
	method string
	status int
	code   string
	detail string
}

func (e *s3HTTPStatusError) Error() string {
	suffix := ""
	if e.code != "" {
		suffix = " (" + e.code + ")"
	}
	return fmt.Sprintf("%s: %s HTTP %d%s", e.kind, e.method, e.status, suffix)
}

func (e *s3HTTPStatusError) Unwrap() error {
	return e.kind
}

func (e *s3HTTPStatusError) safeTargetDetail() string {
	if e.detail != "" {
		return e.detail
	}
	detail := e.method + " HTTP " + strconv.Itoa(e.status)
	if e.code != "" {
		detail += " (" + e.code + ")"
	}
	return detail
}

func parseS3ErrorBody(body []byte) (s3ErrorResponseXML, bool) {
	var parsed s3ErrorResponseXML
	if len(body) == 0 {
		return parsed, false
	}
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return s3ErrorResponseXML{}, false
	}
	return parsed, true
}

func s3ErrorCodeFromBody(body []byte) string {
	parsed, ok := parseS3ErrorBody(body)
	if !ok {
		return ""
	}
	code := strings.TrimSpace(parsed.Code)
	if code == "" || len(code) > s3MaxErrorCodeBytes {
		return ""
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') &&
			c != '.' && c != '_' && c != '-' {
			return ""
		}
	}
	return code
}

func s3LogSafeText(value string, limit int, secrets ...string) string {
	if limit <= 0 {
		return ""
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	var b strings.Builder
	lastSpace := false
	for _, r := range value {
		if r == utf8.RuneError {
			continue
		}
		space := unicode.IsSpace(r) || unicode.IsControl(r)
		if space {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		lastSpace = false
		if b.Len()+utf8.RuneLen(r) > limit {
			break
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	for _, secret := range secrets {
		if len(secret) >= 4 {
			out = strings.ReplaceAll(out, secret, "[redacted]")
		}
	}
	for _, pattern := range s3SensitiveLogPatterns {
		out = pattern.ReplaceAllString(out, "[redacted]")
	}
	for len(out) > limit {
		_, size := utf8.DecodeLastRuneInString(out)
		out = out[:len(out)-size]
	}
	return strings.TrimSpace(out)
}

func logS3RequestFailure(method string, status int, parsed s3ErrorResponseXML, accessKeyID, secretAccessKey string) {
	attrs := []any{"event", "backup.s3.request_failed", "method", method, "status", status}
	add := func(key, value string, limit int) {
		if safe := s3LogSafeText(value, limit, accessKeyID, secretAccessKey); safe != "" {
			attrs = append(attrs, key, safe)
		}
	}
	add("code", parsed.Code, s3MaxErrorCodeBytes)
	add("message", parsed.Message, s3MaxLogMessageBytes)
	add("requestId", parsed.RequestID, s3MaxLogFieldBytes)
	add("hostId", parsed.HostID, s3MaxLogFieldBytes)
	add("resource", parsed.Resource, s3MaxLogFieldBytes)
	add("bucket", parsed.BucketName, s3MaxLogFieldBytes)
	add("key", parsed.Key, s3MaxLogFieldBytes)
	add("region", parsed.Region, 128)
	add("argumentName", parsed.ArgumentName, 128)
	add("argumentValue", parsed.ArgumentValue, s3MaxLogFieldBytes)
	add("details", parsed.Details, s3MaxLogMessageBytes)
	slog.Warn("backup.s3 request failed", attrs...)
}

func s3UserDetail(method string, status int, code string, parsed s3ErrorResponseXML, accessKeyID, secretAccessKey string) string {
	detail := method + " HTTP " + strconv.Itoa(status)
	if code != "" {
		detail += " (" + code + ")"
	}
	remaining := s3MaxUserDetailBytes - len(detail) - 2
	if remaining > s3MaxUserMessageBytes {
		remaining = s3MaxUserMessageBytes
	}
	if message := s3LogSafeText(parsed.Message, remaining, accessKeyID, secretAccessKey); message != "" {
		detail += ": " + message
	}

	fields := []struct {
		name  string
		value string
		limit int
	}{
		{"requestId", parsed.RequestID, 96},
		{"hostId", parsed.HostID, 96},
		{"region", parsed.Region, 48},
		{"argumentName", parsed.ArgumentName, 64},
		{"argumentValue", parsed.ArgumentValue, 96},
		{"details", parsed.Details, 120},
		{"resource", parsed.Resource, 96},
		{"bucket", parsed.BucketName, 64},
		{"key", parsed.Key, 96},
	}
	for _, field := range fields {
		prefix := "; " + field.name + "="
		remaining := s3MaxUserDetailBytes - len(detail) - len(prefix)
		if remaining <= 0 {
			break
		}
		value := s3LogSafeText(field.value, field.limit, accessKeyID, secretAccessKey)
		if value == "" {
			continue
		}

		if len(value) > remaining {
			continue
		}
		detail += prefix + value
	}
	return detail
}

func s3StatusError(method string, status int, body []byte) error {
	return buildS3StatusError(method, status, body, "", "")
}

func (s *S3Store) s3StatusError(method string, status int, body []byte) error {
	return buildS3StatusError(method, status, body, s.accessKeyID, s.secretAccessKey)
}

func buildS3StatusError(method string, status int, body []byte, accessKeyID, secretAccessKey string) error {
	parsed, _ := parseS3ErrorBody(body)
	code := s3ErrorCodeFromBody(body)
	kind := ErrTargetRejected
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		kind = ErrTargetAuth
	}
	logS3RequestFailure(method, status, parsed, accessKeyID, secretAccessKey)
	return &s3HTTPStatusError{
		kind:   kind,
		method: method,
		status: status,
		code:   code,
		detail: s3UserDetail(method, status, code, parsed, accessKeyID, secretAccessKey),
	}
}

func validateS3ObjectSize(size int64) error {
	if size < 0 || size > storeMaxObjectBytes {
		return fmt.Errorf("%w: object too large", ErrTargetRejected)
	}
	return nil
}

func newS3ProbeKey() (string, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return s3ProbeKeyPrefix + hex.EncodeToString(raw), nil
}

func (s *S3Store) Test(ctx context.Context) error {
	probeKey, err := newS3ProbeKey()
	if err != nil {
		return fmt.Errorf("%w: generate probe key: %w", ErrTargetTransport, err)
	}
	if err := s.Put(ctx, probeKey, []byte(s3ProbeBody)); err != nil {
		return err
	}
	_, _, _ = s.signAndDo(ctx, http.MethodDelete, s.objectPath(probeKey), nil, nil)
	return nil
}

func (s *S3Store) Get(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	data, status, err := s.signAndDo(ctx, http.MethodGet, s.objectPath(key), nil, nil)
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
		return data, nil
	case http.StatusNotFound:
		return nil, ErrObjectNotFound
	default:
		return nil, s.s3StatusError(http.MethodGet, status, data)
	}
}

func (s *S3Store) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if err := validateS3ObjectSize(int64(len(data))); err != nil {
		return err
	}
	body, status, err := s.signAndDo(ctx, http.MethodPut, s.objectPath(key), nil, data)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	default:
		return s.s3StatusError(http.MethodPut, status, body)
	}
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	body, status, err := s.signAndDo(ctx, http.MethodDelete, s.objectPath(key), nil, nil)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		return nil
	default:
		return s.s3StatusError(http.MethodDelete, status, body)
	}
}

type s3ListBucketResult struct {
	XMLName               xml.Name       `xml:"ListBucketResult"`
	Contents              []s3ListObject `xml:"Contents"`
	IsTruncated           bool           `xml:"IsTruncated"`
	NextContinuationToken string         `xml:"NextContinuationToken"`
}

type s3ListObject struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	Size         string `xml:"Size"`
}

func normalizeS3ListedKey(root, rawKey string) (string, bool) {
	if rawKey == "" {
		return "", false
	}
	decoded, err := url.PathUnescape(rawKey)
	if err != nil {
		return "", false
	}
	if !strings.HasPrefix(decoded, root) {
		return "", false
	}
	logicalKey := strings.TrimPrefix(decoded, root)
	if logicalKey == "" || validateObjectKey(logicalKey) != nil {
		return "", false
	}
	return logicalKey, true
}

func parseS3ListSize(raw string) (int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, true
	}
	size, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || size < 0 {
		return 0, false
	}
	return size, true
}

func parseS3ListTime(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return parsed.UTC()
	}
	return time.Time{}
}

func (s *S3Store) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	out := make([]ObjectInfo, 0)
	seenKeys := make(map[string]struct{})
	seenTokens := make(map[string]struct{})
	continuationToken := ""
	for page := 0; ; page++ {
		if page >= s3MaxPages {
			return nil, fmt.Errorf("%w: too many S3 list pages", ErrTargetRejected)
		}
		query := url.Values{}
		query.Set("list-type", "2")
		query.Set("prefix", s.root+prefix)
		if continuationToken != "" {
			query.Set("continuation-token", continuationToken)
		}
		body, status, err := s.signAndDo(ctx, http.MethodGet, s.listPath(), query, nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {

			return nil, s.s3StatusError(http.MethodGet, status, body)
		}
		var result s3ListBucketResult
		if err := xml.Unmarshal(body, &result); err != nil {
			return nil, fmt.Errorf("%w: invalid S3 list response", ErrTargetRejected)
		}
		for _, object := range result.Contents {
			logicalKey, ok := normalizeS3ListedKey(s.root, object.Key)
			if !ok {
				continue
			}
			if _, duplicate := seenKeys[logicalKey]; duplicate {
				continue
			}
			size, ok := parseS3ListSize(object.Size)
			if !ok {
				continue
			}
			seenKeys[logicalKey] = struct{}{}
			out = append(out, ObjectInfo{
				Key:     logicalKey,
				Size:    size,
				ModTime: parseS3ListTime(object.LastModified),
			})
		}
		if !result.IsTruncated {
			break
		}
		nextToken := strings.TrimSpace(result.NextContinuationToken)
		if nextToken == "" {
			return nil, fmt.Errorf("%w: S3 list truncated without continuation token", ErrTargetRejected)
		}
		if _, repeated := seenTokens[nextToken]; repeated {
			return nil, fmt.Errorf("%w: repeated S3 continuation token", ErrTargetRejected)
		}
		seenTokens[nextToken] = struct{}{}
		continuationToken = nextToken
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
