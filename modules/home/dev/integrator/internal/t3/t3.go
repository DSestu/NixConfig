// Package t3 reads threads through the t3 CLI. Everything but Exec is pure.
package t3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Runner runs a command in dir and returns its stdout.
type Runner func(ctx context.Context, dir, name string, args ...string) ([]byte, error)

const timeout = 15 * time.Second

// Exec is the real Runner. The CLI reports errors as plain text with exit code 1.
func Exec(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, &stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return nil, errors.New(firstLine(msg))
	}
	return stdout.Bytes(), nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}

// Thread is one row of `t3 thread list --json`.
type Thread struct {
	ThreadID            string `json:"threadId"`
	Title               string `json:"title"`
	Link                string `json:"link"`
	Status              string `json:"status"`
	CreatedAt           string `json:"createdAt"`
	UpdatedAt           string `json:"updatedAt"`
	WaitingForInput     bool   `json:"waitingForInput"`
	Settled             bool   `json:"settled"`
	ProviderInstanceID  string `json:"providerInstanceId"`
	Model               string `json:"model"`
	ParentThreadID      string `json:"parentThreadId"`
	BlockedOnThreadWait bool   `json:"blockedOnThreadWait"`
}

// Message is one entry of a thread, oldest first. Role is "user" or "assistant".
type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Detail is what only `t3 thread show --json` knows.
type Detail struct {
	// WorktreePath is empty for a thread working in the main checkout.
	WorktreePath        string    `json:"worktreePath"`
	Branch              string    `json:"branch"`
	PendingRequestCount int       `json:"pendingRequestCount"`
	Archived            bool      `json:"archived"`
	Messages            []Message `json:"-"`
}

// Client calls the t3 CLI.
type Client struct{ Run Runner }

// List returns the project's threads, subagent threads included when the CLI lists them.
func (c Client) List(ctx context.Context, project string) ([]Thread, error) {
	out, err := c.Run(ctx, project, "t3", "thread", "list", "--json", "--project", project)
	if err != nil {
		return nil, fmt.Errorf("t3 thread list: %w", err)
	}
	return decodeList(out)
}

// Show returns a thread's state and its latest messages.
func (c Client) Show(ctx context.Context, id string, messages int) (Detail, error) {
	out, err := c.Run(ctx, "", "t3", "thread", "show", id, "--json", "--messages", strconv.Itoa(messages))
	if err != nil {
		return Detail{}, fmt.Errorf("t3 thread show: %w", err)
	}
	return decodeShow(out)
}

// Send posts a message to a thread: a busy one gets it as its next turn. Never send to a
// thread waiting on a question, which would take the message as the answer.
func (c Client) Send(ctx context.Context, id, message string) error {
	_, err := c.Run(ctx, "", "t3", "thread", "send", id, message, "--json")
	return err
}

func decodeList(b []byte) ([]Thread, error) {
	var rows []Thread
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("t3 thread list: unexpected output %q", firstLine(string(b)))
	}
	out := rows[:0]
	for _, r := range rows {
		if r.ThreadID != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

func decodeShow(b []byte) (Detail, error) {
	var v struct {
		Thread   *Detail   `json:"thread"`
		Messages []Message `json:"messages"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Thread == nil {
		return Detail{}, fmt.Errorf("t3 thread show: unexpected output %q", firstLine(string(b)))
	}
	v.Thread.Messages = v.Messages
	return *v.Thread, nil
}
