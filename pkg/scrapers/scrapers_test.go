package scrapers

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestScraperHelperProcess(t *testing.T) {
	if os.Getenv("DUCKE_TEST_HELPER") != "1" {
		return
	}
	if os.Getenv("DUCKE_HELPER_SLEEP") == "1" {
		fmt.Println(`{"type":"progress","stage":"waiting","current":0,"total":1,"message":"sleeping"}`)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}

	outPath := os.Getenv("DUCKE_OUTPUT_PATH")
	mode := os.Getenv("DUCKE_MODE")
	cfgJSON := os.Getenv("DUCKE_CONFIG_JSON")

	// Emit plain log containing a secret value (must be redacted by Manager)
	fmt.Printf("plain log mode=%s cfg=%s\n", mode, cfgJSON)
	fmt.Println(`{"type":"progress","stage":"scanning","current":1,"total":2,"message":"page 1"}`)
	fmt.Println(`{"type":"log","level":"info","message":"found 2 releases"}`)

	payload := map[string]interface{}{
		"name": "Helper Source",
		"downloads": []map[string]interface{}{
			{
				"title":      "Helper Game One",
				"uris":       []string{"magnet:?xt=urn:btih:1111111111111111111111111111111111111111"},
				"uploadDate": "2026-01-10T00:00:00Z",
				"fileSize":   "5 GB",
			},
			{
				"title":      "Helper Game Two",
				"uris":       []string{"magnet:?xt=urn:btih:2222222222222222222222222222222222222222"},
				"uploadDate": "2026-01-11T00:00:00Z",
				"fileSize":   "10 GB",
			},
		},
	}
	b, _ := json.Marshal(payload)
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir failed: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile(outPath, b, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write failed: %v\n", err)
		os.Exit(3)
	}
	fmt.Println(`{"type":"result","items":2}`)
	os.Exit(0)
}

func copySelfBinary(t *testing.T, dstDir string) string {
	t.Helper()
	name := "helper"
	if runtime.GOOS == "windows" {
		name = "helper.exe"
	}
	src, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dstPath := filepath.Join(dstDir, name)
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatal(err)
	}
	_ = dst.Close()
	return name
}

func TestValidateManifest_Rules(t *testing.T) {
	dir := t.TempDir()

	valid := &Manifest{
		SchemaVersion: 1,
		ID:            "valid-addon_1",
		Name:          "Valid Addon",
		Version:       "1.0.0",
		Runtime: RuntimeConfig{
			Type:  "node",
			Entry: PlatformEntry{Default: "index.mjs"},
		},
		Sources: []SourceSpec{{ID: "main", Name: "Main Source"}},
	}
	if err := ValidateManifest(valid, dir); err != nil {
		t.Fatalf("expected valid manifest, got: %v", err)
	}

	// Bad ID
	badID := *valid
	badID.ID = "../evil"
	if err := ValidateManifest(&badID, dir); err == nil {
		t.Fatal("expected error for invalid addon ID")
	}

	// Path traversal in entry
	badEntry := *valid
	badEntry.Runtime.Entry = PlatformEntry{Default: "../outside.js"}
	if err := ValidateManifest(&badEntry, dir); err == nil {
		t.Fatal("expected error for traversal entry")
	}

	// Unsupported runtime
	badRT := *valid
	badRT.Runtime.Type = "ruby"
	if err := ValidateManifest(&badRT, dir); err == nil {
		t.Fatal("expected error for unsupported runtime")
	}

	// Traversal in outputFile
	badOut := *valid
	badOut.Sources = []SourceSpec{{ID: "main", Name: "Main", OutputFile: "../../evil.json"}}
	if err := ValidateManifest(&badOut, dir); err == nil {
		t.Fatal("expected error for traversal outputFile")
	}
}

