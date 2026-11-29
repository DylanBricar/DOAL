package web

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"doal/config"
	"doal/torrent"
)

// EngineController is the interface the web layer uses to drive the core engine.
// The concrete Engine type in main.go implements this interface.
type EngineController interface {
	Start() error
	Stop()
	SaveConfig(cfg *config.Config, baseRevision string) error
	GetConfig() *config.Config
	GetClientFiles() []string
	GetTorrents() []*torrent.Torrent
	IsSeeding() bool
	ImportTorrent(name string, data []byte) error
	GetActiveClient() string
	GetSpeeds() (speeds map[string]int64, totalUploaded int64, uploaded map[string]int64)
	GetAnnounceStates() []AnnounceState
	PauseTorrent(infoHashHex string)
	ResumeTorrent(infoHashHex string)
	PauseTracker(domain string)
	ResumeTracker(domain string)
	GetPausedTorrents() map[string]bool
	GetTrackerStats() []TrackerStats
	GetActiveTorrentHashes() []string
}

// TrackerStats describes loaded torrents by declared tracker authority. The
// byte total is computed locally and excludes torrents with multiple authorities.
type TrackerStats struct {
	Domain            string `json:"domain"`
	TotalUploaded     int64  `json:"totalUploaded"`
	TorrentCount      int    `json:"torrentCount"`
	MultiTrackerCount int    `json:"multiTrackerCount"`
	Paused            bool   `json:"paused"`
}

// AnnounceState holds per-torrent announce info for init replay.
type AnnounceState struct {
	InfoHashHex string
	Name        string
	Size        int64
	Seeders     int
	Leechers    int
	Interval    int
	AnnouncedAt string
	Uploaded    int64
}

// StompMessage is the envelope for all outgoing WebSocket messages.
type StompMessage struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

// Outgoing message type constants.
const (
	MsgConfigHasBeenLoaded    = "CONFIG_HAS_BEEN_LOADED"
	MsgConfigSaved            = "CONFIG_SAVED"
	MsgConfigConflict         = "CONFIG_SAVE_CONFLICT"
	MsgListOfClientFiles      = "LIST_OF_CLIENT_FILES"
	MsgGlobalSeedStarted      = "GLOBAL_SEED_STARTED"
	MsgGlobalSeedStopped      = "GLOBAL_SEED_STOPPED"
	MsgGlobalSeedStartFailed  = "GLOBAL_SEED_START_FAILED"
	MsgTorrentFileAdded       = "TORRENT_FILE_ADDED"
	MsgTorrentFileDeleted     = "TORRENT_FILE_DELETED"
	MsgTorrentImportFailed    = "FAILED_TO_ADD_TORRENT_FILE"
	MsgSuccessfullyAnnounce   = "SUCCESSFULLY_ANNOUNCE"
	MsgWillAnnounce           = "WILL_ANNOUNCE"
	MsgFailedToAnnounce       = "FAILED_TO_ANNOUNCE"
	MsgTooManyAnnouncesFailed = "TOO_MANY_ANNOUNCES_FAILED"
	MsgSeedingSpeedHasChanged = "SEEDING_SPEED_HAS_CHANGED"
	MsgInvalidConfig          = "INVALID_CONFIG"
	MsgTrackerStats           = "TRACKER_STATS"
)

// Incoming STOMP destination constants.
const (
	DestGlobalStart    = "/doal/global/start"
	DestGlobalStop     = "/doal/global/stop"
	DestConfigSave     = "/doal/config/save"
	DestTorrentsUpload = "/doal/torrents/upload"
	DestTorrentsDelete = "/doal/torrents/delete"
	DestTorrentsPause  = "/doal/torrents/pause"
	DestTorrentsResume = "/doal/torrents/resume"
	DestTrackerPause   = "/doal/tracker/pause"
	DestTrackerResume  = "/doal/tracker/resume"
	DestInitializeMe   = "/doal/initialize-me"
	DestConfig         = "/config"
	DestTorrents       = "/torrents"
	DestGlobal         = "/global"
	DestSpeed          = "/speed"
	DestAnnounce       = "/announce"
)

