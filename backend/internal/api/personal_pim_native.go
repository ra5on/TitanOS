package api

import (
	"context"
	"errors"
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	store "github.com/ra5on/TitanOS/backend/internal/pim/store"
)

type personalPIM struct {
	area pimDataArea
	kind store.Kind
	app  string
}

func (p personalPIM) available(_ auth.User) error {
	st := p.area.store
	if st == nil || st.Current != nil && st.Current(string(p.kind)) == "" {
		return errors.New("app data volume unavailable")
	}
	return nil
}
func (p personalPIM) check(_ context.Context, u auth.User, r pa.Request) error {
	if err := p.available(u); err != nil {
		return err
	}
	if strings.HasSuffix(r.Tool, ".create") {
		if len(r.Sources) != 0 {
			return errors.New("create requires explicit fields and a target collection")
		}
		return nil
	}
	if len(r.Sources) != 1 || r.Sources[0].Kind != p.app {
		return errPersonalSource
	}
	ref := r.Sources[0].Ref
	if !store.ValidCollection(ref["collection"]) || !store.ValidName(p.kind, ref["object"]) {
		return errPersonalSource
	}
	return nil
}

type pimCreateFields struct {
	Collection string `json:"collection"`
	Title      string `json:"title"`
	Start      string `json:"start,omitempty"`
	End        string `json:"end,omitempty"`
	AllDay     bool   `json:"allDay,omitempty"`
	Timezone   string `json:"timezone,omitempty"`
	Location   string `json:"location,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Due        string `json:"due,omitempty"`
	Email      string `json:"email,omitempty"`
	Phone      string `json:"phone,omitempty"` // 1.45, from the Agent's model
}
