package provider

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.qbee.io/client"
)

func TestRedactError(t *testing.T) {
	const secret = "SECRET-abc123"

	tests := []struct {
		name    string
		err     error
		secrets []string
		want    string
	}{
		{
			name: "secret in the request URL",
			err: fmt.Errorf("error sending request: %w", &url.Error{
				Op:  "Get",
				URL: "https://example.com/api/v2/bootstrapkey/" + secret,
				Err: errors.New("connection refused"),
			}),
			secrets: []string{secret},
			want: `error sending request: Get "https://example.com/api/v2/bootstrapkey/` + redactedValue +
				`": connection refused`,
		},
		{
			name:    "secret in the response body",
			err:     fmt.Errorf(`error decoding JSON response (unexpected end of JSON input): {"%s": {`, secret),
			secrets: []string{secret},
			want:    `error decoding JSON response (unexpected end of JSON input): {"` + redactedValue + `": {`,
		},
		{
			name:    "secret in the API error",
			err:     client.Error{"error": "key " + secret + " not found"},
			secrets: []string{secret},
			want:    `{"error":"key ` + redactedValue + ` not found"}`,
		},
		{
			name:    "every occurrence of every secret",
			err:     fmt.Errorf("%s other-secret %s", secret, secret),
			secrets: []string{secret, "other-secret"},
			want:    redactedValue + " " + redactedValue + " " + redactedValue,
		},
		{
			name:    "empty secret is ignored",
			err:     errors.New("some error"),
			secrets: []string{""},
			want:    "some error",
		},
		{
			name: "no secrets",
			err:  errors.New("some error"),
			want: "some error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := redactError(tt.err, tt.secrets...)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}

			if strings.Contains(got, secret) {
				t.Errorf("message contains the secret: %q", got)
			}
		})
	}
}