// Handlers bridges the web layer to the core engine.
type Handlers struct {
	server       *Server
	engine       EngineController
	configSaveMu sync.Mutex
}

// NewHandlers constructs a Handlers and wires it to the server's onMessage callback.
func NewHandlers(server *Server, engine EngineController) *Handlers {
	h := &Handlers{
		server: server,
		engine: engine,
	}
	server.onMessage = h.dispatch
	return h
}

// dispatch routes an incoming STOMP message to the correct handler.
// It is called for both SEND frames (data != nil) and SUBSCRIBE frames (data == nil).
func (h *Handlers) dispatch(clientID string, destination string, data []byte) {
	if data == nil && destination != DestInitializeMe {
		return
	}
	fmt.Printf("dispatch: client=%s dest=%q len=%d\n", clientID, destination, len(data))
	switch destination {
	case DestInitializeMe:
		h.handleInitializeMe(clientID)
	case DestGlobalStart:
		h.handleGlobalStart(clientID)
	case DestGlobalStop:
		h.handleGlobalStop()
	case DestConfigSave:
		h.handleConfigSave(clientID, data)
	case DestTorrentsUpload:
		h.handleTorrentUpload(clientID, data)
	case DestTorrentsDelete:
		h.handleTorrentDelete(data)
	case DestTorrentsPause:
		h.handleTorrentPause(data)
	case DestTorrentsResume:
		h.handleTorrentResume(data)
	case DestTrackerPause:
		h.handleTrackerPause(data)
	case DestTrackerResume:
		h.handleTrackerResume(data)
	case "/global", "/announce", "/config", "/torrents", "/speed":
		// SUBSCRIBE destinations — handled by STOMP layer, nothing to do here
	default:
		fmt.Printf("handlers: unhandled destination %q from client %s\n", destination, clientID)
	}
}

// handleInitializeMe sends the current full state to the newly subscribing client.
func (h *Handlers) handleInitializeMe(clientID string) {
	// Queue the initial snapshot in the same order as save broadcasts.
	h.configSaveMu.Lock()
	defer h.configSaveMu.Unlock()
	cfg := h.engine.GetConfig()
	clientFiles := h.engine.GetClientFiles()
	torrents := h.engine.GetTorrents()
	seeding := h.engine.IsSeeding()

	messages := []StompMessage{{
		Type:    MsgConfigHasBeenLoaded,
		Payload: configSnapshot(cfg),
	}, {
		Type:    MsgListOfClientFiles,
		Payload: map[string]interface{}{"clients": clientFiles},
	}}

	for _, t := range torrents {
		messages = append(messages, StompMessage{
			Type:    MsgTorrentFileAdded,
			Payload: torrentPayload(t),
		})
	}

	if seeding {
		messages = append(messages, StompMessage{
			Type:    MsgGlobalSeedStarted,
			Payload: map[string]interface{}{"client": h.engine.GetActiveClient(), "activeInfoHashes": h.engine.GetActiveTorrentHashes()},
		})

		// Replay active announce states so the UI shows "Torrents en Seed"
		for _, a := range h.engine.GetAnnounceStates() {
			messages = append(messages, StompMessage{
				Type: MsgSuccessfullyAnnounce,
				Payload: map[string]interface{}{
					"infoHash":          a.InfoHashHex,
					"torrentName":       a.Name,
					"torrentSize":       a.Size,
					"lastKnownSeeders":  a.Seeders,
					"lastKnownLeechers": a.Leechers,
					"lastKnownInterval": a.Interval,
					"lastAnnouncedAt":   a.AnnouncedAt,
					"requestEvent":      "STARTED",
					"uploaded":          a.Uploaded,
				},
			})
		}

		// Replay paused state for each torrent
		paused := h.engine.GetPausedTorrents()
		for hash, isPaused := range paused {
			if isPaused {
				messages = append(messages, StompMessage{
					Type:    "TORRENT_PAUSED",
					Payload: map[string]interface{}{"infoHash": hash},
				})
			}
		}

		// Replay current speeds
		speeds, totalUploaded, uploaded := h.engine.GetSpeeds()
		messages = append(messages, seedingSpeedMessage(speeds, totalUploaded, uploaded))

		// Send tracker stats
		trackerStats := h.engine.GetTrackerStats()
		messages = append(messages, trackerStatsMessage(trackerStats))
	} else {
		messages = append(messages, StompMessage{
			Type:    MsgGlobalSeedStopped,
			Payload: map[string]interface{}{},
		})
	}
	h.server.SendToClient(clientID, DestInitializeMe, messages)

	fmt.Printf("handlers: initialized client %s\n", clientID)
}

