package main

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/app"
	"FlightStrips/internal/config"
	"FlightStrips/internal/envconfig"
	"FlightStrips/internal/navigation"
	"FlightStrips/internal/recordings"
	"FlightStrips/internal/telemetry"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/lmittmann/tint"
)

var addr = flag.String("addr", "", "http service address (overrides SERVER_ADDR env var)")

func main() {
	flag.Parse()

	initializeEnvironment()

	if *addr == "" {
		*addr = getEnv("SERVER_ADDR", "127.0.0.1:8090")
	}

	if err := envconfig.ApplyFileOverrides(
		"DATABASE_CONNECTIONSTRING",
		"CDM_KEY",
		"HOPPIE_LOGON",
		"OTEL_EXPORTER_OTLP_HEADERS",
	); err != nil {
		slog.Error("Failed to load secret configuration", slog.Any("error", err))
		os.Exit(1)
	}

	ctx, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers()

	config.InitRuntimeMode()
	selectedAirports := splitEnvList(os.Getenv("AIRPORT_CONFIG_FILES"))
	if len(selectedAirports) == 0 {
		slog.Error("AIRPORT_CONFIG_FILES must explicitly select combined airport files")
		os.Exit(1)
	}
	recordingReviewers, err := recordings.ParseReviewerCIDs(os.Getenv("RECORDING_REVIEWER_CIDS"))
	if err != nil {
		slog.Error("Invalid recording reviewer configuration", slog.Any("error", err))
		os.Exit(1)
	}
	environment := getEnv("ENVIRONMENT", "development")
	enableTestTools := envBool("ENABLE_TEST_TOOLS", false)
	enableVATSIM := envBool("ENABLE_VATSIM", true)
	if enableTestTools && isLiveEnvironment(environment) {
		slog.Error("ENABLE_TEST_TOOLS cannot be enabled in a live environment")
		os.Exit(1)
	}
	standAssignmentAircraftJSON := standAssignmentAircraftFile(os.Getenv("GRPLUGIN_ICAO_AIRCRAFT_JSON"))
	amanConfig, err := amanConfigFromEnv()
	if err != nil {
		slog.Error("Failed to configure AMAN", slog.Any("error", err))
		os.Exit(1)
	}
	navigationConfig, err := navigationConfigFromEnv()
	if err != nil {
		slog.Error("Failed to configure navigation source", slog.Any("error", err))
		os.Exit(1)
	}

	otlpEndpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if otlpEndpoint != "" {
		tel, err := telemetry.Initialize(ctx, telemetry.Config{
			ServiceName:    "flightstrips-backend",
			ServiceVersion: releaseVersion(),
			Environment:    environment,
		})
		if err != nil {
			slog.Error("Failed to initialize telemetry", slog.Any("error", err))
			os.Exit(1)
		}
		defer func() {
			if err := telemetry.WaitForShutdown(tel.Shutdown); err != nil {
				slog.Error("Failed to shutdown telemetry", slog.Any("error", err))
			}
		}()

		telemetry.SetupDualLogger(slog.Default().Handler())
		slog.Info("OpenTelemetry initialized", slog.String("endpoint", otlpEndpoint))
	}

	application, err := app.Build(ctx, app.Config{
		AirportFiles:                    selectedAirports,
		AirportRepositoryRoot:           getEnv("AIRPORT_REPOSITORY_ROOT", ".."),
		DatabaseConnectionString:        os.Getenv("DATABASE_CONNECTIONSTRING"),
		OIDCSigningAlgorithm:            os.Getenv("OIDC_SIGNING_ALGO"),
		OIDCAuthority:                   os.Getenv("OIDC_AUTHORITY"),
		OIDCAudience:                    getEnv("OIDC_AUDIENCE", "backend-dev"),
		Environment:                     environment,
		EnablePostgresTracing:           otlpEndpoint != "",
		EnableHTTPTracing:               otlpEndpoint != "",
		CDMKey:                          os.Getenv("CDM_KEY"),
		CDMConfigRefreshInterval:        envDuration("CDM_CONFIG_REFRESH_INTERVAL", 15*time.Minute),
		EnableCDMConfigStore:            true,
		HoppieLogon:                     os.Getenv("HOPPIE_LOGON"),
		PDCWebLookupLiveOnly:            envBool("PDC_WEB_LOOKUP_LIVE_ONLY", isLiveEnvironment(environment)),
		EnablePDC:                       true,
		ECFMPBaseURL:                    getEnv("ECFMP_BASE_URL", ""),
		EnableECFMP:                     true,
		EnableECFMPAPI:                  !isLiveEnvironment(environment),
		EnablePilotAPI:                  true,
		EnableEFB:                       envBool("ENABLE_EFB", false),
		EFBCallsignLookup:               envBool("EFB_CALLSIGN_LOOKUP", false),
		EFBTraining:                     envBool("EFB_TRAINING", false),
		EnableGSXStandFeed:              envBool("ENABLE_GSX_STAND_FEED", false),
		EnableTopSkyAMANFeed:            topSkyFeedEnabled(),
		EnableALB:                       true,
		EnableMetar:                     true,
		EnableVATSIM:                    enableVATSIM,
		EnableTransceivers:              envBool("ENABLE_VATSIM_TRANSCEIVERS", enableVATSIM),
		EnableTraffic:                   true,
		EnableStandAssignment:           envBool("ENABLE_STAND_ASSIGNMENT", false),
		EnableStandAssignmentESMessages: envBool("ENABLE_STAND_ASSIGNMENT_ES_MESSAGES", false),
		EnableStandAssignmentPrefiles:   envBool("ENABLE_STAND_ASSIGNMENT_PREFILES", false),
		EnableTestTools:                 enableTestTools,
		EnableDBSeed:                    true,
		RecordingReviewerCIDs:           recordingReviewers,
		StandAssignmentAircraftJSON:     standAssignmentAircraftJSON,
		AMAN:                            amanConfig,
		Navigation:                      navigationConfig,
	}, app.Dependencies{
		VATSIMStatusURL:      getEnv("VATSIM_STATUS_URL", ""),
		VATSIMPollInterval:   envDuration("VATSIM_POLL_INTERVAL", 15*time.Second),
		TransceiversURL:      getEnv("VATSIM_TRANSCEIVERS_URL", ""),
		TransceiversInterval: envDuration("VATSIM_TRANSCEIVER_POLL_INTERVAL", 30*time.Second),
	})
	if err != nil {
		slog.Error("Failed to build application", slog.Any("error", err))
		os.Exit(1)
	}
	defer func() {
		if err := application.Close(context.Background()); err != nil {
			slog.Error("Failed to close application", slog.Any("error", err))
		}
	}()
	application.StartWorkers(ctx)
	pprofServer := startPprofServer(envBool("ENABLE_PPROF", false))

	httpServer := &http.Server{
		Addr:    *addr,
		Handler: application.Handler(),
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		slog.Info("Server started", slog.String("address", *addr))
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("Server failed", slog.Any("error", err))
			os.Exit(1)
		}
	}()

	<-sigChan
	slog.Info("Shutting down server...")
	if err := application.DrainPositions(context.Background()); err != nil {
		slog.Warn("Position shutdown drain cancelled", "error", err)
	}
	cancelWorkers()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("Server shutdown failed", slog.Any("error", err))
		os.Exit(1)
	}
	if pprofServer != nil {
		if err := pprofServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("Failed to shut down pprof server", slog.Any("error", err))
		}
	}

	slog.Info("Server shutdown complete")
}

