package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/bartdeboer/ctgbot/internal/appstate"
	"github.com/bartdeboer/ctgbot/internal/buildassets"
	"github.com/bartdeboer/ctgbot/internal/commandengine"
	"github.com/bartdeboer/ctgbot/internal/containerengine"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
	hostbridgebridge "github.com/bartdeboer/ctgbot/internal/hostbridge/bridge"
	"github.com/bartdeboer/ctgbot/internal/modeluuid"
	runtimepkg "github.com/bartdeboer/ctgbot/internal/runtime"
	runtimeimage "github.com/bartdeboer/ctgbot/internal/runtime/image"
	"github.com/bartdeboer/ctgbot/internal/sandboxengine"
)

const dockerDefaultImage = "ctgbot-codex:latest"

type Factory struct {
	signing        *appstate.GitSigning
	rootDir        string
	componentsRoot string
	sandboxes      sandboxengine.RuntimeManager
	bridge         *hostbridgebridge.Bridge
	env            []string
	threadConfig   runtimepkg.ThreadConfigResolver
}

func New(rootDir string, componentsRoot string, sandboxes sandboxengine.RuntimeManager, bridge *hostbridgebridge.Bridge) *Factory {
	return &Factory{
		rootDir:        strings.TrimSpace(rootDir),
		componentsRoot: strings.TrimSpace(componentsRoot),
		sandboxes:      sandboxes,
		bridge:         bridge,
	}
}

func (f *Factory) SandboxManager() sandboxengine.RuntimeManager {
	if f == nil {
		return nil
	}
	return f.sandboxes
}

func (f *Factory) WithEnv(env ...string) *Factory {
	if f == nil {
		return nil
	}
	clone := *f
	clone.env = runtimepkg.MergeEnv(clone.env, env)
	return &clone
}

func (f *Factory) WithThreadConfigResolver(resolver runtimepkg.ThreadConfigResolver) *Factory {
	if f == nil {
		return nil
	}
	clone := *f
	clone.threadConfig = resolver
	return &clone
}

func (f *Factory) WithGitSigning(signing *appstate.GitSigning) *Factory {
	if f == nil {
		return nil
	}
	clone := *f
	clone.signing = signing
	return &clone
}

func (f *Factory) Kind() string {
	return "docker"
}

func (f *Factory) ComponentProfile(registration coremodel.Component) runtimepkg.Profile {
	hostPath := strings.TrimSpace(registration.ProfilePath)
	if hostPath == "" {
		hostPath = filepath.Join(f.componentsRoot, registration.Type, registration.Name)
	}
	return runtimepkg.Profile{Path: hostPath}
}

func (f *Factory) RuntimeComponentProfilePath(registration coremodel.Component, profile runtimepkg.Profile) string {
	_ = profile
	return componentRuntimeProfilePath(registration)
}

func (f *Factory) RuntimeWorkspacePath(workspacePath string) string {
	_ = workspacePath
	return runtimepkg.DefaultWorkspaceRuntimePath
}

func (f *Factory) Bind(
	registration coremodel.Component,
	profile runtimepkg.Profile,
	config runtimepkg.BindConfig,
) runtimepkg.ThreadRuntime {
	config = config.WithEnvOverride(f.env...)
	return &Runtime{
		signing:      f.signing,
		rootDir:      f.rootDir,
		sandboxes:    f.sandboxes,
		bridge:       f.bridge,
		registration: registration,
		profile:      profile,
		image:        resolveImage(config.Image),
		namespace:    config.ContainerNamespace,
		entrypoint:   strings.TrimSpace(config.Entrypoint),
		env:          append([]string{}, config.Env...),
		gpus:         strings.TrimSpace(config.GPUs),
		seccomp:      strings.TrimSpace(config.Seccomp),
		cmd:          append([]string{}, config.Cmd...),
		user:         config.UserString(),
		threadConfig: f.threadConfig,
	}
}

type Runtime struct {
	signing      *appstate.GitSigning
	namespace    string
	rootDir      string
	sandboxes    sandboxengine.RuntimeManager
	bridge       *hostbridgebridge.Bridge
	registration coremodel.Component
	profile      runtimepkg.Profile
	image        string
	entrypoint   string
	env          []string
	gpus         string
	seccomp      string
	cmd          []string
	user         string
	threadConfig runtimepkg.ThreadConfigResolver
}

func (r *Runtime) Kind() string {
	return "docker"
}

func (r *Runtime) ComponentProfile() runtimepkg.Profile {
	return r.profile
}