func (h *Handlers) handleGlobalStart(clientID string) {
	if err := h.engine.Start(); err != nil {
		fmt.Printf("handlers: engine start: %v\n", err)
		h.server.SendToClient(clientID, DestGlobal, StompMessage{Type: MsgGlobalSeedStartFailed})
		return
	}
	h.server.SendToAll(DestGlobal, StompMessage{
		Type:    MsgGlobalSeedStarted,
		Payload: map[string]interface{}{"client": h.engine.GetConfig().Client, "activeInfoHashes": h.engine.GetActiveTorrentHashes()},
	})
}

func (h *Handlers) handleGlobalStop() {
	h.engine.Stop()
	h.server.SendToAll(DestGlobal, StompMessage{
		Type:    MsgGlobalSeedStopped,
		Payload: map[string]interface{}{},
	})
}

type configSaveRequest struct {
	config.Config
	BaseRevision string `json:"baseRevision"`
}

func (h *Handlers) handleConfigSave(clientID string, data []byte) {
	var req configSaveRequest
	if err := json.Unmarshal(data, &req); err != nil {
		h.sendConfigSaveError(clientID, "Format de configuration invalide.")
		return
	}

	// Serialize saves through the dashboard update so subscribers receive them in order.
	h.configSaveMu.Lock()
	defer h.configSaveMu.Unlock()

	if req.BaseRevision == "" {
		h.sendConfigSaveError(clientID, "Recharge la page pour obtenir la version actuelle des réglages.")
		return
	}
	current := h.engine.GetConfig()
	if req.BaseRevision != current.Revision {
		h.server.SendToClient(clientID, DestConfig, StompMessage{Type: MsgConfigConflict, Payload: configSnapshot(current)})
		return
	}
	cfg := &req.Config
	if cfg.ProxyEnabled && cfg.ProxyURL == "" {
		cfg.ProxyURL = current.ProxyURL
	}
	if err := cfg.Validate(); err != nil {
		h.sendConfigSaveError(clientID, err.Error())
		return
	}
	if err := h.engine.SaveConfig(cfg, req.BaseRevision); err != nil {
		if errors.Is(err, config.ErrConfigConflict) {
			h.server.SendToClient(clientID, DestConfig, StompMessage{Type: MsgConfigConflict, Payload: configSnapshot(h.engine.GetConfig())})
			return
		}
		if errors.Is(err, config.ErrRequiresStoppedEngine) {
			h.sendConfigSaveError(clientID, "Arrête le seeding avant de modifier ce réglage.")
			return
		}
		fmt.Printf("handlers: saving config: %v\n", err)
		h.sendConfigSaveError(clientID, "Erreur lors de l’écriture du fichier de configuration.")
		return
	}

	h.server.SendToAll(DestConfig, StompMessage{
		Type:    MsgConfigHasBeenLoaded,
		Payload: configSnapshot(h.engine.GetConfig()),
	})
	h.server.SendToClient(clientID, DestConfig, StompMessage{Type: MsgConfigSaved})
}

