package config

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"p2pstream/internal/tunnel"
)

func TestLoadDerivesDatabaseURLFromConfigDir(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	configDir := filepath.Join(workDir, "custom-data")
	t.Setenv("CONFIG_DIR", configDir)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	wantDBPath := filepath.Join(configDir, databaseFileName)
	assertSQLiteURL(t, cfg.DatabaseURL, wantDBPath)
	if cfg.ConfigDir != filepath.Clean(configDir) {
		t.Fatalf("ConfigDir = %q, want %q", cfg.ConfigDir, filepath.Clean(configDir))
	}
	if cfg.CertsDir != filepath.Join(filepath.Clean(configDir), certsDirName) {
		t.Fatalf("CertsDir = %q, want %q", cfg.CertsDir, filepath.Join(filepath.Clean(configDir), certsDirName))
	}
	assertMode(t, cfg.ConfigDir, 0700)
	assertMode(t, cfg.CertsDir, 0700)
}

func TestLoadRespectsExplicitDatabaseURL(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	configDir := filepath.Join(workDir, "data")
	explicitDatabaseURL := "file:p2pstream.db?mode=rwc"
	t.Setenv("CONFIG_DIR", configDir)
	t.Setenv("DATABASE_URL", explicitDatabaseURL)
	if err := os.WriteFile(databaseFileName, []byte("legacy-db"), 0600); err != nil {
		t.Fatalf("failed to write legacy file: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.DatabaseURL != explicitDatabaseURL {
		t.Fatalf("DatabaseURL = %q, want %q", cfg.DatabaseURL, explicitDatabaseURL)
	}
	assertMode(t, cfg.ConfigDir, 0700)
	assertMode(t, cfg.CertsDir, 0700)
}

func TestLoadWorksWithDockerStyleConfigDir(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	configDir := filepath.Join(workDir, "data")
	t.Setenv("CONFIG_DIR", configDir)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	assertSQLiteURL(t, cfg.DatabaseURL, filepath.Join(configDir, databaseFileName))
	if _, err := os.Stat(filepath.Join(configDir, certsDirName)); err != nil {
		t.Fatalf("expected Docker-style certs directory to exist: %v", err)
	}
	if cfg.PublicCacheDir != filepath.Join(configDir, "cache", "public") {
		t.Fatalf("PublicCacheDir = %q, want default under CONFIG_DIR", cfg.PublicCacheDir)
	}
}

func TestLoadRespectsExplicitPublicCacheDir(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	configDir := filepath.Join(workDir, "data")
	cacheDir := filepath.Join(workDir, "public-cache")
	t.Setenv("CONFIG_DIR", configDir)
	t.Setenv("PUBLIC_CACHE_DIR", cacheDir)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.PublicCacheDir != filepath.Clean(cacheDir) {
		t.Fatalf("PublicCacheDir = %q, want %q", cfg.PublicCacheDir, filepath.Clean(cacheDir))
	}
}

func TestLoadSupportsDisablingManagementUI(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
	t.Setenv("MANAGEMENT_UI_DISABLED", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.ManagementUIDisabled {
		t.Fatal("expected ManagementUIDisabled to be true")
	}
}

func TestLoadAgentUpdateCatalogDefaultsToEnabledAndPinnedRepository(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	configDir := filepath.Join(workDir, "data")
	t.Setenv("CONFIG_DIR", configDir)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !cfg.AgentUpdatesEnabled {
		t.Fatal("AgentUpdatesEnabled = false, want enabled by default")
	}
	if cfg.AgentUpdateRepository != "Kirari04/p2pstream" {
		t.Fatalf("AgentUpdateRepository = %q", cfg.AgentUpdateRepository)
	}
	if cfg.AgentUpdateChannel != "stable" {
		t.Fatalf("AgentUpdateChannel = %q, want stable development fallback", cfg.AgentUpdateChannel)
	}
	if cfg.AgentUpdateCatalogStateFile != filepath.Join(configDir, "agent-update-catalog-state.json") {
		t.Fatalf("AgentUpdateCatalogStateFile = %q", cfg.AgentUpdateCatalogStateFile)
	}
	if cfg.AgentUpdateAuthorityKeyFile != filepath.Join(configDir, "agent-update-management-authority.json") {
		t.Fatalf("AgentUpdateAuthorityKeyFile = %q", cfg.AgentUpdateAuthorityKeyFile)
	}
}

func TestLoadSupportsDisablingAgentUpdates(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
	t.Setenv("AGENT_UPDATES_ENABLED", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AgentUpdatesEnabled {
		t.Fatal("explicit AGENT_UPDATES_ENABLED=false must disable managed updates")
	}
}

func TestLoadAcceptsExplicitStagingAgentUpdateChannel(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
	t.Setenv("AGENT_UPDATE_CHANNEL", "staging")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AgentUpdateChannel != "staging" {
		t.Fatalf("AgentUpdateChannel = %q", cfg.AgentUpdateChannel)
	}
	if cfg.AgentUpdateCatalogStateFile != filepath.Join(workDir, "data", "agent-update-catalog-state-staging.json") {
		t.Fatalf("staging state path = %q", cfg.AgentUpdateCatalogStateFile)
	}
	t.Setenv("AGENT_UPDATE_CHANNEL", "nightly")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_UPDATE_CHANNEL") {
		t.Fatalf("invalid channel error = %v", err)
	}
}

func TestReleaseBuildRejectsCrossChannelCatalog(t *testing.T) {
	if channel, err := resolveAgentUpdateChannel("", "staging"); err != nil || channel != "staging" {
		t.Fatalf("compiled staging default = %q, %v", channel, err)
	}
	if _, err := resolveAgentUpdateChannel("stable", "staging"); err == nil || !strings.Contains(err.Error(), "compiled release channel") {
		t.Fatalf("cross-channel error = %v", err)
	}
}

func TestLoadAgentUpdateCatalogRejectsUnsafeRepository(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
	t.Setenv("AGENT_UPDATES_ENABLED", "true")
	t.Setenv("AGENT_UPDATE_REPOSITORY", "attacker.invalid/repo;curl")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_UPDATE_REPOSITORY") {
		t.Fatalf("unsafe repository error = %v", err)
	}
}

func TestLoadAutomaticFairnessDefaultsRespectExplicitGlobalLimits(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
	t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS", "100")
	t.Setenv("PUBLIC_MAX_CONCURRENT_CONNECTIONS", "80")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.PublicMaxConcurrentPerClient != 0 {
		t.Fatalf("automatic per-client limit = %d, want automatic per-client capacity", cfg.PublicMaxConcurrentPerClient)
	}
	if cfg.PublicMaxConnectionsPerPeer != 0 {
		t.Fatalf("automatic per-peer limit = %d, want automatic per-peer capacity", cfg.PublicMaxConnectionsPerPeer)
	}
}

func TestLoadRejectsExplicitFairnessLimitsAboveGlobalLimits(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
	t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS", "100")
	t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS_PER_CLIENT", "101")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_MAX_CONCURRENT_REQUESTS_PER_CLIENT") {
		t.Fatalf("explicit per-client limit error = %v", err)
	}

	t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS_PER_CLIENT", "100")
	t.Setenv("PUBLIC_MAX_CONCURRENT_CONNECTIONS", "80")
	t.Setenv("PUBLIC_MAX_CONNECTIONS_PER_PEER", "81")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_MAX_CONNECTIONS_PER_PEER") {
		t.Fatalf("explicit per-peer limit error = %v", err)
	}
}

