package messagingcomponent

import (
	"strings"

	messagingdomain "github.com/bartdeboer/ctgbot/internal/messaging"
	"github.com/bartdeboer/go-clir"
)

type tagsCommand struct {
	ThreadRef string
	Tags      []string
	Remove    bool
}

func buildTagsCommand(remove bool) func(*clir.Request) (any, error) {
	return func(req *clir.Request) (any, error) {
		tags, err := messagingdomain.NormalizeTags(req.Extra)
		if err != nil {
			return nil, err
		}
		threadRef := strings.TrimSpace(req.Params["thread"])
		if threadRef == "" {
			threadRef = "current"
		}
		return tagsCommand{ThreadRef: threadRef, Tags: tags, Remove: remove}, nil
	}
}
