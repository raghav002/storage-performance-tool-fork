package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAuthorizationRedactionMasksCompleteValues(t *testing.T) {
	for _, tt := range []struct{ name, in, want string }{
		{"bearer", "Authorization: Bearer CANARY_BEARER", "Authorization: [redacted]"},
		{"basic", "Authorization: Basic CANARY_BASIC", "Authorization: [redacted]"},
		{"mixed case", "aUtHoRiZaTiOn: bEaReR CANARY_CASE", "aUtHoRiZaTiOn: [redacted]"},
		{"tabs", "Authorization\t:\tBearer\tCANARY_TAB", "Authorization\t:\t[redacted]"},
		{"equals", "authorization=Bearer CANARY_EQUALS", "authorization=[redacted]"},
		{"space", "authorization Bearer CANARY_SPACE", "authorization [redacted]"},
		{"bare space value", "authorization CANARY_OPAQUE trailing", "authorization [redacted] trailing"},
		{"bare quoted value", `authorization "Basic CANARY_QUOTED" trailing`, `authorization "[redacted]" trailing`},
		{"opaque", "Authorization: CANARY_OPAQUE", "Authorization: [redacted]"},
		{"proxy", "Proxy-Authorization: Basic CANARY_PROXY", "Proxy-Authorization: [redacted]"},
		{"aws signature", "Authorization: AWS4-HMAC-SHA256 Credential=CANARY_ID/date/region/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=CANARY_SIGNATURE", "Authorization: [redacted]"},
		{"quoted JSON", `{"Authorization": "Bearer CANARY_JSON", "message": "kept"}`, `{"Authorization": "[redacted]", "message": "kept"}`},
		{"escaped quotes", `{"Authorization":"AWS4-HMAC-SHA256 Credential=\"CANARY_KEY\", Signature=CANARY_SIGNATURE","message":"kept"}`, `{"Authorization":"[redacted]","message":"kept"}`},
		{"single quoted", "authorization: 'Basic CANARY_SINGLE' trailing", "authorization: '[redacted]' trailing"},
		{"multiple quoted headers", `{"Authorization":"Bearer CANARY_ONE","Proxy-Authorization":"Basic CANARY_TWO"}`, `{"Authorization":"[redacted]","Proxy-Authorization":"[redacted]"}`},
		{"line boundaries", "Authorization: Bearer CANARY_LINE\r\nContent-Type: application/json\r\n", "Authorization: [redacted]\r\nContent-Type: application/json\r\n"},
		{"empty quoted", `{"authorization":""}`, `{"authorization":"[redacted]"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := redactLine(tt.in)
			if got != tt.want {
				t.Fatalf("redaction = %q; want %q", got, tt.want)
			}
			if strings.Contains(got, "CANARY_") {
				t.Fatal("credential remains in redacted text")
			}
			if again := redactLine(got); again != got {
				t.Fatalf("redaction is not idempotent: %q -> %q", got, again)
			}
			if strings.HasPrefix(tt.in, "{") && !json.Valid([]byte(got)) {
				t.Fatalf("redaction damaged JSON: %s", got)
			}
		})
	}
}

func TestAuthorizationRedactionPreservesUnrelatedTextAndOtherScrubbing(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"preauthorization: enabled", "preauthorization: enabled"},
		{"ordinary log entry", "ordinary log entry"},
		{"", ""},
		{"password=CANARY_PASSWORD\nAuthorization: Bearer CANARY_TOKEN", "password=[redacted]\nAuthorization: [redacted]"},
		{"--storage-auth-secret=CANARY_SECRET\nProxy-Authorization: Basic CANARY_PROXY", "--storage-auth-secret=[redacted]\nProxy-Authorization: [redacted]"},
	} {
		if got := redactLine(tt.in); got != tt.want {
			t.Errorf("redaction of %q = %q; want %q", tt.in, got, tt.want)
		}
	}
}
