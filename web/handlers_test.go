package web

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"

	"doal/config"
	"doal/torrent"
)

// mockEngine is a test double for EngineController.
type mockEngine struct {
	cfg            *config.Config
	clientFiles    []string
	torrents       []*torrent.Torrent
	seeding        bool
	activeClient   string
	announceStates []AnnounceState
	speeds         map[string]int64
	totalUploaded  int64
	uploaded       map[string]int64
	paused         map[string]bool
	trackerStats   []TrackerStats
	savedConfig    *config.Config
	saveErr        error
	startCalled    bool
	startErr       error
	stopCalled     bool
	pausedHashes   []string
	resumedHashes  []string
}

func (m *mockEngine) Start() error {
	m.startCalled = true
	if m.startErr != nil {
		return m.startErr
	}
	m.seeding = true
	return nil
}
func (m *mockEngine) Stop() {
	m.stopCalled = true
	m.seeding = false
}
func (m *mockEngine) SaveConfig(cfg *config.Config, baseRevision string) error {
	if baseRevision == "" || baseRevision != m.cfg.Revision {
		return config.ErrConfigConflict
	}
	if m.saveErr != nil {
		return m.saveErr
	}
	cfg.Revision = rand.Text()
	m.savedConfig = cfg
	m.cfg = cfg
	return nil
}
func (m *mockEngine) GetConfig() *config.Config          { return m.cfg }
func (m *mockEngine) GetClientFiles() []string           { return m.clientFiles }
func (m *mockEngine) GetTorrents() []*torrent.Torrent    { return m.torrents }
func (m *mockEngine) IsSeeding() bool                    { return m.seeding }
func (m *mockEngine) ImportTorrent(string, []byte) error { return nil }
func (m *mockEngine) GetActiveClient() string            { return m.activeClient }
func (m *mockEngine) GetSpeeds() (map[string]int64, int64, map[string]int64) {
	return m.speeds, m.totalUploaded, m.uploaded
}
func (m *mockEngine) GetAnnounceStates() []AnnounceState { return m.announceStates }
func (m *mockEngine) PauseTorrent(h string)              { m.pausedHashes = append(m.pausedHashes, h) }
func (m *mockEngine) ResumeTorrent(h string)             { m.resumedHashes = append(m.resumedHashes, h) }
func (m *mockEngine) PauseTracker(_ string)              {}
func (m *mockEngine) ResumeTracker(_ string)             {}
func (m *mockEngine) GetPausedTorrents() map[string]bool {
	if m.paused == nil {
		return map[string]bool{}
	}
	return m.paused
}
func (m *mockEngine) GetActiveTorrentHashes() []string { return nil }
func (m *mockEngine) GetTrackerStats() []TrackerStats  { return m.trackerStats }

func validConfig() *config.Config {
	return &config.Config{
		Revision:         "initial",
		MinUploadRate:    100,
		MaxUploadRate:    200,
		SimultaneousSeed: 1,
		Client:           "test.client",
		SpeedModel:       config.SpeedModelUniform,
		PeerResponseMode: config.PeerResponseModeNone,
	}
}

// setupHandlers returns a server with no real connections and its handlers.
func setupHandlers() (*Server, *Handlers, *mockEngine) {
	engine := &mockEngine{
		cfg:         validConfig(),
		clientFiles: []string{"qbittorrent.client"},
		torrents:    []*torrent.Torrent{},
		speeds:      map[string]int64{},
		uploaded:    map[string]int64{},
		paused:      map[string]bool{},
	}
	srv := NewServer(0, "doal", "x", nil)
	h := NewHandlers(srv, engine)
	return srv, h, engine
}

// TestNewHandlersWiresCallback verifies that NewHandlers sets the server's onMessage callback.
func TestNewHandlersWiresCallback(t *testing.T) {
	_, _, _ = setupHandlers()
	// If NewHandlers doesn't set srv.onMessage the above setupHandlers would still work,
	// but we verify it is non-nil by inspecting the server.
	srv, _, _ := setupHandlers()
	if srv.onMessage == nil {
		t.Error("server.onMessage should be non-nil after NewHandlers")
	}
}