func TestLoadManagementBindAndSecurityDefaults(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.ManagementBindAddress != "0.0.0.0" {
		t.Fatalf("ManagementBindAddress = %q, want all-interface default", cfg.ManagementBindAddress)
	}
	if cfg.ObservabilityMaxRows != 1_000_000 {
		t.Fatalf("ObservabilityMaxRows = %d, want 1000000", cfg.ObservabilityMaxRows)
	}
	if cfg.ObservabilityRequestEvents != ObservabilityRequestEventsProblems {
		t.Fatalf("ObservabilityRequestEvents = %q, want problems", cfg.ObservabilityRequestEvents)
	}
	if cfg.LoginThrottleMaxKeys != 50_000 {
		t.Fatalf("LoginThrottleMaxKeys = %d, want 50000", cfg.LoginThrottleMaxKeys)
	}
	if cfg.TunnelMaxStreamWindowBytes != tunnel.DefaultMaxStreamWindowSizeBytes {
		t.Fatalf("TunnelMaxStreamWindowBytes = %d, want %d", cfg.TunnelMaxStreamWindowBytes, tunnel.DefaultMaxStreamWindowSizeBytes)
	}
	if cfg.PublicMaxHeaderBytes != 64*1024 {
		t.Fatalf("PublicMaxHeaderBytes = %d, want 65536", cfg.PublicMaxHeaderBytes)
	}
	if cfg.PublicMaxRequestBodyBytes != 1<<30 {
		t.Fatalf("PublicMaxRequestBodyBytes = %d, want 1073741824", cfg.PublicMaxRequestBodyBytes)
	}
	if cfg.PublicRequestBodyIdleMillis != 30_000 {
		t.Fatalf("PublicRequestBodyIdleMillis = %d, want 30000", cfg.PublicRequestBodyIdleMillis)
	}
	if cfg.PublicMaxConcurrentRequests != 0 || cfg.PublicMaxConcurrentPerTarget != 0 || cfg.PublicMaxConnectionsPerTarget != 0 {
		t.Fatalf("public capacity defaults = %d/%d/%d, want automatic 0/0/0", cfg.PublicMaxConcurrentRequests, cfg.PublicMaxConcurrentPerTarget, cfg.PublicMaxConnectionsPerTarget)
	}
	if cfg.PublicMaxConcurrentPerClient != 0 {
		t.Fatalf("PublicMaxConcurrentPerClient = %d, want 0", cfg.PublicMaxConcurrentPerClient)
	}
	if cfg.PublicMaxConcurrentConnections != 0 || cfg.PublicMaxConnectionsPerPeer != 0 {
		t.Fatalf("public connection guards = %d/%d, want resource-governed global and per-peer capacity", cfg.PublicMaxConcurrentConnections, cfg.PublicMaxConnectionsPerPeer)
	}
	if !cfg.PublicMaxConcurrentPerTargetAuto {
		t.Fatal("PublicMaxConcurrentPerTargetAuto = false, want automatic default")
	}
	if !cfg.ServerTunnelCapacityAuto || cfg.ServerTunnelMaxConcurrentStreams != tunnel.MaxServerConcurrentStreamsLimit {
		t.Fatalf("server adaptive capacity = automatic %t guard %d", cfg.ServerTunnelCapacityAuto, cfg.ServerTunnelMaxConcurrentStreams)
	}
	if cfg.ServerTunnelMemorySoftPercent != 80 || cfg.ServerTunnelMemoryHardPercent != 90 || cfg.ServerTunnelMemoryRecoveryPercent != 75 || cfg.ServerTunnelMemorySampleMillis != 100 || cfg.ServerTunnelEstimatedStreamBytes != 0 {
		t.Fatalf("server adaptive memory defaults = soft %d hard %d recovery %d sample %d estimate %d", cfg.ServerTunnelMemorySoftPercent, cfg.ServerTunnelMemoryHardPercent, cfg.ServerTunnelMemoryRecoveryPercent, cfg.ServerTunnelMemorySampleMillis, cfg.ServerTunnelEstimatedStreamBytes)
	}
}