func initializeEnvironment() {
	loadEnvFiles()
	configureLogging()
}

func standAssignmentAircraftFile(configured string) string {
	return strings.TrimSpace(configured)
}

func configureLogging() {
	var logLevel slog.LevelVar
	switch strings.ToUpper(os.Getenv("LOG_LEVEL")) {
	case "DEBUG":
		logLevel.Set(slog.LevelDebug)
	case "WARN":
		logLevel.Set(slog.LevelWarn)
	case "ERROR":
		logLevel.Set(slog.LevelError)
	default:
		logLevel.Set(slog.LevelInfo)
	}

	logger := slog.New(tint.NewHandler(os.Stdout, &tint.Options{Level: &logLevel}))
	slog.SetDefault(logger)
}

func loadEnvFiles() {
	for _, envFile := range []string{".env", ".env.dev"} {
		err := godotenv.Load(envFile)
		if err != nil && !os.IsNotExist(err) {
			slog.Error("Error loading env file", slog.String("file", envFile), slog.Any("error", err))
			os.Exit(1)
		}
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func topSkyFeedEnabled() bool {
	return envBool("ENABLE_TOPSKY_AMAN_FEED", true)
}

func envBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func amanConfigFromEnv() (aman.RuntimeConfig, error) {
	config := aman.DefaultRuntimeConfig()
	if value := strings.TrimSpace(os.Getenv("AMAN_MODE")); value != "" {
		config.Mode = aman.RolloutMode(strings.ToLower(value))
	}
	if value := strings.TrimSpace(os.Getenv("AMAN_SOURCE_MODE")); value != "" {
		config.SourceMode = aman.ObservationSourceMode(strings.ToLower(value))
	}
	config.EnabledAirports = splitEnvList(os.Getenv("AMAN_ENABLED_AIRPORTS"))
	config.EnableEuroScopeGainLoseTags = envBool("ENABLE_AMAN_EUROSCOPE_GAIN_LOSE_TAGS", false)
	config.EnableHoldingEATWriteback = envBool("ENABLE_AMAN_HOLDING_EAT_WRITEBACK", config.Mode == aman.ModeAuthoritative)
	config.DisablePredictionFiltering = !envBool("AMAN_PREDICTION_FILTERING_ENABLED", true)

	var err error
	if config.ReconciliationInterval, err = requiredEnvDuration("AMAN_RECONCILIATION_INTERVAL", config.ReconciliationInterval); err != nil {
		return aman.RuntimeConfig{}, err
	}
	if config.SurveillanceInterval, err = requiredEnvDuration("AMAN_SURVEILLANCE_INTERVAL", config.SurveillanceInterval); err != nil {
		return aman.RuntimeConfig{}, err
	}
	if err := config.Validate(); err != nil {
		return aman.RuntimeConfig{}, err
	}
	return config, nil
}

func navigationConfigFromEnv() (navigation.Config, error) {
	config := navigation.Config{
		Source:               strings.TrimSpace(os.Getenv("NAVIGATION_SOURCE")),
		SectorFilePath:       strings.TrimSpace(os.Getenv("NAVIGATION_SECTOR_FILE")),
		TerminalGeometryPath: strings.TrimSpace(os.Getenv("NAVIGATION_TERMINAL_GEOMETRY_PATH")),
		VIFFBaseURL:          strings.TrimSpace(os.Getenv("VIFF_API_BASE_URL")),
		VIFFAPIKey:           strings.TrimSpace(os.Getenv("CDM_KEY")),
	}
	return config.Normalize(), config.Validate()
}

func requiredEnvDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration: %w", key, err)
	}
	return duration, nil
}

func splitEnvList(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' })
}

func isLiveEnvironment(environment string) bool {
	switch strings.ToLower(strings.TrimSpace(environment)) {
	case "live", "prod", "production":
		return true
	default:
		return false
	}
}

// buildVersion is supplied by container builds when the Git directory is outside the build context.
var buildVersion string

func releaseVersion() string {
	if value := strings.TrimSpace(os.Getenv("OTEL_SERVICE_VERSION")); value != "" {
		return value
	}
	if value := strings.TrimSpace(buildVersion); value != "" {
		return value
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		revision, dirty := "", false
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				revision = setting.Value
			}
			if setting.Key == "vcs.modified" {
				dirty = setting.Value == "true"
			}
		}
		if revision != "" {
			if dirty {
				return revision + "-dirty"
			}
			return revision
		}
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			return info.Main.Version
		}
	}
	return "development"
}
