package main

type webView2Config struct {
	DisabledFeatures      []string
	AdditionalBrowserArgs []string
}

// defaultWebView2DisabledFeatures lists Edge/Chromium features safe to disable
// via Wails v3 WindowsOptions.DisabledFeatures. Wails prepends msSmartScreenProtection,
// deduplicates the slice, and emits a single --disable-features=... flag.
//
// Intentionally kept enabled:
//   - CalculateNativeWinOcclusion (allows WebView2 to release RAM/GPU when hidden to tray/minimized)
//   - GPU hardware acceleration, hardware video/HLS decoding, WebAudio, WebGL, Gamepad API
var defaultWebView2DisabledFeatures = []string{
	// Edge UI / consumer clutter
	"msSmartScreenProtection",
	"msEdgeSidebarV2",
	"msUndersideButton",
	"msHubApps",
	"msEdgeCollections",
	"msEdgeShopping",
	"msEdgeMouseGestureSupported",
	"msEdgeMiniMenu",
	"msEdgeVisualSearch",

	// Media casting / local discovery / live captions
	"MediaRouter",
	"DialMediaRouteProvider",
	"GlobalMediaControls",
	"LiveCaption",

	// Background ML / telemetry / translation / ad-tech / cloud autofill
	"Translate",
	"AutofillServerCommunication",
	"OptimizationHints",
	"OptimizationGuideModelDownloading",
	"OptimizationHintsFetching",
	"OptimizationTargetPrediction",
	"InterestFeedContentSuggestions",
	"HeavyAdIntervention",
	"PrivacySandboxSettings4",
	"BrowsingTopics",

	// SPA RAM savings
	"BackForwardCache",
}

// defaultWebView2BrowserArgs lists safe Chromium CLI switches passed via
// Wails v3 WindowsOptions.AdditionalBrowserArgs. Do NOT add --disable-features
// here, because a second --disable-features flag overrides the one Wails builds
// from DisabledFeatures.
var defaultWebView2BrowserArgs = []string{
	"--disable-background-networking",
	"--disable-component-update",
	"--disable-domain-reliability",
	"--disable-sync",
	"--disable-default-apps",
	"--disable-extensions",
	"--disable-component-extensions-with-background-pages",
	"--disable-speech-api",
	"--disable-breakpad",
	"--disable-client-side-phishing-detection",
	"--disable-translate",
	"--no-first-run",
	"--no-default-browser-check",
	"--metrics-recording-only",
}

func buildWebView2Config(args []string, getenv func(string) string) webView2Config {
	disabled := make([]string, len(defaultWebView2DisabledFeatures))
	copy(disabled, defaultWebView2DisabledFeatures)

	browserArgs := make([]string, len(defaultWebView2BrowserArgs), len(defaultWebView2BrowserArgs)+1)
	copy(browserArgs, defaultWebView2BrowserArgs)

	// Enable GPU hardware acceleration by default for smooth 60fps animations and hardware video decoding.
	// DUCKE_DISABLE_GPU=1 provides an env default; explicit CLI flags override env and the last flag wins.
	disableGPU := getenv != nil && getenv("DUCKE_DISABLE_GPU") == "1"
	for _, arg := range args {
		switch arg {
		case "--disable-gpu":
			disableGPU = true
		case "--enable-gpu":
			disableGPU = false
		}
	}
	if disableGPU {
		browserArgs = append(browserArgs, "--disable-gpu")
	}

	return webView2Config{
		DisabledFeatures:      disabled,
		AdditionalBrowserArgs: browserArgs,
	}
}