func (r *Runtime) RuntimeComponentProfilePath() string {
	if r == nil {
		return componentRuntimeProfilePath(coremodel.Component{})
	}
	return componentRuntimeProfilePath(r.registration)
}

func (r *Runtime) RuntimeWorkspacePath(workspacePath string) string {
	_ = workspacePath
	return runtimepkg.DefaultWorkspaceRuntimePath
}

func (r *Runtime) Refresh(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
) error {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, nil, false)
	if err != nil {
		return err
	}
	defer cleanup()
	if threadID.IsNull() {
		// CLI logins and resident commands don't share the sandbox manager's
		// in-process lock. Check the daemon too before removing a shared container.
		out, err := dockerInspectJSON(ctx, "inspect", "--type", "container", "--format", "{{json .ExecIDs}}", sbx.Name)
		if err != nil {
			if isMissingDockerObjectOutput(string(out)) {
				return nil
			}
			return fmt.Errorf("check component container activity: %w", err)
		}
		var execIDs []string
		if err := json.Unmarshal(out, &execIDs); err != nil {
			return fmt.Errorf("cannot determine component container activity")
		}
		if _, active := sbx.ActiveCommand(); active || len(execIDs) > 0 {
			return fmt.Errorf("component container busy; retry after login or maintenance finishes")
		}
	}
	return sbx.Remove(ctx)
}

func (r *Runtime) Start(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
) (runtimepkg.Status, error) {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, nil, false)
	if err != nil {
		return runtimepkg.Status{}, err
	}
	defer cleanup()
	if err := r.ensureSandboxReady(ctx, sbx); err != nil {
		return runtimepkg.Status{}, err
	}
	return r.statusForSandbox(ctx, workspacePath, sbx)
}

func (r *Runtime) Stop(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
) error {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, nil, false)
	if err != nil {
		return err
	}
	defer cleanup()
	return sbx.Stop(ctx)
}

func (r *Runtime) Interrupt(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
) (bool, error) {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, nil, false)
	if err != nil {
		return false, err
	}
	defer cleanup()
	if _, ok := sbx.ActiveCommand(); !ok {
		return false, nil
	}
	return true, sbx.Interrupt()
}

func (r *Runtime) Status(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
) (runtimepkg.Status, error) {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, nil, false)
	if err != nil {
		return runtimepkg.Status{}, err
	}
	defer cleanup()
	return r.statusForSandbox(ctx, workspacePath, sbx)
}

func (r *Runtime) ThreadSandbox(ctx context.Context, workspacePath string, threadID modeluuid.UUID) (*sandboxengine.Sandbox, error) {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, nil, false)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return sbx, nil
}

func (r *Runtime) Exec(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
	commands commandengine.CommandExecutor,
	stdout io.Writer,
	stderr io.Writer,
	name string,
	args ...string,
) error {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, commands, true)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := r.ensureSandboxReady(ctx, sbx); err != nil {
		return err
	}
	err = sbx.Exec(ctx, stdout, stderr, name, args...)
	if err != nil && sbx.Interrupted() {
		return context.Canceled
	}
	return err
}

func (r *Runtime) ExecTTY(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
	commands commandengine.CommandExecutor,
	stdout io.Writer,
	stderr io.Writer,
	name string,
	args ...string,
) error {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, commands, true)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := r.ensureSandboxReady(ctx, sbx); err != nil {
		return err
	}
	err = sbx.ExecTTY(ctx, stdout, stderr, name, args...)
	if err != nil && sbx.Interrupted() {
		return context.Canceled
	}
	return err
}

func (r *Runtime) CombinedOutput(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
	commands commandengine.CommandExecutor,
	name string,
	args ...string,
) ([]byte, error) {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, commands, true)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if err := r.ensureSandboxReady(ctx, sbx); err != nil {
		return nil, err
	}
	out, err := sbx.CombinedOutput(ctx, name, args...)
	if err != nil && sbx.Interrupted() {
		return nil, context.Canceled
	}
	return out, err
}

func (r *Runtime) OpenHTTPRelayPort(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
	commands commandengine.CommandExecutor,
	callbackPort int,
	callbackTimeout time.Duration,
) (func(context.Context) error, error) {
	sbx, cleanup, err := r.sandbox(ctx, workspacePath, threadID, commands, true)
	if err != nil {
		return nil, err
	}
	if err := r.ensureSandboxReady(ctx, sbx); err != nil {
		cleanup()
		return nil, err
	}
	relay, err := sbx.OpenHTTPRelayPort(ctx, callbackPort, callbackTimeout)
	if err != nil {
		cleanup()
		return nil, err
	}
	return func(closeCtx context.Context) error {
		defer cleanup()
		return relay.Close(closeCtx)
	}, nil
}

