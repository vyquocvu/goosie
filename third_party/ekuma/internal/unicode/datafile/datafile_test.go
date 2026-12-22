// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package datafile_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"go/version"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unicode"

	"github.com/hajimehoshi/ekuma/internal/unicode/datafile"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestReadURL(t *testing.T) {
	body := []byte("unicode data payload")
	sum := sha256.Sum256(body)
	validHash := hex.EncodeToString(sum[:])
	wrongHash := strings.Repeat("0", 64)

	prevTransport := http.DefaultClient.Transport
	t.Cleanup(func() {
		http.DefaultClient.Transport = prevTransport
	})
	http.DefaultClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		if r.URL.Path == "/notfound" {
			http.NotFound(rec, r)
		} else {
			_, _ = rec.Write(body)
		}
		return rec.Result(), nil
	})

	const baseURL = "https://example.test"

	got, err := datafile.ReadURL(baseURL+"/ok", validHash)
	if err != nil {
		t.Fatalf("ReadURL valid: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Errorf("ReadURL valid = %q, want %q", got, body)
	}

	for _, tc := range []struct {
		name string
		path string
		hash string
		want error
	}{
		{
			name: "mismatched sha256",
			path: "/ok",
			hash: wrongHash,
			want: datafile.ErrChecksumMismatch,
		},
		{
			name: "empty sha256",
			path: "/ok",
			hash: "",
			want: datafile.ErrInvalidSHA256,
		},
		{
			name: "short sha256",
			path: "/ok",
			hash: "deadbeef",
			want: datafile.ErrInvalidSHA256,
		},
		{
			name: "uppercase sha256",
			path: "/ok",
			hash: strings.ToUpper(validHash),
			want: datafile.ErrInvalidSHA256,
		},
		{
			name: "non-hex sha256",
			path: "/ok",
			hash: strings.Repeat("g", 64),
			want: datafile.ErrInvalidSHA256,
		},
		{
			name: "non-200 status",
			path: "/notfound",
			hash: validHash,
			want: datafile.ErrHTTPStatus,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := datafile.ReadURL(baseURL+tc.path, tc.hash)
			if !errors.Is(err, tc.want) {
				t.Errorf("ReadURL(%s, %q) err = %v, want %v", tc.path, tc.hash, err, tc.want)
			}
		})
	}
}

func TestUnicodeVersion(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("go.mod unavailable on js/wasm")
	}
	goMod, err := os.ReadFile("../../../go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	match := regexp.MustCompile(`(?m)^[ \t]*go[ \t]+(\S+)`).FindSubmatch(goMod)
	if match == nil {
		t.Fatal("missing go directive in go.mod")
	}
	goRelease := version.Lang("go" + string(match[1]))
	if version.Lang(runtime.Version()) != goRelease {
		t.Skipf("go.mod specifies %s, running %s", goRelease, runtime.Version())
	}
	if got, want := datafile.UnicodeVersion, unicode.Version; got != want {
		t.Errorf("datafile.UnicodeVersion = %q, want %q from %s", got, want, runtime.Version())
	}
}
