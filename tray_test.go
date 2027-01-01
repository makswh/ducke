package main

import (
	"testing"

	"gamevault/pkg/downloader"
)

func TestComputeDownloadTrayFlags(t *testing.T) {
	tests := []struct {
		name      string
		tasks     []downloader.DownloadProgressEvent
		wantPause bool
		wantRes   bool
	}{
		{
			name:      "empty list",
			tasks:     nil,
			wantPause: false,
			wantRes:   false,
		},
		{
			name: "downloading only",
			tasks: []downloader.DownloadProgressEvent{
				{Status: downloader.StatusDownloading},
			},
			wantPause: true,
			wantRes:   false,
		},
		{
			name: "queued only",
			tasks: []downloader.DownloadProgressEvent{
				{Status: downloader.StatusQueued},
			},
			wantPause: true,
			wantRes:   false,
		},
		{
			name: "scanning only",
			tasks: []downloader.DownloadProgressEvent{
				{Status: downloader.StatusScanning},
			},
			wantPause: true,
			wantRes:   false,
		},
		{
			name: "paused only",
			tasks: []downloader.DownloadProgressEvent{
				{Status: downloader.StatusPaused},
			},
			wantPause: false,
			wantRes:   true,
		},
		{
			name: "mixed downloading and paused",
			tasks: []downloader.DownloadProgressEvent{
				{Status: downloader.StatusDownloading},
				{Status: downloader.StatusPaused},
			},
			wantPause: true,
			wantRes:   true,
		},
		{
			name: "completed failed cancelled extracting",
			tasks: []downloader.DownloadProgressEvent{
				{Status: downloader.StatusCompleted},
				{Status: downloader.StatusFailed},
				{Status: downloader.StatusCancelled},
				{Status: downloader.StatusExtracting},
			},
			wantPause: false,
			wantRes:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotPause, gotRes := computeDownloadTrayFlags(tc.tasks)
			if gotPause != tc.wantPause || gotRes != tc.wantRes {
				t.Fatalf("computeDownloadTrayFlags() = (%v, %v), want (%v, %v)", gotPause, gotRes, tc.wantPause, tc.wantRes)
			}
		})
	}
}