func (r *Runtime) sandbox(
	ctx context.Context,
	workspacePath string,
	threadID modeluuid.UUID,
	commands commandengine.CommandExecutor,
	prepareBridge bool,
) (*sandboxengine.Sandbox, func(), error) {
	if r == nil || r.sandboxes == nil {
		return nil, nil, fmt.Errorf("missing docker runtime")
	}
	namespace, err := resolveContainerNamespace(r.namespace)
	if err != nil {
		return nil, nil, err
	}
	securityOpts, err := containerengine.SeccompSecurityOpts(r.seccomp)
	if err != nil {
		return nil, nil, err
	}
	if threadID.IsNull() {
		runtimeProfilePath := r.RuntimeComponentProfilePath()
		spec := sandboxengine.NewBuilder(authSandboxName(namespace, r.registration)).
			Image(r.image).
			Entrypoint(r.entrypoint).
			Workdir(runtimeProfilePath).
			User(r.user).
			GPUs(r.gpus).
			Env(append([]string{}, r.env...)).
			Mounts([]sandboxengine.Mount{{Source: r.profile.Path, Target: runtimeProfilePath}}).
			SecurityOpts(securityOpts).
			AddHosts(sandboxAddHosts()).
			Cmd(r.idleCmd()).
			Build()
		return r.sandboxes.CreateSandbox(spec), func() {}, nil
	}

	workspaceHost, workspaceRuntime, err := resolveWorkspace(workspacePath)
	if err != nil {
		return nil, nil, err
	}
	runtimeProfilePath := r.RuntimeComponentProfilePath()
	homeHost, homeRuntime, err := r.resolveHome(threadID)
	if err != nil {
		return nil, nil, err
	}
	env := append([]string{}, r.env...)
	env = append(env, "CTGBOT_COMPONENT_REF="+r.registration.Ref())
	env = withHomeEnv(env, homeRuntime)
	threadConfig, err := r.resolveThreadConfig(ctx, threadID)
	if err != nil {
		return nil, nil, err
	}
	if len(threadConfig.GitNameEnv) != 0 {
		env = runtimepkg.MergeEnv(env, threadConfig.GitNameEnv)
	}
	if threadConfig.SeccompProfile != "" {
		securityOpts, err = containerengine.SeccompProfileSecurityOpts(threadConfig.SeccompProfile)
		if err != nil {
			return nil, nil, err
		}
	}
	mounts := []sandboxengine.Mount{
		{Source: r.profile.Path, Target: runtimeProfilePath},
		{Source: workspaceHost, Target: workspaceRuntime},
		{Source: homeHost, Target: homeRuntime},
	}
	var signingGroups []string
	if r.signing != nil {
		if r.signing.Group != "" {
			signingGroups = []string{r.signing.Group}
		}
		env, err = signingEnv(env, r.signing.PublicKey)
		if err != nil {
			return nil, nil, err
		}
		mounts = append(mounts, sandboxengine.Mount{Source: r.signing.Socket, Target: signingSocketPath})
	}
	cleanup := func() {}
	if r.bridge != nil {
		bridgeEnv, bridgeMount, err := r.bridge.ThreadClientMaterials(threadID, commands)
		if err != nil {
			return nil, nil, err
		}
		env = append(env, bridgeEnv...)
		mounts = append(mounts, bridgeMount)
		if prepareBridge {
			unregister, err := r.bridge.RegisterThreadCommands(threadID, commands)
			if err != nil {
				return nil, nil, err
			}
			cleanup = unregister
		}
	}
	name := turnSandboxName(namespace, r.registration, threadID)
	spec := sandboxengine.NewBuilder(name).
		WorkspaceDir(workspaceHost).
		ProfileDir(r.profile.Path).
		HomeDir(homeHost).
		ContainerWorkspace(workspaceRuntime).
		ContainerHome(homeRuntime).
		Hostname(name).
		Image(r.image).
		Entrypoint(r.entrypoint).
		Workdir(workspaceRuntime).
		User(r.user).
		GPUs(r.gpus).
		Ports(threadConfig.Ports).
		SupplementaryGroups(signingGroups).
		Env(env).
		Mounts(mounts).
		SecurityOpts(securityOpts).
		AddHosts(sandboxAddHosts()).
		Cmd(r.idleCmd()).
		Build()
	return r.sandboxes.CreateSandbox(spec), cleanup, nil
}