func TestLoadRespectsExplicitManagementBindAddress(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
	t.Setenv("MANAGEMENT_BIND_ADDRESS", "127.0.0.1")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.ManagementBindAddress != "127.0.0.1" {
		t.Fatalf("ManagementBindAddress = %q, want 127.0.0.1", cfg.ManagementBindAddress)
	}
}

func TestLoadValidatesSecurityLimitBounds(t *testing.T) {
	t.Run("weak bootstrap agent token rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("BOOTSTRAP_AGENT_TOKEN", "short")
		t.Setenv("BOOTSTRAP_AGENT_ID", "bootstrap")
		t.Setenv("BOOTSTRAP_AGENT_NAME", "Bootstrap")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "at least 32 characters") {
			t.Fatalf("Load() error = %v, want configured-secret rejection", err)
		}
	})

	t.Run("unsafe management trusted proxy rejected", func(t *testing.T) {
		for _, cidr := range []string{"0.0.0.0/0", "::/0", "::ffff:0:0/96"} {
			t.Run(cidr, func(t *testing.T) {
				workDir := isolatedConfigTestDir(t)
				t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
				t.Setenv("MANAGEMENT_TRUSTED_PROXY_CIDRS", cidr)
				if _, err := Load(); err == nil || !strings.Contains(err.Error(), "entire address family") {
					t.Fatalf("Load() error = %v, want unsafe trusted-proxy rejection", err)
				}
			})
		}
	})

	t.Run("invalid public capacity relationship rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS", "8")
		t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS_PER_TARGET", "9")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PER_TARGET") {
			t.Fatalf("Load() error = %v, want per-target capacity rejection", err)
		}
	})

	t.Run("automatic per-target capacity follows the configured global ceiling", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS", "4096")
		t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS_PER_TARGET", "0")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.PublicMaxConcurrentPerTarget != 4096 || !cfg.PublicMaxConcurrentPerTargetAuto {
			t.Fatalf("per-target capacity = %d automatic=%t, want 4096/true", cfg.PublicMaxConcurrentPerTarget, cfg.PublicMaxConcurrentPerTargetAuto)
		}
	})

	t.Run("explicit per-target capacity remains fixed", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS", "4096")
		t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS_PER_TARGET", "512")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.PublicMaxConcurrentPerTarget != 512 || cfg.PublicMaxConcurrentPerTargetAuto {
			t.Fatalf("per-target capacity = %d automatic=%t, want 512/false", cfg.PublicMaxConcurrentPerTarget, cfg.PublicMaxConcurrentPerTargetAuto)
		}
	})

	t.Run("negative per-target capacity rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("PUBLIC_MAX_CONCURRENT_REQUESTS_PER_TARGET", "-1")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PER_TARGET") {
			t.Fatalf("Load() error = %v, want negative per-target capacity rejection", err)
		}
	})

	t.Run("adaptive stream charge below Yamux initial credit rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("SERVER_TUNNEL_ESTIMATED_STREAM_BYTES", "1048575")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "1048576") {
			t.Fatalf("Load() error = %v, want minimum adaptive stream charge rejection", err)
		}
	})

	t.Run("observability max rows may be disabled explicitly", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("OBSERVABILITY_MAX_ROWS", "0")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.ObservabilityMaxRows != 0 {
			t.Fatalf("ObservabilityMaxRows = %d, want 0", cfg.ObservabilityMaxRows)
		}
	})

	t.Run("negative observability max rows rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("OBSERVABILITY_MAX_ROWS", "-1")

		if _, err := Load(); err == nil {
			t.Fatal("expected negative OBSERVABILITY_MAX_ROWS to fail")
		}
	})

	t.Run("observability request events accepts all and normalizes spelling", func(t *testing.T) {
		for value, want := range map[string]string{
			"all":        ObservabilityRequestEventsAll,
			" ALL ":      ObservabilityRequestEventsAll,
			"Problems":   ObservabilityRequestEventsProblems,
			"":           ObservabilityRequestEventsProblems,
			"  problems": ObservabilityRequestEventsProblems,
		} {
			workDir := isolatedConfigTestDir(t)
			t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
			t.Setenv("OBSERVABILITY_REQUEST_EVENTS", value)

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() with %q error = %v", value, err)
			}
			if cfg.ObservabilityRequestEvents != want {
				t.Fatalf("ObservabilityRequestEvents with %q = %q, want %q", value, cfg.ObservabilityRequestEvents, want)
			}
		}
	})

	t.Run("unknown observability request events rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("OBSERVABILITY_REQUEST_EVENTS", "errors")

		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "OBSERVABILITY_REQUEST_EVENTS") {
			t.Fatalf("Load() error = %v, want OBSERVABILITY_REQUEST_EVENTS rejection", err)
		}
	})

	t.Run("non-positive login throttle max keys rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("LOGIN_THROTTLE_MAX_KEYS", "0")

		if _, err := Load(); err == nil {
			t.Fatal("expected zero LOGIN_THROTTLE_MAX_KEYS to fail")
		}
	})

	t.Run("small tunnel stream window rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("TUNNEL_MAX_STREAM_WINDOW_BYTES", "1")

		if _, err := Load(); err == nil {
			t.Fatal("expected small TUNNEL_MAX_STREAM_WINDOW_BYTES to fail")
		}
	})

	t.Run("large tunnel stream window rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("TUNNEL_MAX_STREAM_WINDOW_BYTES", "1073741825")

		if _, err := Load(); err == nil {
			t.Fatal("expected large TUNNEL_MAX_STREAM_WINDOW_BYTES to fail")
		}
	})

	t.Run("large tunnel window allowed without server agent concurrency setting", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("TUNNEL_MAX_STREAM_WINDOW_BYTES", "67108864")
		t.Setenv("TUNNEL_MAX_CONCURRENT_REQUESTS", "not-a-server-setting")

		if _, err := Load(); err != nil {
			t.Fatalf("explicit aggregate tunnel capacity rejected: %v", err)
		}
	})
}