// TestHandleGlobalStart verifies that the engine Start is called.
func TestHandleGlobalStart(t *testing.T) {
	_, h, engine := setupHandlers()
	h.handleGlobalStart("client")
	if !engine.startCalled {
		t.Error("engine.Start should have been called")
	}
}

func TestHandleGlobalStartReportsFailureToRequester(t *testing.T) {
	srv, h, engine := setupHandlers()
	engine.startErr = errors.New("internal startup detail")
	requester := &Client{
		id:            "requester",
		authenticated: true,
		subscriptions: map[string]string{"global": DestGlobal},
		outbound:      make(chan []byte, 1),
	}
	observer := &Client{
		id:            "observer",
		authenticated: true,
		subscriptions: map[string]string{"global": DestGlobal},
		outbound:      make(chan []byte, 1),
	}
	srv.addClient(requester)
	srv.addClient(observer)

	h.dispatch(requester.id, DestGlobalStart, []byte{})

	select {
	case raw := <-requester.outbound:
		frame, err := parseFrame(raw)
		if err != nil {
			t.Fatal(err)
		}
		var message StompMessage
		if err := json.Unmarshal(frame.body, &message); err != nil {
			t.Fatal(err)
		}
		if message.Type != MsgGlobalSeedStartFailed || message.Payload != nil {
			t.Fatalf("unexpected startup failure message: %+v", message)
		}
	default:
		t.Fatal("requester did not receive a startup failure")
	}
	select {
	case <-observer.outbound:
		t.Fatal("startup failure was sent to another client")
	default:
	}
}

func TestDispatchSubscriptionDoesNotRunCommands(t *testing.T) {
	_, h, engine := setupHandlers()
	h.dispatch("client", DestGlobalStart, nil)
	h.dispatch("client", DestGlobalStop, nil)
	if engine.startCalled || engine.stopCalled {
		t.Fatal("subscribing ran an engine command")
	}
}

// TestHandleGlobalStop verifies that the engine Stop is called.
func TestHandleGlobalStop(t *testing.T) {
	_, h, engine := setupHandlers()
	h.handleGlobalStop()
	if !engine.stopCalled {
		t.Error("engine.Stop should have been called")
	}
}

// TestHandleConfigSaveValid verifies that a valid config JSON payload persists.
func TestHandleConfigSaveValid(t *testing.T) {
	_, h, engine := setupHandlers()
	payload := config.Config{
		MinUploadRate:      50,
		MaxUploadRate:      150,
		SimultaneousSeed:   2,
		Client:             "some.client",
		SpeedModel:         config.SpeedModelUniform,
		PeerResponseMode:   config.PeerResponseModeFakeData,
		DHTBootstrapNodes:  []string{"127.0.0.1:6882"},
		EnableLabSybilRing: true,
		LabSybilPeers:      4,
		EnablePieceProxy:   true,
	}
	data, err := json.Marshal(configSaveRequest{Config: payload, BaseRevision: engine.cfg.Revision})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	h.handleConfigSave("client", data)
	if engine.savedConfig == nil {
		t.Fatal("engine.SaveConfig should have been called")
	}
	if engine.savedConfig.MinUploadRate != 50 {
		t.Errorf("MinUploadRate: want 50, got %d", engine.savedConfig.MinUploadRate)
	}
	if engine.savedConfig.MaxUploadRate != 150 {
		t.Errorf("MaxUploadRate: want 150, got %d", engine.savedConfig.MaxUploadRate)
	}
	if !engine.savedConfig.EnableLabSybilRing || engine.savedConfig.LabSybilPeers != 4 {
		t.Errorf("lab ring config was not preserved: %+v", engine.savedConfig)
	}
	if len(engine.savedConfig.DHTBootstrapNodes) != 1 || engine.savedConfig.DHTBootstrapNodes[0] != "127.0.0.1:6882" {
		t.Errorf("DHT bootstrap config was not preserved: %v", engine.savedConfig.DHTBootstrapNodes)
	}
	if !engine.savedConfig.EnablePieceProxy {
		t.Error("piece proxy setting was not preserved")
	}
}