func (r *Runtime) resolveThreadConfig(ctx context.Context, threadID modeluuid.UUID) (runtimepkg.ThreadConfig, error) {
	if r == nil || r.threadConfig == nil || threadID.IsNull() {
		return runtimepkg.ThreadConfig{}, nil
	}
	return r.threadConfig.RuntimeThreadConfig(ctx, threadID)
}

func (r *Runtime) idleCmd() []string {
	if r != nil && len(r.cmd) > 0 {
		return append([]string{}, r.cmd...)
	}
	// Transitional fallback: older sandbox images do not have supervisord yet.
	return []string{"sh", "-c", "if command -v supervisord >/dev/null 2>&1; then exec supervisord; else exec tail -f /dev/null; fi"}
}

func sandboxAddHosts() []string {
	if goruntime.GOOS != "linux" {
		return nil
	}
	return []string{"host.docker.internal:host-gateway"}
}

func (r *Runtime) statusForSandbox(ctx context.Context, workspacePath string, sbx *sandboxengine.Sandbox) (runtimepkg.Status, error) {
	if sbx == nil {
		return runtimepkg.Status{}, fmt.Errorf("missing sandbox")
	}
	state, err := sbx.InspectState(ctx)
	if err != nil {
		return runtimepkg.Status{}, err
	}
	status := runtimepkg.Status{
		Name:                 sbx.Name,
		State:                string(state),
		RuntimeProfilePath:   r.RuntimeComponentProfilePath(),
		RuntimeWorkspacePath: r.RuntimeWorkspacePath(workspacePath),
		RuntimeHomePath:      sbx.ContainerHome,
		Ports:                append([]string{}, sbx.Ports...),
	}
	if active, ok := sbx.ActiveCommand(); ok {
		status.ActiveCommandName = active.Name
		status.ActiveCommandArgs = append([]string(nil), active.Args...)
	}
	status.RuntimeNotices = r.runtimeNotices(ctx, sbx)
	return status, nil
}

func (r *Runtime) runtimeNotices(ctx context.Context, sbx *sandboxengine.Sandbox) []string {
	if r == nil || sbx == nil {
		return nil
	}
	image, err := inspectDockerImage(ctx, sbx.Image)
	if err != nil {
		return nil
	}
	container, err := inspectDockerContainer(ctx, sbx.Name)
	if err != nil {
		return nil
	}
	return runtimeFreshnessNotices(container, image, buildassets.Info(), runtimeimage.CurrentGitCommit(ctx, r.rootDir), r.registration.Type)
}

var containerNamespacePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func resolveContainerNamespace(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if !containerNamespacePattern.MatchString(value) {
		return "", fmt.Errorf("container_namespace must start with a letter or digit and contain only letters, digits, dots, underscores or hyphens")
	}
	return value, nil
}

func authSandboxName(namespace string, registration coremodel.Component) string {
	if namespace != "" {
		return "ctgbot-" + namespace + "-auth"
	}
	return safeName("ctgbot-auth-"+registration.Ref(), "ctgbot-auth")
}

func turnSandboxName(namespace string, registration coremodel.Component, threadID modeluuid.UUID) string {
	if namespace != "" {
		return "ctgbot-" + namespace + "-" + threadID.String()
	}
	return safeName("ctgbot-"+registration.Ref()+"-"+threadID.String(), "ctgbot-runtime")
}

func resolveImage(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return dockerDefaultImage
	}
	return value
}

func resolveWorkspace(workspacePath string) (string, string, error) {
	hostPath := strings.TrimSpace(workspacePath)
	if hostPath == "" {
		return "", "", fmt.Errorf("missing workspace host path")
	}
	if err := os.MkdirAll(filepath.Join(hostPath, "inbox"), 0o755); err != nil {
		return "", "", err
	}
	return hostPath, runtimepkg.DefaultWorkspaceRuntimePath, nil
}

func componentRuntimeProfilePath(registration coremodel.Component) string {
	return "/profile/components/" + registration.Type + "/" + registration.Name
}

func safeName(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	var b strings.Builder
	prevDash := false
	for _, r := range value {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if ok {
			b.WriteRune(r)
			prevDash = false
			continue
		}
		if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fallback
	}
	return out
}