func (h *Handlers) sendConfigSaveError(clientID, message string) {
	h.server.SendToClient(clientID, DestConfig, StompMessage{
		Type:    MsgInvalidConfig,
		Payload: map[string]string{"error": message},
	})
}

// torrentUploadRequest is the JSON body sent to /doal/torrents/upload.
type torrentUploadRequest struct {
	FileName  string `json:"fileName"`
	B64String string `json:"b64String"`
}

func (h *Handlers) handleTorrentUpload(clientID string, data []byte) {
	var req torrentUploadRequest
	if err := json.Unmarshal(data, &req); err != nil || req.FileName == "" || req.B64String == "" {
		h.reportTorrentImportError(clientID, "Le nom ou le contenu du fichier manque.")
		return
	}

	b64 := req.B64String
	if _, encoded, ok := strings.Cut(b64, ","); ok {
		b64 = encoded
	}
	torrentBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		h.reportTorrentImportError(clientID, "Le contenu du fichier n’a pas pu être décodé.")
		return
	}

	switch err := h.engine.ImportTorrent(req.FileName, torrentBytes); {
	case err == nil:
		return
	case errors.Is(err, torrent.ErrInvalidTorrentName):
		h.reportTorrentImportError(clientID, "Le nom du fichier .torrent est invalide.")
	case errors.Is(err, torrent.ErrInvalidMetainfo):
		h.reportTorrentImportError(clientID, "Le fichier .torrent est invalide ou incomplet.")
	case errors.Is(err, torrent.ErrDuplicateTorrent):
		h.reportTorrentImportError(clientID, "Ce torrent est déjà chargé.")
	case errors.Is(err, os.ErrExist):
		h.reportTorrentImportError(clientID, "Un fichier porte déjà ce nom.")
	default:
		fmt.Printf("handlers: torrent import storage error: %T\n", err)
		h.reportTorrentImportError(clientID, "Impossible d’enregistrer le torrent dans le dossier DOAL.")
	}
}

func (h *Handlers) reportTorrentImportError(clientID, message string) {
	h.server.SendToClient(clientID, DestTorrents, StompMessage{
		Type:    MsgTorrentImportFailed,
		Payload: map[string]string{"error": message},
	})
}

func (h *Handlers) handleTorrentDelete(data []byte) {
	// The JS sends JSON.stringify(hash) which is a JSON string like "abc123..."
	// Or it could be a raw string. Try to unmarshal as JSON string first.
	var infoHash string
	if err := json.Unmarshal(data, &infoHash); err != nil {
		// Fallback: use raw data as the hash
		infoHash = strings.TrimSpace(string(data))
	}

	if infoHash == "" {
		fmt.Println("handlers: torrent delete: empty hash")
		return
	}

	// Find the torrent file matching this infoHash
	torrents := h.engine.GetTorrents()
	for _, t := range torrents {
		if t.InfoHashHex == infoHash {
			if err := os.Remove(t.FilePath); err != nil {
				fmt.Printf("handlers: deleting torrent %q: %v\n", t.FilePath, err)
				return
			}
			fmt.Printf("handlers: torrent deleted: %s\n", t.FilePath)
			return
		}
	}
	fmt.Printf("handlers: torrent not found for hash %q\n", infoHash)
}

// infoHashRequest is the JSON body for single-torrent pause/resume.
type infoHashRequest struct {
	InfoHash string `json:"infoHash"`
}

// trackerDomainRequest is the JSON body for tracker-level pause/resume.
type trackerDomainRequest struct {
	Tracker string `json:"tracker"`
}

func (h *Handlers) handleTorrentPause(data []byte) {
	var req infoHashRequest
	if err := json.Unmarshal(data, &req); err != nil || req.InfoHash == "" {
		fmt.Printf("handlers: torrent pause: bad request: %v\n", err)
		return
	}
	h.engine.PauseTorrent(req.InfoHash)
	h.server.SendToAll(DestAnnounce, StompMessage{Type: "TORRENT_PAUSED", Payload: map[string]interface{}{"infoHash": req.InfoHash}})
	fmt.Printf("handlers: torrent paused: %s\n", req.InfoHash)
}