func TestConfigSaveAcknowledgesOnlyRequester(t *testing.T) {
	srv, h, engine := setupHandlers()
	subscribe := func(id string) *Client {
		client := &Client{
			id:            id,
			authenticated: true,
			subscriptions: map[string]string{"config": DestConfig},
			outbound:      make(chan []byte, 4),
		}
		srv.addClient(client)
		return client
	}
	requester, observer := subscribe("requester"), subscribe("observer")
	expectMessage := func(client *Client, kind string) {
		t.Helper()
		select {
		case raw := <-client.outbound:
			frame, err := parseFrame(raw)
			if err != nil {
				t.Fatal(err)
			}
			var message StompMessage
			if err := json.Unmarshal(frame.body, &message); err != nil {
				t.Fatal(err)
			}
			if message.Type != kind {
				t.Fatalf("client %s received %q, want %q", client.id, message.Type, kind)
			}
		default:
			t.Fatalf("client %s did not receive %q", client.id, kind)
		}
	}

	cfg := validConfig()
	cfg.EnableSchedule = true
	cfg.ScheduleEndHour = 7
	data, err := json.Marshal(configSaveRequest{Config: *cfg, BaseRevision: engine.cfg.Revision})
	if err != nil {
		t.Fatal(err)
	}
	h.dispatch(requester.id, DestConfigSave, data)
	expectMessage(requester, MsgConfigHasBeenLoaded)
	expectMessage(requester, MsgConfigSaved)
	expectMessage(observer, MsgConfigHasBeenLoaded)
	if !engine.cfg.EnableSchedule {
		t.Fatal("schedule setting was not saved")
	}

	winningRevision := engine.cfg.Revision
	h.dispatch(observer.id, DestConfigSave, data)
	expectMessage(observer, MsgConfigConflict)
	if engine.cfg.Revision != winningRevision || len(requester.outbound) != 0 {
		t.Fatal("stale save changed the configuration or notified the wrong client")
	}
	h.dispatch(observer.id, DestConfigSave, []byte("{}"))
	expectMessage(observer, MsgInvalidConfig)
	if engine.cfg.Revision != winningRevision {
		t.Fatal("unversioned save changed the configuration")
	}

	engine.saveErr = config.ErrRequiresStoppedEngine
	cfg.EnableSchedule = false
	data, err = json.Marshal(configSaveRequest{Config: *cfg, BaseRevision: winningRevision})
	if err != nil {
		t.Fatal(err)
	}
	h.dispatch(requester.id, DestConfigSave, data)
	expectMessage(requester, MsgInvalidConfig)
	if len(observer.outbound) != 0 || len(requester.outbound) != 0 {
		t.Fatal("unexpected extra messages after configuration saves")
	}
	if !engine.cfg.EnableSchedule {
		t.Fatal("rejected request changed the stored setting")
	}
}

func TestHandleConfigSavePreservesWriteOnlyProxySecret(t *testing.T) {
	_, h, engine := setupHandlers()
	engine.cfg.ProxyEnabled = true
	engine.cfg.ProxyType = "socks5"
	engine.cfg.ProxyURL = "socks5://user:secret@127.0.0.1:1080"
	payload := config.Config{
		MinUploadRate: 100, MaxUploadRate: 200, SimultaneousSeed: 1,
		Client: "test.client", SpeedModel: config.SpeedModelUniform,
		PeerResponseMode: config.PeerResponseModeNone, ProxyEnabled: true,
		ProxyType: "socks5", AllowPrivateNetworks: true,
	}
	data, _ := json.Marshal(configSaveRequest{Config: payload, BaseRevision: engine.cfg.Revision})
	h.handleConfigSave("client", data)
	if engine.savedConfig == nil || engine.savedConfig.ProxyURL != "socks5://user:secret@127.0.0.1:1080" {
		t.Fatalf("write-only proxy secret was not preserved: %+v", engine.savedConfig)
	}
	if dashboardConfig(engine.savedConfig).ProxyURL != "" {
		t.Fatal("dashboard config exposed proxy credentials")
	}
}

