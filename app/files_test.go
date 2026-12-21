package app

import (
	"errors"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestTransfersExpire(t *testing.T) {
	var ts transfers
	ts.add("old", Transfer{expires: time.Now().Add(-time.Second)})
	if _, err := ts.take("old", false); !errors.Is(err, ErrNoTransfer) {
		t.Errorf("take an expired transfer: %v", err)
	}
	ts.add("new", Transfer{expires: time.Now().Add(time.Minute)})
	if _, ok := ts.byCode["old"]; ok {
		t.Error("the expired transfer is still there")
	}
	if _, err := ts.take("new", false); err != nil {
		t.Error(err)
	}
}

func TestControlAgentMovesNoFiles(t *testing.T) {
	a, _ := newApp(t, Options{})
	if _, err := a.UploadCommand(Caller{IdeaID: "i", AgentID: "c", Role: store.RoleControl}, "/a.log", false, ""); err == nil {
		t.Error("the control agent got an upload command")
	}
}
