package main

import (
	"slices"
	"strings"
	"testing"
)

func TestWebView2ConfigDefaults(t *testing.T) {
	cfg := buildWebView2Config(nil, func(string) string { return "" })

	if len(cfg.DisabledFeatures) == 0 {
		t.Fatal("expected non-empty DisabledFeatures")
	}
	if len(cfg.AdditionalBrowserArgs) == 0 {
		t.Fatal("expected non-empty AdditionalBrowserArgs")
	}

	seenFeatures := make(map[string]struct{}, len(cfg.DisabledFeatures))
	for _, feat := range cfg.DisabledFeatures {
		if feat == "" {
			t.Fatal("DisabledFeatures contains empty entry")
		}
		if strings.ContainsAny(feat, ", \t\r\n") {
			t.Fatalf("DisabledFeatures entry %q contains comma or whitespace", feat)
		}
		if _, dup := seenFeatures[feat]; dup {
			t.Fatalf("duplicate DisabledFeatures entry %q", feat)
		}
		seenFeatures[feat] = struct{}{}
	}

	if _, disabled := seenFeatures["CalculateNativeWinOcclusion"]; disabled {
		t.Fatal("CalculateNativeWinOcclusion must remain enabled for tray/minimized memory savings")
	}

	seenArgs := make(map[string]struct{}, len(cfg.AdditionalBrowserArgs))
	for _, arg := range cfg.AdditionalBrowserArgs {
		if !strings.HasPrefix(arg, "--") {
			t.Fatalf("AdditionalBrowserArgs entry %q must start with --", arg)
		}
		if strings.ContainsAny(arg, " \t\r\n") {
			t.Fatalf("AdditionalBrowserArgs entry %q contains whitespace", arg)
		}
		if strings.HasPrefix(arg, "--disable-features") {
			t.Fatalf("AdditionalBrowserArgs must not contain %q; use DisabledFeatures instead", arg)
		}
		if _, dup := seenArgs[arg]; dup {
			t.Fatalf("duplicate AdditionalBrowserArgs entry %q", arg)
		}
		seenArgs[arg] = struct{}{}
	}

	for _, forbidden := range []string{
		"--disable-gpu",
		"--disable-renderer-backgrounding",
		"--disable-background-timer-throttling",
	} {
		if _, present := seenArgs[forbidden]; present {
			t.Fatalf("unexpected default browser arg %q", forbidden)
		}
	}
}

func TestWebView2ConfigGPUTogglePrecedence(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		envDisableGPU  string
		wantDisableGPU bool
	}{
		{name: "default enables GPU", wantDisableGPU: false},
		{name: "env disables GPU", envDisableGPU: "1", wantDisableGPU: true},
		{name: "flag disables GPU", args: []string{"--disable-gpu"}, wantDisableGPU: true},
		{name: "enable flag overrides env", args: []string{"--enable-gpu"}, envDisableGPU: "1", wantDisableGPU: false},
		{name: "last flag wins enable", args: []string{"--disable-gpu", "--enable-gpu"}, wantDisableGPU: false},
		{name: "last flag wins disable", args: []string{"--enable-gpu", "--disable-gpu"}, wantDisableGPU: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := buildWebView2Config(tc.args, func(key string) string {
				if key == "DUCKE_DISABLE_GPU" {
					return tc.envDisableGPU
				}
				return ""
			})
			got := slices.Contains(cfg.AdditionalBrowserArgs, "--disable-gpu")
			if got != tc.wantDisableGPU {
				t.Fatalf("contains --disable-gpu = %v, want %v (args=%v env=%q)", got, tc.wantDisableGPU, tc.args, tc.envDisableGPU)
			}
		})
	}
}

func TestWebView2ConfigReturnsFreshSlices(t *testing.T) {
	cfg1 := buildWebView2Config(nil, nil)
	origFeat := cfg1.DisabledFeatures[0]
	origArg := cfg1.AdditionalBrowserArgs[0]

	cfg1.DisabledFeatures[0] = "mutated"
	cfg1.AdditionalBrowserArgs[0] = "--mutated"

	cfg2 := buildWebView2Config(nil, nil)
	if cfg2.DisabledFeatures[0] != origFeat {
		t.Fatalf("DisabledFeatures mutated global slice: got %q, want %q", cfg2.DisabledFeatures[0], origFeat)
	}
	if cfg2.AdditionalBrowserArgs[0] != origArg {
		t.Fatalf("AdditionalBrowserArgs mutated global slice: got %q, want %q", cfg2.AdditionalBrowserArgs[0], origArg)
	}
}