func TestArgsEnvAndSecretRedaction(t *testing.T) {
	addonSchema := []SettingField{
		{Key: "concurrency", Label: "Threads", Type: "number", Default: float64(4)},
	}
	srcSchema := []SettingField{
		{Key: "cookie", Label: "Cookie", Type: "secret"},
		{Key: "browser", Label: "Browser", Type: "boolean", Default: true},
	}
	merged, secrets := MergeSettings(addonSchema, srcSchema, nil, map[string]interface{}{
		"cookie": "bb_session=super-secret-token",
	})
	if len(secrets) != 1 || secrets[0] != "bb_session=super-secret-token" {
		t.Fatalf("unexpected secrets: %+v", secrets)
	}

	tpls := []ArgTemplate{
		{Literal: "{{source_id}}"},
		{When: "mode==update", Args: []string{"--update"}},
		{When: "mode==full", Args: []string{"--full"}},
		{When: "cfg.concurrency", Args: []string{"-c", "{{cfg.concurrency}}"}},
		{When: "cfg.cookie", Args: []string{"--cookie", "{{cfg.cookie}}"}},
		{When: "cfg.browser", Args: []string{"--browser"}},
		{When: "!cfg.missing", Args: []string{"--no-missing"}},
	}
	vars := map[string]string{"source_id": "rutracker", "output": "out.json"}
	argv := BuildCommandArgs(tpls, vars, "update", merged)
	got := strings.Join(argv, " ")
	want := "rutracker --update -c 4 --cookie bb_session=super-secret-token --browser --no-missing"
	if got != want {
		t.Fatalf("args mismatch:\ngot:  %s\nwant: %s", got, want)
	}

	redacted := RedactSecrets("using bb_session=super-secret-token now", secrets)
	if strings.Contains(redacted, "super-secret-token") || !strings.Contains(redacted, "***") {
		t.Fatalf("secret was not redacted: %q", redacted)
	}

	env := BuildCommandEnv(nil, map[string]string{"X_MODE": "{{mode}}"}, "my-addon", "rutracker", "update", "out.json", "data", "dir", merged)
	envJoined := strings.Join(env, "\n")
	for _, needle := range []string{"DUCKE_PROTOCOL_VERSION=1", "DUCKE_ADDON_ID=my-addon", "DUCKE_SOURCE_ID=rutracker", "DUCKE_MODE=update", "X_MODE=update"} {
		if !strings.Contains(envJoined, needle) {
			t.Errorf("missing env %q in:\n%s", needle, envJoined)
		}
	}
}

