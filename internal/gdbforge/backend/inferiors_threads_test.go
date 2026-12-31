package backend

import (
	"context"
	"strings"
	"testing"

	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

type groupQuerier struct{}

func (groupQuerier) Query(_ context.Context, cmd string) (string, error) {
	if strings.HasPrefix(cmd, "-data-evaluate") {
		return `^done,value="2"`, nil
	}
	return `^done,threads=[{id="2",target-id="Thread 2"}]`, nil
}

func TestCurrentInferiorThreads(t *testing.T) {
	all := []models.ThreadInfo{{ID: "1"}, {ID: "2", Current: true}}
	got := currentInferiorThreads(context.Background(), groupQuerier{}, all)
	if len(got) != 1 || got[0].ID != "2" || !got[0].Current {
		t.Fatalf("got %+v", got)
	}
}
