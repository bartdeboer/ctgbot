package appstate

import (
	"slices"
	"strings"
	"testing"

	"github.com/bartdeboer/ctgbot/internal/modeluuid"
)

func TestThreadNameEnv(t *testing.T) {
	id := modeluuid.UUID{15: 1}
	identity := GitIdentity{Name: "Zoë O'Neil", Email: "test@example.invalid"}
	const name = "Zoë O'Neil - Music QA-2 rm test - 000001"
	const author, committer = "GIT_AUTHOR_NAME=" + name, "GIT_COMMITTER_NAME=" + name
	for mode, want := range map[string][]string{
		"off": nil, "invalid": nil, "author": {author}, "committer": {committer}, "both": {author, committer},
	} {
		got := identity.ThreadNameEnv(mode, id, " 🧪 Music\t<QA-2>\r\n$(rm);\x00test\u202e ")
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", mode, got, want)
		}
	}
	if identity.ThreadNameEnv("both", modeluuid.Nil, "auth") != nil ||
		(GitIdentity{Name: "Partial"}).ThreadNameEnv("both", id, "thread") != nil {
		t.Fatal("attributed a null thread or incomplete identity")
	}
	for label, want := range map[string]string{
		"🤖 中文 ---":              "Zoë O'Neil - 000001",
		strings.Repeat("X", 60): "Zoë O'Neil - " + strings.Repeat("X", 48) + " - 000001",
	} {
		if got := identity.ThreadNameEnv("author", id, label); !slices.Equal(got, []string{"GIT_AUTHOR_NAME=" + want}) {
			t.Errorf("label %q: %q", label, got)
		}
	}
}