func makeZip(t *testing.T, zipPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestInstallFromZip_WrapperAndZipSlip(t *testing.T) {
	mgr := NewManager(t.TempDir(), Callbacks{})

	manifestJSON := `{
		"schemaVersion": 1,
		"id": "zip-demo",
		"name": "Zip Demo",
		"version": "1.2.0",
		"runtime": { "type": "node", "entry": { "default": "index.mjs" } },
		"sources": [{ "id": "main", "name": "Main" }]
	}`

	// 1. Single wrapper folder inside zip
	okZip := filepath.Join(t.TempDir(), "ok.zip")
	makeZip(t, okZip, map[string]string{
		"zip-demo-v1.2.0/manifest.json": manifestJSON,
		"zip-demo-v1.2.0/index.mjs":     "console.log('ok');",
	})
	view, err := mgr.InstallFromZip(okZip)
	if err != nil {
		t.Fatalf("InstallFromZip failed: %v", err)
	}
	if view.ID != "zip-demo" || view.IsLinked {
		t.Fatalf("unexpected installed view: %+v", view)
	}

	// 2. Zip-slip attack must be rejected
	evilZip := filepath.Join(t.TempDir(), "evil.zip")
	makeZip(t, evilZip, map[string]string{
		"../escape.txt": "pwn",
		"manifest.json": manifestJSON,
	})
	if _, err := mgr.InstallFromZip(evilZip); err == nil {
		t.Fatal("expected zip-slip archive to be rejected")
	}
}

func TestManager_SubprocessNDJSONRedactionAndStop(t *testing.T) {
	appDir := t.TempDir()
	addonDir := filepath.Join(t.TempDir(), "helper-addon")
	if err := os.MkdirAll(addonDir, 0755); err != nil {
		t.Fatal(err)
	}
	binName := copySelfBinary(t, addonDir)

	manifest := Manifest{
		SchemaVersion: 1,
		ID:            "helper-addon",
		Name:          "Helper Addon",
		Version:       "1.0.0",
		Runtime: RuntimeConfig{
			Type:  "binary",
			Entry: PlatformEntry{Default: binName},
			Args:  []ArgTemplate{{Literal: "-test.run=TestScraperHelperProcess"}},
			Env:   map[string]string{"DUCKE_TEST_HELPER": "1"},
		},
		Settings: []SettingField{
			{Key: "cookie", Label: "Cookie", Type: "secret"},
		},
		Sources: []SourceSpec{
			{ID: "demo", Name: "Demo Source"},
		},
	}
	mb, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(addonDir, "manifest.json"), mb, 0644); err != nil {
		t.Fatal(err)
	}

	var (
		mu              sync.Mutex
		sawProgress     bool
		importedPath    string
		importedItems   int
		logs            []LogLine
	)
	mgr := NewManager(appDir, Callbacks{
		OnProgress: func(ev RunProgressEvent) {
			mu.Lock()
			if ev.Stage == "scanning" && ev.Current == 1 && ev.Total == 2 {
				sawProgress = true
			}
			mu.Unlock()
		},
		OnLog: func(line LogLine) {
			mu.Lock()
			logs = append(logs, line)
			mu.Unlock()
		},
		OnCatalogReady: func(addonID, sourceID, sourceName, outputPath string) (int, error) {
			mu.Lock()
			importedPath = outputPath
			importedItems = 2
			mu.Unlock()
			return 2, nil
		},
	})

	if _, err := mgr.InstallFromFolder(addonDir); err != nil {
		t.Fatalf("InstallFromFolder failed: %v", err)
	}
	if err := mgr.UpdateConfig(ConfigUpdate{
		AddonID:       "helper-addon",
		ScheduleMode:  "interval",
		ScheduleHours: 6,
		AddonSettings: map[string]interface{}{"cookie": "top-secret-xyz"},
	}); err != nil {
		t.Fatal(err)
	}

	if err := mgr.RunSourceSync(context.Background(), "helper-addon", "demo", "update"); err != nil {
		t.Fatalf("RunSourceSync failed: %v", err)
	}

	mu.Lock()
	gotProgress := sawProgress
	gotPath := importedPath
	gotItems := importedItems
	logsCopy := append([]LogLine(nil), logs...)
	mu.Unlock()
	if !gotProgress {
		t.Errorf("expected NDJSON progress event to be received")
	}
	if gotPath == "" || gotItems != 2 {
		t.Errorf("expected OnCatalogReady invoked with output JSON, path=%q items=%d", gotPath, gotItems)
	}
	for _, l := range logsCopy {
		if strings.Contains(l.Message, "top-secret-xyz") {
			t.Errorf("secret leaked into logs: %q", l.Message)
		}
	}

	// Test StopCurrentRun against sleeping subprocess
	manifest.Runtime.Env["DUCKE_HELPER_SLEEP"] = "1"
	mb2, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(addonDir, "manifest.json"), mb2, 0644); err != nil {
		t.Fatal(err)
	}
	_ = mgr.Reload()

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- mgr.RunSourceSync(context.Background(), "helper-addon", "demo", "update")
	}()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.GetActiveRun().Active {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !mgr.StopCurrentRun() {
		t.Fatal("expected StopCurrentRun to return true while subprocess is active")
	}
	select {
	case err := <-doneCh:
		if err != context.Canceled {
			t.Fatalf("expected context.Canceled after stop, got: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("subprocess did not terminate promptly after StopCurrentRun")
	}
}
