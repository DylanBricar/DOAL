package main

import (
	"cmp"
	"slices"

	"doal/torrent"
	"doal/web"
)

func (e *Engine) GetTrackerStats() []web.TrackerStats {
	e.mu.RLock()
	dispatcher := e.dispatcher
	e.mu.RUnlock()
	if dispatcher == nil {
		return nil
	}
	return e.trackerStats(dispatcher.UploadedPerTorrent())
}

func (e *Engine) trackerStats(uploaded map[string]int64) []web.TrackerStats {
	return collectTrackerStats(e.GetTorrents(), uploaded, e.GetPausedTorrents())
}

func collectTrackerStats(torrents []*torrent.Torrent, uploaded map[string]int64, paused map[string]bool) []web.TrackerStats {
	byAuthority := make(map[string]web.TrackerStats)
	for _, t := range torrents {
		authorities := t.TrackerAuthorities()
		for _, authority := range authorities {
			entry, exists := byAuthority[authority]
			if !exists {
				entry = web.TrackerStats{Domain: authority, Paused: true}
			}
			entry.TorrentCount++
			entry.Paused = entry.Paused && paused[t.InfoHashHex]
			if len(authorities) == 1 {
				entry.TotalUploaded += uploaded[t.InfoHashHex]
			} else {
				entry.MultiTrackerCount++
			}
			byAuthority[authority] = entry
		}
	}
	stats := make([]web.TrackerStats, 0, len(byAuthority))
	for _, entry := range byAuthority {
		stats = append(stats, entry)
	}
	slices.SortFunc(stats, func(a, b web.TrackerStats) int {
		return cmp.Compare(a.Domain, b.Domain)
	})
	return stats
}
