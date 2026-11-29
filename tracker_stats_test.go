package main

import (
	"slices"
	"testing"

	"doal/torrent"
	"doal/web"
)

func TestCollectTrackerStatsKeepsAmbiguousBytesOutOfTrackerTotals(t *testing.T) {
	t.Parallel()

	torrents := []*torrent.Torrent{
		{InfoHashHex: "one", AnnounceURLs: []string{
			"https://Primary.example:8443/internal/announce",
			"https://primary.example.:8443/announce",
		}},
		{InfoHashHex: "two", AnnounceURLs: []string{
			"https://primary.example:8443/announce",
			"https://secondary.example/announce",
		}},
		{InfoHashHex: "three", AnnounceURLs: []string{"invalid URI"}},
	}
	got := collectTrackerStats(torrents, map[string]int64{"one": 200, "two": 900}, map[string]bool{"two": true})
	want := []web.TrackerStats{
		{Domain: "primary.example:8443", TotalUploaded: 200, TorrentCount: 2, MultiTrackerCount: 1},
		{Domain: "secondary.example", TorrentCount: 1, MultiTrackerCount: 1, Paused: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("tracker summary = %+v, want %+v", got, want)
	}
}
