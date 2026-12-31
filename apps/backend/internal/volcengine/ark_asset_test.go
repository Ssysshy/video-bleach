package volcengine

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTOSClientEndpointAndPresign(t *testing.T) {
	c := NewTOSClient("AKTEST123", "SKTEST456", "my-bucket", "cn-beijing", "")
	if c.Endpoint != "tos-cn-beijing.volces.com" {
		t.Fatalf("unexpected public endpoint: %s", c.Endpoint)
	}
	if c.InternalEndpoint != "tos-cn-beijing.ivolces.com" {
		t.Fatalf("unexpected internal endpoint: %s", c.InternalEndpoint)
	}

	fixedTime := time.Date(2026, 6, 15, 8, 30, 0, 0, time.UTC)
	u, err := c.presignGetURLAt("video-bleach/avatars/1_test photo.jpg", 30*time.Minute, true, fixedTime)
	if err != nil {
		t.Fatalf("presign failed: %v", err)
	}
	parsed, err := url.Parse(u)
	if err != nil {
		t.Fatalf("invalid url: %v", err)
	}
	if parsed.Host != "my-bucket.tos-cn-beijing.ivolces.com" {
		t.Fatalf("unexpected host: %s", parsed.Host)
	}
	if !strings.Contains(u, "1_test%20photo.jpg") {
		t.Fatalf("space should be RFC3986 encoded as %%20: %s", u)
	}
	q := parsed.Query()
	if q.Get("X-Tos-Algorithm") != "TOS4-HMAC-SHA256" {
		t.Fatalf("unexpected algorithm: %s", q.Get("X-Tos-Algorithm"))
	}
	if q.Get("X-Tos-Credential") != "AKTEST123/20260615/cn-beijing/tos/request" {
		t.Fatalf("unexpected credential: %s", q.Get("X-Tos-Credential"))
	}
	if q.Get("X-Tos-Date") != "20260615T083000Z" {
		t.Fatalf("unexpected date: %s", q.Get("X-Tos-Date"))
	}
	if q.Get("X-Tos-Expires") != "1800" {
		t.Fatalf("unexpected expires: %s", q.Get("X-Tos-Expires"))
	}
	if len(q.Get("X-Tos-Signature")) != 64 {
		t.Fatalf("signature should be 64 hex chars, got: %s", q.Get("X-Tos-Signature"))
	}
}

func TestNormalizeTOSEndpointStripsSchemeAndBucket(t *testing.T) {
	got := normalizeTOSEndpoint("https://my-bucket.tos-cn-beijing.volces.com/", "my-bucket", "cn-beijing")
	if got != "tos-cn-beijing.volces.com" {
		t.Fatalf("expected tos-cn-beijing.volces.com, got %s", got)
	}
}

func TestArkAssetClientSignatureHeader(t *testing.T) {
	c := NewArkAssetClient("AKDEMO", "SKDEMO", "default")
	query := buildCanonicalQuery([][2]string{
		{"Action", "ListAssetGroups"},
		{"Version", "2024-01-01"},
	})
	if query != "Action=ListAssetGroups&Version=2024-01-01" {
		t.Fatalf("unexpected canonical query: %s", query)
	}
	req, _ := http.NewRequest(http.MethodPost, "https://"+c.Host+"/?"+query, nil)
	fixedTime := time.Date(2026, 6, 15, 8, 30, 0, 0, time.UTC)
	c.signOpenAPIRequest(req, query, []byte(`{"ProjectName":"default"}`), fixedTime)

	auth := req.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "HMAC-SHA256 Credential=AKDEMO/20260615/cn-beijing/ark/request, SignedHeaders=content-type;host;x-content-sha256;x-date, Signature=") {
		t.Fatalf("unexpected Authorization header: %s", auth)
	}
	if req.Header.Get("X-Date") != "20260615T083000Z" {
		t.Fatalf("unexpected X-Date: %s", req.Header.Get("X-Date"))
	}
	if len(req.Header.Get("X-Content-Sha256")) != 64 {
		t.Fatalf("unexpected X-Content-Sha256: %s", req.Header.Get("X-Content-Sha256"))
	}
}

func TestSanitizeVolcCredential(t *testing.T) {
	cases := map[string]string{
		"Access Key ID: AKLT1234567890":      "AKLT1234567890",
		"Access Key ID AKLT1234567890":       "AKLT1234567890",
		"AccessKeyID：AKLT1234567890":        "AKLT1234567890",
		"Secret Access Key: TldWabc==":       "TldWabc==",
		"  \"AKLT9999\"  ":                   "AKLT9999",
		"AccessKey ID\tAKLT8888":             "AKLT8888",
	}
	for in, want := range cases {
		if got := SanitizeVolcCredential(in); got != want {
			t.Fatalf("SanitizeVolcCredential(%q) = %q, want %q", in, got, want)
		}
	}
}