func TestLoadRejectsLegacyDefaultDatabaseLocation(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	configDir := filepath.Join(workDir, "data")
	t.Setenv("CONFIG_DIR", configDir)

	if err := os.WriteFile(databaseFileName, []byte("legacy-db"), 0600); err != nil {
		t.Fatalf("failed to write legacy file: %v", err)
	}

	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "automatic migration is unsupported") {
		t.Fatalf("Load() error = %v, want unsupported legacy location error", err)
	}
	if _, err := os.Stat(filepath.Join(configDir, databaseFileName)); !os.IsNotExist(err) {
		t.Fatalf("unexpected default database at %s, stat error = %v", filepath.Join(configDir, databaseFileName), err)
	}
}

func TestWritePublicTLSCertificateFilesUsesConfigCertsDir(t *testing.T) {
	workDir := isolatedConfigTestDir(t)
	configDir := filepath.Join(workDir, "data")
	t.Setenv("CONFIG_DIR", configDir)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	certPath, keyPath, err := cfg.WritePublicTLSCertificateFiles(12, 34, []byte("cert-pem"), []byte("key-pem"))
	if err != nil {
		t.Fatalf("WritePublicTLSCertificateFiles() error = %v", err)
	}

	wantCertPath := filepath.Join(configDir, certsDirName, "public-listener-12", "tls-34.crt.pem")
	wantKeyPath := filepath.Join(configDir, certsDirName, "public-listener-12", "tls-34.key.pem")
	if certPath != wantCertPath {
		t.Fatalf("certPath = %q, want %q", certPath, wantCertPath)
	}
	if keyPath != wantKeyPath {
		t.Fatalf("keyPath = %q, want %q", keyPath, wantKeyPath)
	}

	assertFileContents(t, certPath, "cert-pem")
	assertFileContents(t, keyPath, "key-pem")
	assertMode(t, filepath.Dir(certPath), 0700)
	assertMode(t, certPath, 0600)
	assertMode(t, keyPath, 0600)
}