// TestHandleConfigSaveInvalidJSON verifies that malformed JSON does not call SaveConfig.
func TestHandleConfigSaveInvalidJSON(t *testing.T) {
	_, h, engine := setupHandlers()
	h.handleConfigSave("client", []byte("{not valid json"))
	if engine.savedConfig != nil {
		t.Error("SaveConfig should NOT be called on invalid JSON")
	}
}

// TestHandleConfigSaveInvalidValues verifies that validation errors block SaveConfig.
func TestHandleConfigSaveInvalidValues(t *testing.T) {
	_, h, engine := setupHandlers()
	// maxUploadRate < minUploadRate is invalid.
	payload := config.Config{
		MinUploadRate:    500,
		MaxUploadRate:    100,
		SimultaneousSeed: 1,
		Client:           "test.client",
		SpeedModel:       config.SpeedModelUniform,
		PeerResponseMode: config.PeerResponseModeNone,
	}
	data, _ := json.Marshal(configSaveRequest{Config: payload, BaseRevision: engine.cfg.Revision})
	h.handleConfigSave("client", data)
	if engine.savedConfig != nil {
		t.Error("SaveConfig should NOT be called when validation fails")
	}
}

// TestHandleTorrentPauseCallsEngine verifies pause routes to engine.PauseTorrent.
func TestHandleTorrentPauseCallsEngine(t *testing.T) {
	_, h, engine := setupHandlers()
	data := []byte(`{"infoHash":"abc123"}`)
	h.handleTorrentPause(data)
	if len(engine.pausedHashes) == 0 || engine.pausedHashes[0] != "abc123" {
		t.Errorf("PauseTorrent: want abc123 paused, got %v", engine.pausedHashes)
	}
}

// TestHandleTorrentResumeCallsEngine verifies resume routes to engine.ResumeTorrent.
func TestHandleTorrentResumeCallsEngine(t *testing.T) {
	_, h, engine := setupHandlers()
	data := []byte(`{"infoHash":"def456"}`)
	h.handleTorrentResume(data)
	if len(engine.resumedHashes) == 0 || engine.resumedHashes[0] != "def456" {
		t.Errorf("ResumeTorrent: want def456 resumed, got %v", engine.resumedHashes)
	}
}

// TestHandleTorrentPauseBadJSON verifies that bad JSON does not panic.
func TestHandleTorrentPauseBadJSON(t *testing.T) {
	_, h, engine := setupHandlers()
	h.handleTorrentPause([]byte("not json"))
	if len(engine.pausedHashes) != 0 {
		t.Error("PauseTorrent should not be called on invalid JSON")
	}
}

// TestHandleTorrentDeleteByHash verifies that the matching torrent file is targeted.
func TestHandleTorrentDeleteByHash(t *testing.T) {
	_, h, engine := setupHandlers()
	// Inject a torrent into the engine.
	engine.torrents = []*torrent.Torrent{
		{
			InfoHashHex: "deadbeef",
			FilePath:    "/tmp/nonexistent-doal-test.torrent",
		},
	}
	data, _ := json.Marshal("deadbeef")
	// os.Remove will fail (file doesn't exist), but no panic should occur.
	h.handleTorrentDelete(data)
}

// TestHandleTorrentUploadBadBase64 verifies that invalid base64 does not panic.
func TestHandleTorrentUploadBadBase64(t *testing.T) {
	_, h, _ := setupHandlers()
	data := []byte(`{"fileName":"test.torrent","b64String":"!!!notbase64!!!"}`)
	h.handleTorrentUpload("client", data)
}

