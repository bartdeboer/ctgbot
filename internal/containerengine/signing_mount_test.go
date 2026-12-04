package containerengine

import (
	"testing"
)

func TestSigningSocketMountUsesLiteralArgv(t *testing.T) {
	source := "/daemon only/agent ; $(never) 'key'.sock"
	args := buildCreateArgs(ContainerSpec{
		Name:   "fixture",
		Image:  "fixture:image",
		Mounts: []Mount{{Source: source, Target: "/ctgbot/ssh-agent.sock"}},
	})
	found := 0
	for i, arg := range args {
		if arg == "--mount" && i+1 < len(args) && args[i+1] == "type=bind,source="+source+",target=/ctgbot/ssh-agent.sock" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("expected one literal mount argv, got %q", args)
	}
}
