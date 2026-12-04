package containerengine

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"sort"
	"strings"
	"sync"
)

type Manager struct {
	mu         sync.Mutex
	Logger     *log.Logger
	containers map[string]*Container
}

func NewManager(logger *log.Logger) *Manager {
	return &Manager{Logger: logger, containers: map[string]*Container{}}
}

func (m *Manager) Container(name string) *Container {
	name = strings.TrimSpace(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.containers == nil {
		m.containers = map[string]*Container{}
	}
	if c := m.containers[name]; c != nil {
		return c
	}
	c := &Container{
		ContainerSpec: ContainerSpec{Name: name},
		manager:       m,
	}
	m.containers[name] = c
	return c
}

func (m *Manager) InspectState(ctx context.Context, containerName string) (State, error) {
	return m.inspectState(ctx, containerName)
}

func (m *Manager) inspectState(ctx context.Context, containerName string) (State, error) {
	out, err := runCommand(ctx, "docker", "inspect", "-f", "{{.State.Status}}", containerName)
	if err != nil {
		trimmed := strings.TrimSpace(out)
		if isMissingContainerOutput(trimmed) {
			return StateMissing, nil
		}
		return StateMissing, fmt.Errorf("docker inspect %s: %w: %s", containerName, err, trimmed)
	}
	return State(strings.TrimSpace(out)), nil
}

func (m *Manager) Create(ctx context.Context, spec ContainerSpec) (*Container, error) {
	container := m.Container(spec.Name)
	user, err := resolveContainerUser(ctx, spec.UserMode, spec.User)
	if err != nil {
		return container, err
	}
	if user != "" {
		spec.User = user
	}
	container.ApplySpec(spec)
	args := buildCreateArgs(spec)
	if len(args) == 0 {
		return container, fmt.Errorf("missing container image")
	}
	out, err := runCommand(ctx, "docker", args...)
	if err != nil {
		return container, fmt.Errorf("docker create: %w: %s", err, strings.TrimSpace(out))
	}
	m.logf("conversation container created name=%s docker=%s", spec.Name, strings.TrimSpace(out))
	return container, nil
}

func buildCreateArgs(spec ContainerSpec) []string {
	args := []string{"create"}
	for _, opt := range spec.SecurityOpts {
		if strings.TrimSpace(opt) == "" {
			continue
		}
		args = append(args, "--security-opt", opt)
	}
	if strings.TrimSpace(spec.Name) != "" {
		args = append(args, "--name", spec.Name)
	}
	if entrypoint := strings.TrimSpace(spec.Entrypoint); entrypoint != "" {
		args = append(args, "--entrypoint", entrypoint)
	}
	hostname := strings.TrimSpace(spec.Hostname)
	if hostname != "" {
		args = append(args, "--hostname", hostname)
	}
	labelKeys := make([]string, 0, len(spec.Labels))
	for key := range spec.Labels {
		labelKeys = append(labelKeys, key)
	}
	sort.Strings(labelKeys)
	for _, key := range labelKeys {
		args = append(args, "--label", fmt.Sprintf("%s=%s", key, spec.Labels[key]))
	}
	for _, env := range spec.Env {
		if strings.TrimSpace(env) == "" {
			continue
		}
		args = append(args, "--env", env)
	}
	if gpus := strings.TrimSpace(spec.GPUs); gpus != "" {
		args = append(args, "--gpus", gpus)
	}
	for _, port := range spec.Ports {
		if strings.TrimSpace(port) == "" {
			continue
		}
		args = append(args, "--publish", port)
	}
	if workdir := strings.TrimSpace(spec.Workdir); workdir != "" {
		args = append(args, "--workdir", workdir)
	}
	if user := strings.TrimSpace(spec.User); user != "" {
		args = append(args, "--user", user)
	}
	for _, group := range spec.SupplementaryGroups {
		args = append(args, "--group-add", group)
	}
	for _, mount := range spec.Mounts {
		if strings.TrimSpace(mount.Source) == "" || strings.TrimSpace(mount.Target) == "" {
			continue
		}
		value := fmt.Sprintf("type=bind,source=%s,target=%s", mount.Source, mount.Target)
		if mount.ReadOnly {
			value += ",readonly"
		}
		args = append(args, "--mount", value)
	}
	for _, entry := range spec.AddHosts {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		args = append(args, "--add-host", entry)
	}
	if strings.TrimSpace(spec.Image) == "" {
		return nil
	}
	args = append(args, spec.Image)
	args = append(args, spec.Cmd...)
	return args
}

func resolveContainerUser(ctx context.Context, mode string, explicitUser string) (string, error) {
	if user := strings.TrimSpace(explicitUser); user != "" {
		return user, nil
	}
	switch normalizeContainerUserMode(mode) {
	case "", "default":
		return "", nil
	case "root":
		return "0:0", nil
	case "host":
		user, err := currentUIDGID(ctx)
		if err != nil {
			return "", fmt.Errorf("resolve host uid/gid: %w", err)
		}
		return user, nil
	default:
		return "", fmt.Errorf("unsupported container user mode: %s", strings.TrimSpace(mode))
	}
}

func normalizeContainerUserMode(mode string) string {
	return strings.ToLower(strings.TrimSpace(mode))
}

func currentUIDGID(ctx context.Context) (string, error) {
	uid, err := runCommand(ctx, "id", "-u")
	if err != nil {
		return "", fmt.Errorf("id -u: %w: %s", err, strings.TrimSpace(uid))
	}

	gid, err := runCommand(ctx, "id", "-g")
	if err != nil {
		return "", fmt.Errorf("id -g: %w: %s", err, strings.TrimSpace(gid))
	}

	uid = strings.TrimSpace(uid)
	gid = strings.TrimSpace(gid)

	if uid == "" || gid == "" {
		return "", fmt.Errorf("empty uid/gid: uid=%q gid=%q", uid, gid)
	}

	return uid + ":" + gid, nil
}

func (m *Manager) Start(ctx context.Context, containerName string) error {
	return m.Container(containerName).Start(ctx)
}

func (m *Manager) start(ctx context.Context, containerName string) error {
	if _, err := runCommand(ctx, "docker", "start", containerName); err != nil {
		return fmt.Errorf("docker start %s: %w", containerName, err)
	}
	m.logf("conversation container started name=%s", containerName)
	return nil
}

func (m *Manager) Stop(ctx context.Context, containerName string) error {
	return m.Container(containerName).Stop(ctx)
}

func (m *Manager) stop(ctx context.Context, containerName string) error {
	state, err := m.inspectState(ctx, containerName)
	if err != nil {
		return err
	}
	if state == StateMissing || state == StateCreated || state == StateExited {
		return nil
	}
	if _, err := runCommand(ctx, "docker", "stop", "-t", "1", containerName); err != nil {
		return fmt.Errorf("docker stop %s: %w", containerName, err)
	}
	m.logf("conversation container stopped name=%s", containerName)
	return nil
}

func (m *Manager) Remove(ctx context.Context, containerName string) error {
	return m.Container(containerName).Remove(ctx)
}

func (m *Manager) remove(ctx context.Context, containerName string) error {
	state, err := m.inspectState(ctx, containerName)
	if err != nil {
		return err
	}
	if state == StateMissing {
		return nil
	}
	if _, err := runCommand(ctx, "docker", "rm", "-f", containerName); err != nil {
		return fmt.Errorf("docker rm -f %s: %w", containerName, err)
	}
	m.logf("conversation container removed name=%s", containerName)
	return nil
}

func (m *Manager) logf(format string, args ...any) {
	if m != nil && m.Logger != nil {
		m.Logger.Printf(format, args...)
	}
}

func isMissingContainerOutput(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	return strings.Contains(lower, "no such object") || strings.Contains(lower, "no such container")
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
