package driver

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDownloadUsesMirrorAndFallsBackOnlyWhenNeeded(t *testing.T) {
	for _, first := range []string{"verified", "corrupt", "HTTP error", "network error"} {
		t.Run(first, func(t *testing.T) {
			var requested []string
			client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				requested = append(requested, r.URL.String())
				body, status := "verified", http.StatusOK
				if r.URL.String() == URL {
					body = first
					if first == "HTTP error" {
						status = http.StatusServiceUnavailable
					}
					if first == "network error" {
						return nil, errors.New("offline")
					}
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			data, err := downloadVerified(context.Background(), client, []string{URL, OfficialURL}, func(b []byte) error {
				if string(b) != "verified" {
					return errors.New("checksum mismatch")
				}
				return nil
			}, func(string) {})
			if err != nil || string(data) != "verified" {
				t.Fatalf("download: %q, %v", data, err)
			}
			want := []string{URL}
			if first != "verified" {
				want = append(want, OfficialURL)
			}
			if !reflect.DeepEqual(requested, want) {
				t.Fatalf("sources: %v, want %v", requested, want)
			}
		})
	}
}

func TestDownloadCancellationDoesNotStartFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	requests := 0
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		cancel()
		return nil, ctx.Err()
	})}
	_, err := download(ctx, client, func(string) {})
	if !errors.Is(err, context.Canceled) || requests != 1 {
		t.Fatalf("requests=%d, error=%v", requests, err)
	}
}

func TestDownloadNeverAcceptsUnverifiedArchiveFromEitherSource(t *testing.T) {
	requests := 0
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("untrusted archive"))}, nil
	})}
	data, err := download(context.Background(), client, func(string) {})
	if err == nil || len(data) != 0 || requests != 2 {
		t.Fatalf("requests=%d, accepted=%d, error=%v", requests, len(data), err)
	}
}