func (h *Handlers) handleTorrentResume(data []byte) {
	var req infoHashRequest
	if err := json.Unmarshal(data, &req); err != nil || req.InfoHash == "" {
		fmt.Printf("handlers: torrent resume: bad request: %v\n", err)
		return
	}
	h.engine.ResumeTorrent(req.InfoHash)
	h.server.SendToAll(DestAnnounce, StompMessage{Type: "TORRENT_RESUMED", Payload: map[string]interface{}{"infoHash": req.InfoHash}})
	fmt.Printf("handlers: torrent resumed: %s\n", req.InfoHash)
}

func (h *Handlers) handleTrackerPause(data []byte) {
	var req trackerDomainRequest
	if err := json.Unmarshal(data, &req); err != nil || req.Tracker == "" {
		fmt.Printf("handlers: tracker pause: bad request: %v\n", err)
		return
	}
	h.engine.PauseTracker(req.Tracker)
	for hash, paused := range h.engine.GetPausedTorrents() {
		if paused {
			h.server.SendToAll(DestAnnounce, StompMessage{Type: "TORRENT_PAUSED", Payload: map[string]interface{}{"infoHash": hash}})
		}
	}
	h.BroadcastTrackerStats(h.engine.GetTrackerStats())
	fmt.Printf("handlers: tracker paused: %s\n", req.Tracker)
}

func (h *Handlers) handleTrackerResume(data []byte) {
	var req trackerDomainRequest
	if err := json.Unmarshal(data, &req); err != nil || req.Tracker == "" {
		fmt.Printf("handlers: tracker resume: bad request: %v\n", err)
		return
	}
	h.engine.ResumeTracker(req.Tracker)
	for _, t := range h.engine.GetTorrents() {
		if t.UsesTracker(req.Tracker) {
			h.server.SendToAll(DestAnnounce, StompMessage{Type: "TORRENT_RESUMED", Payload: map[string]interface{}{"infoHash": t.InfoHashHex}})
		}
	}
	h.BroadcastTrackerStats(h.engine.GetTrackerStats())
	fmt.Printf("handlers: tracker resumed: %s\n", req.Tracker)
}

// Broadcast helpers — called by the engine to push events to all clients.

// BroadcastTorrentAdded notifies all clients that a torrent was added.
func (h *Handlers) BroadcastTorrentAdded(t *torrent.Torrent) {
	h.server.SendToAll(DestTorrents, StompMessage{
		Type:    MsgTorrentFileAdded,
		Payload: torrentPayload(t),
	})
}

// BroadcastTorrentDeleted notifies all clients that a torrent was removed.
func (h *Handlers) BroadcastTorrentDeleted(t *torrent.Torrent) {
	h.server.SendToAll(DestTorrents, StompMessage{
		Type:    MsgTorrentFileDeleted,
		Payload: torrentPayload(t),
	})
}

// BroadcastAnnounceSuccess notifies all clients of a successful announce.
func (h *Handlers) BroadcastAnnounceSuccess(infoHashHex string, t *torrent.Torrent, seeders, leechers, interval int) {
	h.server.SendToAll(DestAnnounce, StompMessage{
		Type: MsgSuccessfullyAnnounce,
		Payload: map[string]interface{}{
			"infoHash":          infoHashHex,
			"torrentName":       t.Name,
			"torrentSize":       t.Size,
			"lastKnownSeeders":  seeders,
			"lastKnownLeechers": leechers,
			"lastKnownInterval": interval,
			"lastAnnouncedAt":   time.Now().Format(time.RFC3339),
			"requestEvent":      "STARTED",
		},
	})
}