func TestLoadValidatesManagementTLSFiles(t *testing.T) {
	t.Run("default mode is auto", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.ManagementTLSMode != "auto" {
			t.Fatalf("ManagementTLSMode = %q, want auto", cfg.ManagementTLSMode)
		}
	})

	t.Run("cert and key pair accepted", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("MANAGEMENT_TLS_CERT_FILE", filepath.Join(workDir, "management.crt.pem"))
		t.Setenv("MANAGEMENT_TLS_KEY_FILE", filepath.Join(workDir, "management.key.pem"))
		t.Setenv("MANAGEMENT_TLS_CLIENT_CA_FILE", filepath.Join(workDir, "agents-ca.pem"))

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.ManagementTLSCertFile == "" || cfg.ManagementTLSKeyFile == "" || cfg.ManagementTLSClientCAFile == "" {
			t.Fatalf("expected management TLS fields to be populated: %+v", cfg)
		}
	})

	t.Run("partial cert and key rejected", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("MANAGEMENT_TLS_CERT_FILE", filepath.Join(workDir, "management.crt.pem"))

		if _, err := Load(); err == nil {
			t.Fatal("expected partial management TLS config to fail")
		}
	})

	t.Run("client CA is accepted in auto mode", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("MANAGEMENT_TLS_CLIENT_CA_FILE", filepath.Join(workDir, "agents-ca.pem"))

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.ManagementTLSClientCAFile == "" {
			t.Fatal("expected management client CA file to be retained")
		}
	})

	t.Run("provided mode requires cert and key", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("MANAGEMENT_TLS_MODE", "provided")

		if _, err := Load(); err == nil {
			t.Fatal("expected provided mode without cert/key to fail")
		}
	})

	t.Run("off mode requires explicit insecure opt in", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("MANAGEMENT_TLS_MODE", "off")

		if _, err := Load(); err == nil {
			t.Fatal("expected off mode without insecure opt in to fail")
		}
	})

	t.Run("off mode with explicit insecure opt in is accepted", func(t *testing.T) {
		workDir := isolatedConfigTestDir(t)
		t.Setenv("CONFIG_DIR", filepath.Join(workDir, "data"))
		t.Setenv("MANAGEMENT_TLS_MODE", "off")
		t.Setenv("MANAGEMENT_ALLOW_INSECURE_HTTP", "true")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.ManagementTLSMode != "off" || !cfg.ManagementAllowInsecureHTTP {
			t.Fatalf("unexpected insecure management config: %+v", cfg)
		}
	})
}

