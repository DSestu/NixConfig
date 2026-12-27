package t3

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func fake(file string, err error) Client {
	return Client{Run: func(context.Context, string, string, ...string) ([]byte, error) {
		if err != nil {
			return nil, err
		}
		return os.ReadFile(file)
	}}
}

func TestList(t *testing.T) {
	got, err := fake("testdata/list.json", nil).List(context.Background(), "/repo")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d threads, err %v", len(got), err)
	}
	if got[0].ProviderInstanceID != "claudeAgent" || got[0].ParentThreadID != "" {
		t.Errorf("first: %+v", got[0])
	}
	// Missing fields stay empty, meaning unknown.
	if got[1].Model != "" || got[1].Link != "" || got[1].ParentThreadID != "thread-a" || !got[1].Settled {
		t.Errorf("second: %+v", got[1])
	}
}

func TestShowNullWorktree(t *testing.T) {
	got, err := fake("testdata/show.json", nil).Show(context.Background(), "thread-a", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got.WorktreePath != "" || got.PendingRequestCount != 1 || len(got.Messages) != 2 || got.Messages[1].Role != "assistant" {
		t.Errorf("%+v", got)
	}
}

func TestBadOutput(t *testing.T) {
	for _, s := range []string{"No T3 Code project matches '/x'.", `{}`, ""} {
		if _, err := decodeList([]byte(s)); err == nil {
			t.Errorf("list %q: no error", s)
		}
		if _, err := decodeShow([]byte(s)); err == nil {
			t.Errorf("show %q: no error", s)
		}
	}
}

func TestServerDown(t *testing.T) {
	down := fake("", errors.New("connection refused"))
	if _, err := down.List(context.Background(), "/repo"); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("list: %v", err)
	}
	if _, err := down.Show(context.Background(), "x", 1); err == nil {
		t.Error("show: no error")
	}
}

func TestExecPlainTextError(t *testing.T) {
	_, err := Exec(context.Background(), "", "sh", "-c", "echo No project matches; exit 1")
	if err == nil || err.Error() != "No project matches" {
		t.Errorf("got %v", err)
	}
}
