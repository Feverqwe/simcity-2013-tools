package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestOfflineRendererNative(t *testing.T) {
	source := os.Getenv("SIMCITY_TEST_RENDERER_DLL")
	if source == "" {
		t.Skip("set SIMCITY_TEST_RENDERER_DLL to the original D3DX9_43.dll")
	}
	stock, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	patched, err := buildOfflineRenderer(stock)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	probe := filepath.Join(dir, "bench.exe")
	fixture := filepath.Join(dir, "offline-fixture.exe")
	originalDLL := filepath.Join(dir, "original.dll")
	patchedDLL := filepath.Join(dir, "offline.dll")
	for path, content := range map[string][]byte{originalDLL: stock, patchedDLL: patched} {
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}

	buildContext, stopBuild := context.WithTimeout(t.Context(), 2*time.Minute)
	defer stopBuild()
	build := exec.CommandContext(buildContext, "go", "build", "-o", probe, "./offline-native/bench")
	build.Env = append(os.Environ(), "GOOS=windows", "GOARCH=386", "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build x86 probe: %v\n%s", err, output)
	}

	for _, step := range []struct {
		name, exe, mode, input string
	}{
		{"original renderer", probe, "renderer", originalDLL},
		{"patched renderer in an unrelated executable", probe, "renderer", patchedDLL},
		{"fixture image", probe, "prepare", fixture},
		{"patched renderer and network behavior", fixture, "patch", patchedDLL},
	} {
		t.Run(step.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			if output, err := exec.CommandContext(ctx, step.exe, step.mode, step.input).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, output)
			} else if len(output) != 0 {
				t.Logf("%s", output)
			}
		})
	}
	if redirect := os.Getenv("SIMCITY_TEST_TRACE_PAYLOAD"); redirect != "" {
		t.Run("trace renderer routes only the launcher endpoint", func(t *testing.T) {
			payload, err := os.ReadFile(redirect)
			if err != nil {
				t.Fatal(err)
			}
			dll, err := buildRendererImage(stock, payload)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "redirect.dll")
			if err := os.WriteFile(path, dll, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, fixture, "redirect", path).CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			t.Logf("%s", output)
			if out := os.Getenv("SIMCITY_TEST_TRACE_RENDERER_OUT"); out != "" {
				if err := os.WriteFile(out, dll, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