func TestUpgradePreservesManagementMode(t *testing.T) {
	for _, tc := range []struct{ env, publicURL, want string }{
		{"", "", "development"},
		{"", "http://example.test", "development"},
		{"production", "", "production"},
		{"", "https://example.test", "production"},
	} {
		isolatedConfigTestDir(t)
		unsetEnv(t, "ENV")
		if tc.env != "" {
			t.Setenv("ENV", tc.env)
		}
		t.Setenv("MANAGEMENT_TLS_MODE", "off")
		t.Setenv("MANAGEMENT_ALLOW_INSECURE_HTTP", "true")
		t.Setenv("MANAGEMENT_PUBLIC_URL", tc.publicURL)
		cfg, err := Load()
		if err != nil || cfg.Env != tc.want {
			t.Fatalf("mode %+v: %v, %v", tc, cfg, err)
		}
	}
}

func isolatedConfigTestDir(t *testing.T) string {
	t.Helper()
	workDir := t.TempDir()
	t.Chdir(workDir)
	unsetEnv(t, "DATABASE_URL")
	unsetEnv(t, "CONFIG_DIR")
	unsetEnv(t, "MANAGEMENT_BIND_ADDRESS")
	unsetEnv(t, "MANAGEMENT_TLS_CERT_FILE")
	unsetEnv(t, "MANAGEMENT_TLS_KEY_FILE")
	unsetEnv(t, "MANAGEMENT_TLS_CLIENT_CA_FILE")
	unsetEnv(t, "MANAGEMENT_TLS_MODE")
	unsetEnv(t, "MANAGEMENT_ALLOW_INSECURE_HTTP")
	unsetEnv(t, "MANAGEMENT_PUBLIC_URL")
	unsetEnv(t, "MANAGEMENT_ADVERTISE_HOST")
	unsetEnv(t, "MANAGEMENT_TLS_EXTRA_HOSTS")
	unsetEnv(t, "MANAGEMENT_TRUSTED_PROXY_CIDRS")
	unsetEnv(t, "MANAGEMENT_CLIENT_IP_HEADER")
	unsetEnv(t, "MANAGEMENT_CLIENT_IP_MODE")
	unsetEnv(t, "PUBLIC_MAX_HEADER_BYTES")
	unsetEnv(t, "PUBLIC_MAX_REQUEST_BODY_BYTES")
	unsetEnv(t, "PUBLIC_REQUEST_BODY_IDLE_TIMEOUT_MILLIS")
	unsetEnv(t, "PUBLIC_MAX_CONCURRENT_REQUESTS")
	unsetEnv(t, "PUBLIC_MAX_CONCURRENT_REQUESTS_PER_TARGET")
	unsetEnv(t, "PUBLIC_MAX_CONCURRENT_REQUESTS_PER_CLIENT")
	unsetEnv(t, "PUBLIC_MAX_CONNECTIONS_PER_PEER")
	unsetEnv(t, "PUBLIC_MAX_CONNECTIONS_PER_TARGET")
	unsetEnv(t, "SERVER_TUNNEL_MAX_CONCURRENT_STREAMS")
	unsetEnv(t, "AGENT_UPDATES_ENABLED")
	unsetEnv(t, "AGENT_UPDATE_CHANNEL")
	unsetEnv(t, "SERVER_TUNNEL_MEMORY_SOFT_PERCENT")
	unsetEnv(t, "SERVER_TUNNEL_MEMORY_HARD_PERCENT")
	unsetEnv(t, "SERVER_TUNNEL_MEMORY_RECOVERY_PERCENT")
	unsetEnv(t, "SERVER_TUNNEL_MEMORY_SAMPLE_MILLIS")
	unsetEnv(t, "SERVER_TUNNEL_ESTIMATED_STREAM_BYTES")
	unsetEnv(t, "BOOTSTRAP_AGENT_ID")
	unsetEnv(t, "BOOTSTRAP_AGENT_NAME")
	unsetEnv(t, "BOOTSTRAP_AGENT_TOKEN")
	unsetEnv(t, "OBSERVABILITY_MAX_ROWS")
	unsetEnv(t, "OBSERVABILITY_REQUEST_EVENTS")
	unsetEnv(t, "LOGIN_THROTTLE_MAX_KEYS")
	return workDir
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	oldValue, hadValue := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("failed to unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if hadValue {
			_ = os.Setenv(key, oldValue)
			return
		}
		_ = os.Unsetenv(key)
	})
}

func assertSQLiteURL(t *testing.T, got, wantDBPath string) {
	t.Helper()
	prefix, rawQuery, ok := strings.Cut(got, "?")
	if !ok {
		t.Fatalf("DatabaseURL %q has no query string", got)
	}
	wantPrefix := "file:" + filepath.ToSlash(wantDBPath)
	if prefix != wantPrefix {
		t.Fatalf("DatabaseURL prefix = %q, want %q", prefix, wantPrefix)
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		t.Fatalf("DatabaseURL query %q did not parse: %v", rawQuery, err)
	}
	wantValues := map[string]string{
		"mode":          "rwc",
		"_journal_mode": "WAL",
		"_synchronous":  "NORMAL",
		"_busy_timeout": "10000",
		"_txlock":       "immediate",
		"_fk":           "1",
		"cache":         "private",
	}
	for key, want := range wantValues {
		if got := values.Get(key); got != want {
			t.Fatalf("DatabaseURL query %s = %q, want %q", key, got, want)
		}
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("failed to stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", path, got, want)
	}
}

func assertFileContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", path, string(got), want)
	}
}