// BroadcastTooManyFails notifies all clients that a torrent was removed due to
// too many consecutive announce failures.
func (h *Handlers) BroadcastTooManyFails(infoHashHex string) {
	h.server.SendToAll(DestAnnounce, StompMessage{
		Type:    MsgTooManyAnnouncesFailed,
		Payload: map[string]interface{}{"infoHash": infoHashHex},
	})
}

// BroadcastAnnounceFailed notifies all clients of a failed announce.
func (h *Handlers) BroadcastAnnounceFailed(infoHashHex string, errMsg string) {
	h.server.SendToAll(DestAnnounce, StompMessage{
		Type: MsgFailedToAnnounce,
		Payload: map[string]interface{}{
			"infoHash":   infoHashHex,
			"errMessage": errMsg,
		},
	})
}

// BroadcastSeedingSpeed notifies all clients of the current seeding speed.
func (h *Handlers) BroadcastSeedingSpeed(speeds map[string]int64, totalUploaded int64, uploaded map[string]int64) {
	h.server.SendToAll(DestSpeed, seedingSpeedMessage(speeds, totalUploaded, uploaded))
}

func seedingSpeedMessage(speeds map[string]int64, totalUploaded int64, uploaded map[string]int64) StompMessage {
	type speedEntry struct {
		InfoHash       string `json:"infoHash"`
		BytesPerSecond int64  `json:"bytesPerSecond"`
		Uploaded       int64  `json:"uploaded"`
	}
	entries := make([]speedEntry, 0, len(speeds))
	for hash, bps := range speeds {
		entries = append(entries, speedEntry{InfoHash: hash, BytesPerSecond: bps, Uploaded: uploaded[hash]})
	}
	return StompMessage{
		Type: MsgSeedingSpeedHasChanged,
		Payload: map[string]interface{}{
			"speeds":        entries,
			"totalUploaded": totalUploaded,
		},
	}
}

// BroadcastTrackerStats sends the current local tracker summary to subscribers.
func (h *Handlers) BroadcastTrackerStats(stats []TrackerStats) {
	h.server.SendToAll(DestSpeed, trackerStatsMessage(stats))
}

func trackerStatsMessage(stats []TrackerStats) StompMessage {
	if stats == nil {
		stats = []TrackerStats{}
	}
	return StompMessage{
		Type:    MsgTrackerStats,
		Payload: map[string]interface{}{"trackers": stats},
	}
}

// BroadcastTorrentPaused notifies dashboards when ratio enforcement pauses a torrent.
func (h *Handlers) BroadcastTorrentPaused(infoHashHex string) {
	h.server.SendToAll(DestAnnounce, StompMessage{Type: "TORRENT_PAUSED", Payload: map[string]interface{}{"infoHash": infoHashHex}})
}

func (h *Handlers) BroadcastTorrentSlotActivated(t *torrent.Torrent) {
	h.server.SendToAll(DestAnnounce, StompMessage{Type: "TORRENT_SLOT_ACTIVATED", Payload: torrentPayload(t)})
}

func (h *Handlers) BroadcastTorrentSlotDeactivated(infoHashHex string) {
	h.server.SendToAll(DestAnnounce, StompMessage{Type: "TORRENT_SLOT_DEACTIVATED", Payload: map[string]interface{}{"infoHash": infoHashHex}})
}

func configSnapshot(cfg *config.Config) map[string]interface{} {
	return map[string]interface{}{"config": dashboardConfig(cfg), "revision": cfg.Revision}
}

func dashboardConfig(cfg *config.Config) *config.Config {
	if cfg == nil {
		return nil
	}
	copy := *cfg
	copy.DHTBootstrapNodes = append([]string(nil), cfg.DHTBootstrapNodes...)
	copy.ProxyURL = ""
	return &copy
}

// torrentPayload converts a Torrent to a map suitable for JSON serialization.
func torrentPayload(t *torrent.Torrent) map[string]interface{} {
	return map[string]interface{}{
		"infoHash":   t.InfoHashHex,
		"name":       t.Name,
		"size":       t.Size,
		"pieceCount": t.PieceCount,
	}
}