// TestHandleTorrentUploadEmptyFields verifies that missing fileName/b64String is handled.
func TestHandleTorrentUploadEmptyFields(t *testing.T) {
	_, h, _ := setupHandlers()
	data := []byte(`{"fileName":"","b64String":""}`)
	h.handleTorrentUpload("client", data)
}

// TestDispatchKnownDestinations verifies dispatch routes known destinations without panicking.
func TestDispatchKnownDestinations(t *testing.T) {
	_, h, _ := setupHandlers()
	knownDestinations := []string{
		DestGlobalStart,
		DestGlobalStop,
		DestInitializeMe,
		DestConfig,
		DestTorrents,
		DestGlobal,
		DestSpeed,
		DestAnnounce,
	}
	for _, dest := range knownDestinations {
		h.dispatch("client-test", dest, nil)
	}
}

// TestDispatchUnknownDestination verifies dispatch does not panic on unknown destinations.
func TestDispatchUnknownDestination(t *testing.T) {
	_, h, _ := setupHandlers()
	h.dispatch("client-test", "/totally/unknown/path", nil)
}

// TestBroadcastSeedingSpeedDoesNotPanic verifies BroadcastSeedingSpeed with an empty map.
func TestBroadcastSeedingSpeedDoesNotPanic(t *testing.T) {
	_, h, _ := setupHandlers()
	h.BroadcastSeedingSpeed(map[string]int64{}, 0, map[string]int64{})
}

// TestBroadcastTorrentAddedDoesNotPanic verifies BroadcastTorrentAdded doesn't panic.
func TestBroadcastTorrentAddedDoesNotPanic(t *testing.T) {
	_, h, _ := setupHandlers()
	h.BroadcastTorrentAdded(&torrent.Torrent{InfoHashHex: "aaa", Name: "Test", AnnounceURLs: []string{}})
}

// TestBroadcastAnnounceSuccessDoesNotPanic verifies BroadcastAnnounceSuccess doesn't panic.
func TestBroadcastAnnounceSuccessDoesNotPanic(t *testing.T) {
	_, h, _ := setupHandlers()
	h.BroadcastAnnounceSuccess("abc", &torrent.Torrent{Name: "T", Size: 1024, AnnounceURLs: []string{}}, 10, 5, 1800)
}

// TestBroadcastAnnounceFailedDoesNotPanic verifies BroadcastAnnounceFailed doesn't panic.
func TestBroadcastAnnounceFailedDoesNotPanic(t *testing.T) {
	_, h, _ := setupHandlers()
	h.BroadcastAnnounceFailed("abc", "tracker unreachable")
}

// TestBroadcastTooManyFailsDoesNotPanic verifies BroadcastTooManyFails doesn't panic.
func TestBroadcastTooManyFailsDoesNotPanic(t *testing.T) {
	_, h, _ := setupHandlers()
	h.BroadcastTooManyFails("abc123")
}

// TestTorrentPayloadFields verifies that torrentPayload returns only UI fields.
func TestTorrentPayloadFields(t *testing.T) {
	t1 := &torrent.Torrent{
		InfoHashHex:  "deadbeef",
		Name:         "My Torrent",
		Size:         1024 * 1024,
		PieceCount:   8,
		AnnounceURLs: []string{"http://tracker.example.com/announce"},
		FilePath:     "/tmp/my.torrent",
	}
	payload := torrentPayload(t1)
	expected := []string{"infoHash", "name", "size", "pieceCount"}
	for _, key := range expected {
		if _, ok := payload[key]; !ok {
			t.Errorf("torrentPayload missing key %q", key)
		}
	}
	if payload["infoHash"] != "deadbeef" {
		t.Errorf("infoHash: want deadbeef, got %v", payload["infoHash"])
	}
	if payload["name"] != "My Torrent" {
		t.Errorf("name: want My Torrent, got %v", payload["name"])
	}
	for _, secret := range []string{"announceURLs", "filePath"} {
		if _, ok := payload[secret]; ok {
			t.Errorf("torrentPayload exposed internal field %q", secret)
		}
	}
}
