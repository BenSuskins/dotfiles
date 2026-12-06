package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

type codexRuntime struct {
	root       string
	control    string
	executable string
	startup    sync.Mutex
}

func (runtime *codexRuntime) socket(run Run) string {
	return filepath.Join(runtime.root, run.ID+".sock")
}

func (runtime *codexRuntime) resume(run Run) *exec.Cmd {
	return exec.Command("codex", "resume", "--remote", "unix://"+runtime.socket(run), "-C", run.Worktree, run.Thread)
}

func (runtime *codexRuntime) start(ctx context.Context, run Run) error {
	runtime.startup.Lock()
	defer runtime.startup.Unlock()
	if connection, err := dialCodex(ctx, runtime.socket(run)); err == nil {
		return connection.Close()
	}

	socket := runtime.socket(run)
	toolArgs, err := json.Marshal([]string{"agent-tool", runtime.control, run.ID, run.ReportToken})
	if err != nil {
		return err
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	command := exec.CommandContext(ctx, "codex", "app-server",
		"-c", `sandbox_mode="read-only"`,
		"-c", `approval_policy="never"`,
		"-c", "mcp_servers.rex_factory.command="+fmt.Sprintf("%q", runtime.executable),
		"-c", "mcp_servers.rex_factory.args="+string(toolArgs),
		"-c", `mcp_servers.rex_factory.tools.report.approval_mode="approve"`,
		"--listen", "unix://"+socket,
	)
	command.Dir = run.Worktree
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		return fmt.Errorf("start Codex App Server: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()

	timeout, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-exited:
			return fmt.Errorf("Codex App Server stopped: %v", err)
		case <-timeout.Done():
			_ = command.Process.Kill()
			return fmt.Errorf("wait for Codex App Server: %w", timeout.Err())
		case <-ticker.C:
			client, err := dialCodex(timeout, socket)
			if err == nil {
				return client.Close()
			}
		}
	}
}

type codexReply struct {
	ID     json.RawMessage
	Method string
	Result json.RawMessage
	Params json.RawMessage
	Error  *struct {
		Message string
	}
}

type codexClient struct {
	connection *websocket.Conn
	request    int
}

func dialCodex(ctx context.Context, socket string) (*codexClient, error) {
	connection, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	_ = connection.SetDeadline(time.Now().Add(2 * time.Second))
	config := &websocket.Config{
		Location: &url.URL{Scheme: "ws", Host: "localhost", Path: "/"},
		Origin:   &url.URL{Scheme: "http", Host: "localhost"},
		Version:  websocket.ProtocolVersionHybi13,
	}
	webSocket, err := websocket.NewClient(config, connection)
	if err != nil {
		_ = connection.Close()
		return nil, err
	}
	_ = connection.SetDeadline(time.Time{})
	webSocket.MaxPayloadBytes = 16 << 20
	return &codexClient{connection: webSocket}, nil
}

func (client *codexClient) Close() error {
	return client.connection.Close()
}

func (client *codexClient) call(method string, params, result any) error {
	client.request++
	if err := websocket.JSON.Send(client.connection, map[string]any{
		"jsonrpc": "2.0", "id": client.request, "method": method, "params": params,
	}); err != nil {
		return err
	}
	for {
		reply, err := client.read()
		if err != nil {
			return err
		}
		var id int
		if json.Unmarshal(reply.ID, &id) == nil && id == client.request && reply.Method == "" {
			if reply.Error != nil {
				return fmt.Errorf("%s: %s", method, reply.Error.Message)
			}
			if result == nil {
				return nil
			}
			return json.Unmarshal(reply.Result, result)
		}
	}
}

func (client *codexClient) read() (codexReply, error) {
	var reply codexReply
	if err := websocket.JSON.Receive(client.connection, &reply); err != nil {
		return codexReply{}, err
	}
	if reply.Method != "" && len(reply.ID) != 0 {
		var result any = map[string]string{"decision": "decline"}
		switch reply.Method {
		case "item/tool/requestUserInput":
			result = map[string]any{"answers": map[string]any{}}
		case "mcpServer/elicitation/request":
			result = map[string]string{"action": "decline"}
		}
		if err := websocket.JSON.Send(client.connection, map[string]any{
			"jsonrpc": "2.0", "id": reply.ID, "result": result,
		}); err != nil {
			return codexReply{}, err
		}
	}
	return reply, nil
}

func (runtime *codexRuntime) turn(ctx context.Context, run Run, prompt string, write bool, attached func(string) error) (string, error) {
	client, err := dialCodex(ctx, runtime.socket(run))
	if err != nil {
		return "", err
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stop()

	if err := client.call("initialize", map[string]any{"clientInfo": map[string]string{
		"name": "rex-factory", "version": "0.1.0",
	}}, nil); err != nil {
		return "", err
	}
	if err := websocket.JSON.Send(client.connection, map[string]any{"jsonrpc": "2.0", "method": "initialized"}); err != nil {
		return "", err
	}

	var thread struct {
		Thread struct{ ID string }
	}
	params := map[string]any{"cwd": run.Worktree, "sandbox": "read-only", "approvalPolicy": "never",
		"developerInstructions": reportInstruction}
	method := "thread/start"
	if run.Thread != "" {
		method = "thread/resume"
		params["threadId"] = run.Thread
		params["excludeTurns"] = true
	}
	if err := client.call(method, params, &thread); err != nil {
		return "", err
	}
	if err := attached(thread.Thread.ID); err != nil {
		return "", err
	}

	params = map[string]any{
		"threadId": thread.Thread.ID, "cwd": run.Worktree,
		"input": []map[string]string{{"type": "text", "text": prompt}},
	}
	if write {
		params["sandboxPolicy"] = map[string]any{
			"type": "workspaceWrite", "writableRoots": []string{run.Worktree},
			"readOnlyAccess": map[string]string{"type": "fullAccess"},
			"networkAccess":  false, "excludeTmpdirEnvVar": true, "excludeSlashTmp": true,
		}
	}
	var started struct {
		Turn struct{ ID string }
	}
	if err := client.call("turn/start", params, &started); err != nil {
		return "", err
	}

	var answer string
	for {
		reply, err := client.read()
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if errors.Is(err, io.EOF) {
				return "", errors.New("Codex disconnected during a turn")
			}
			return "", err
		}
		if reply.Method != "item/completed" && reply.Method != "turn/completed" {
			continue
		}
		var event struct {
			ThreadID string
			TurnID   string
			Item     struct{ Type, Text string }
			Turn     struct {
				ID, Status string
				Error      *struct{ Message string }
			}
		}
		if err := json.Unmarshal(reply.Params, &event); err != nil {
			return "", err
		}
		if event.ThreadID != thread.Thread.ID {
			continue
		}
		if event.TurnID == started.Turn.ID && event.Item.Type == "agentMessage" {
			answer = event.Item.Text
		}
		if event.Turn.ID == started.Turn.ID {
			if event.Turn.Status == "completed" {
				return strings.TrimSpace(answer), nil
			}
			if event.Turn.Error != nil {
				return "", errors.New(event.Turn.Error.Message)
			}
			return "", fmt.Errorf("Codex turn %s", event.Turn.Status)
		}
	}
}
