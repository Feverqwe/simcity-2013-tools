package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetupResourceRetry(t *testing.T) {
	tests := []struct {
		name      string
		control   string
		tries     int
		wantRetry bool
		wantError string
	}{
		{name: "retry current resource", control: "retry\n", tries: 2, wantRetry: true},
		{name: "pause on EOF", tries: 1, wantRetry: true, wantError: "context canceled"},
		{name: "noninteractive fails", tries: 1, wantError: "503"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			attempts := 0
			client := &http.Client{Transport: setupTestTransport(func(req *http.Request) (*http.Response, error) {
				attempts++
				if attempts == 1 {
					return &http.Response{StatusCode: 503, Status: "503 Service Unavailable",
						Body: http.NoBody}, nil
				}
				body := "second resource"
				return &http.Response{StatusCode: 200, Status: "200 OK", ContentLength: int64(len(body)),
					Body: io.NopCloser(strings.NewReader(body))}, nil
			})}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			input, control := io.Pipe()
			defer input.Close()
			defer control.Close()
			retryEvents := 0
			runtime := setupRuntime{httpClient: client, emit: func(event any) error {
				if event.(setupEvent).Type != "retry-resource" {
					return nil
				}
				retryEvents++
				if test.control == "" {
					return control.Close()
				}
				_, err := io.WriteString(control, test.control)
				return err
			}}
			if test.wantRetry {
				runtime.waitForRetry = setupRetryControl(ctx, cancel, input)
			}
			first := filepath.Join(dir, "first")
			if err := os.WriteFile(first, []byte("prepared"), 0600); err != nil {
				t.Fatal(err)
			}
			firstHash, err := setupHash(first)
			if err != nil {
				t.Fatal(err)
			}
			if err := runtime.download(ctx, "First resource", first, "https://setup.invalid", firstHash, 1024); err != nil {
				t.Fatal(err)
			}
			second := filepath.Join(dir, "second")
			expected := setupBytesChange("second", "", []byte("second resource")).After
			err = runtime.download(ctx, "Second resource", second, "https://setup.invalid", expected, 1024)
			if test.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				if err := checkSetupState(second, expected); err != nil {
					t.Fatal(err)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("error = %v, expected %s", err, test.wantError)
				}
				if test.control == "" && test.wantRetry && !errors.Is(err, context.Canceled) {
					t.Fatalf("EOF returned %v", err)
				}
				if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("failed download was published: %v", err)
				}
			}
			if err := checkSetupState(first, firstHash); err != nil {
				t.Fatal(err)
			}
			if attempts != test.tries || (retryEvents == 1) != test.wantRetry {
				t.Fatalf("got %d requests and %d retry events", attempts, retryEvents)
			}
		})
	}
}

func TestSetupSpaceOnSharedVolume(t *testing.T) {
	requests := []setupSpaceRequest{{"game", "staged game files", 9 * setupMiB}, {"cache", "texture cache", 6 * setupMiB}}
	err := checkSetupVolumes(func(path string) (setupVolume, error) {
		return setupVolume{"shared", "shared disk", 14 * setupMiB}, nil
	}, requests)
	if err == nil || !strings.Contains(err.Error(), "staged game files, texture cache") {
		t.Fatalf("expected the combined reservation to exceed free space, got %v", err)
	}
	err = checkSetupVolumes(func(path string) (setupVolume, error) {
		return setupVolume{path, path, 14 * setupMiB}, nil
	}, requests)
	if err != nil {
		t.Fatal(err)
	}
}

type setupTestTransport func(*http.Request) (*http.Response, error)

func (transport setupTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}
