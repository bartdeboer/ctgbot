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

func TestSigningSupplementaryGroupArgv(t *testing.T) {
	for _, group := range []string{"", "0", "2345"} {
		spec := ContainerSpec{Name: "fixture", Image: "fixture:image", User: "1000:1000"}
		if group != "" {
			spec.SupplementaryGroups = []string{group}
		}
		args := buildCreateArgs(spec)
		count := 0
		userCount := 0
		for i, arg := range args {
			if arg == "--group-add" {
				count++
				if i+1 >= len(args) || args[i+1] != group {
					t.Fatalf("nonliteral group argv: %q", args)
				}
			}
			if arg == "--user" {
				userCount++
				if i+1 >= len(args) || args[i+1] != "1000:1000" {
					t.Fatalf("primary user changed: %q", args)
				}
			}
		}
		want := 0
		if group != "" {
			want = 1
		}
		if count != want || userCount != 1 {
			t.Fatalf("unexpected argv: %q", args)
		}
	}
}
