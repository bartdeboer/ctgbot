package system

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/bartdeboer/ctgbot/internal/appstate"
	"github.com/bartdeboer/ctgbot/internal/component"
	hostbridgebridge "github.com/bartdeboer/ctgbot/internal/hostbridge/bridge"
	"github.com/bartdeboer/ctgbot/internal/repository"
	gormstoragepkg "github.com/bartdeboer/ctgbot/internal/repository/gormstorage"
	runtimepkg "github.com/bartdeboer/ctgbot/internal/runtime"
	backendruntime "github.com/bartdeboer/ctgbot/internal/runtime/backend"
	dockerruntime "github.com/bartdeboer/ctgbot/internal/runtime/docker"
	localruntime "github.com/bartdeboer/ctgbot/internal/runtime/local"
	"github.com/bartdeboer/ctgbot/internal/sandboxengine"
	"github.com/bartdeboer/go-clistate"
	"gorm.io/gorm"
)

const dbName = "ctgbot.db"

type System struct {
	Storage    repository.Storage
	Registry   *component.Registry
	Workspaces map[string]Workspace
	Runtimes   map[string]runtimepkg.Factory
	Hostbridge *hostbridgebridge.Bridge

	RootDir   string
	StateRoot string
	DBPath    string
	Config    *appstate.Config
	Logger    *log.Logger
	DB        *gorm.DB
	Store     *clistate.Store

	loadedMu sync.RWMutex
	loaded   map[string]*component.Loaded
}

func (s *System) AppConfig() *appstate.Config {
	if s == nil {
		return nil
	}
	return s.Config
}

func Open(ctx context.Context, stateRoot string, dbPath string, store *clistate.Store, logger *log.Logger) (*System, error) {
	if logger == nil {
		logger = log.New(os.Stdout, "", log.LstdFlags)
	}

	rootDir, err := filepath.Abs(".")
	if err != nil {
		return nil, err
	}
	stateRoot = resolveStateRoot(rootDir, stateRoot)
	if err := os.MkdirAll(stateRoot, 0o755); err != nil {
		return nil, err
	}

	cfg, err := appstate.NewConfig(stateRoot, store)
	if err != nil {
		return nil, err
	}
	if err := cfg.EnsurePaths(); err != nil {
		return nil, err
	}

	dbPath = resolveDBPath(rootDir, stateRoot, dbPath)
	db, err := openDB(dbPath, logger)
	if err != nil {
		return nil, err
	}

	storage := gormstoragepkg.NewWithArtifactDir(db, filepath.Join(stateRoot, "artifacts"))
	if err := storage.AutoMigrate(ctx); err != nil {
		return nil, err
	}

	workspaces, err := LoadWorkspaces(rootDir, store)
	if err != nil {
		return nil, err
	}
	runtimes, bridge, err := buildRuntimes(ctx, rootDir, stateRoot, cfg, storage, sandboxengine.NewSandboxManager(logger), logger)
	if err != nil {
		return nil, err
	}

	return &System{
		Storage:    storage,
		Workspaces: workspaces,
		Runtimes:   runtimes,
		Hostbridge: bridge,
		RootDir:    rootDir,
		StateRoot:  stateRoot,
		DBPath:     dbPath,
		Config:     cfg,
		Logger:     logger,
		DB:         db,
		Store:      store,
	}, nil
}

func New(storage repository.Storage, workspaces map[string]Workspace, runtimes map[string]runtimepkg.Factory, registry *component.Registry) *System {
	return &System{
		Storage:    storage,
		Workspaces: workspaces,
		Runtimes:   runtimes,
		Registry:   registry,
	}
}

func (s *System) StartHostbridge() (containerAddress string, hostAddress string, err error) {
	if s == nil || s.Hostbridge == nil {
		return "", "", nil
	}
	return s.Hostbridge.Start()
}

func resolveStateRoot(rootDir string, stateRoot string) string {
	stateRoot = strings.TrimSpace(stateRoot)
	if stateRoot == "" {
		return filepath.Join(rootDir, ".ctgbot")
	}
	if filepath.IsAbs(stateRoot) {
		return filepath.Clean(stateRoot)
	}
	return filepath.Clean(filepath.Join(rootDir, stateRoot))
}

func resolveDBPath(rootDir string, stateRoot string, dbPath string) string {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return filepath.Join(stateRoot, dbName)
	}
	if filepath.IsAbs(dbPath) {
		return filepath.Clean(dbPath)
	}
	return filepath.Clean(filepath.Join(rootDir, dbPath))
}

func resolveComponentsRoot(stateRoot string) string {
	return filepath.Join(strings.TrimSpace(stateRoot), "components")
}

func buildRuntimes(ctx context.Context, rootDir string, stateRoot string, cfg *appstate.Config, storage repository.Storage, sandboxes sandboxengine.RuntimeManager, logger *log.Logger) (map[string]runtimepkg.Factory, *hostbridgebridge.Bridge, error) {
	runtimes := map[string]runtimepkg.Factory{}
	identity := cfg.ResolveGitIdentity(ctx)
	gitEnv := identity.Env()
	signing, err := cfg.ResolveGitSigning(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(gitEnv) == 0 && logger != nil {
		logger.Printf("git identity not configured or incomplete; sandbox git commits may use repository defaults")
	}
	listenAddress := strings.TrimSpace(os.Getenv("CTGBOT_HOSTBRIDGE_LISTEN_ADDR"))
	if listenAddress == "" {
		listenAddress = strings.TrimSpace(cfg.Hostbridge().ConfiguredTCPListenAddr())
	}
	if listenAddress == "" {
		listenAddress = hostbridgebridge.DefaultListenAddress
	}
	bridge := hostbridgebridge.NewBridge(stateRoot, storage, logger).WithListenAddress(listenAddress)
	componentsRoot := resolveComponentsRoot(stateRoot)
	for _, runtimeKind := range []string{"docker", "local", backendruntime.Kind} {
		var runtime runtimepkg.Factory
		switch runtimeKind {
		case "docker":
			runtime = dockerruntime.New(rootDir, componentsRoot, sandboxes, bridge).
				WithEnv(gitEnv...).
				WithGitSigning(signing).
				WithThreadConfigResolver(threadRuntimeConfigResolver{
					storage:     storage,
					gitIdentity: identity,
					attribution: cfg.Git().ThreadAttribution(),
				})
		case "local":
			runtime = localruntime.New(rootDir, componentsRoot).WithEnv(gitEnv...)
		case backendruntime.Kind:
			runtime = backendruntime.New(componentsRoot, logger).WithEnv(gitEnv...)
		default:
			return nil, nil, fmt.Errorf("unsupported runtime %q", runtimeKind)
		}
		runtimes[runtimeKind] = runtime
	}
	return runtimes, bridge, nil
}
