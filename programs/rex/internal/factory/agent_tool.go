package factory

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func (run *Run) report(report agentReport) error {
	if run.Stage == Complete || run.Blocker != "" || strings.TrimSpace(report.Body) == "" {
		return ErrTransition
	}
	switch report.Kind {
	case "question":
		if run.Stage != Design && run.Stage != Planning {
			return ErrTransition
		}
		run.Question = report.Body
	case "brief":
		return run.Submit(Brief, report.Body, nil)
	case "plan":
		return run.Submit(Plan, report.Body, report.Checks)
	case "scope_change":
		if run.Stage != Implement {
			return ErrTransition
		}
		return run.Reopen(Brief, report.Body)
	case "plan_change":
		if run.Stage != Implement {
			return ErrTransition
		}
		return run.Reopen(Plan, report.Body)
	case "blocked":
		run.Blocker = report.Body
	default:
		return errors.New("unknown Factory report kind")
	}
	return nil
}

func AgentTool(ctx context.Context, socket, id, token string, input io.Reader, output io.Writer) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	encoder := json.NewEncoder(output)
	client := clientAtSocket(socket)
	for scanner.Scan() {
		var message struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if err := json.Unmarshal(scanner.Bytes(), &message); err != nil {
			return fmt.Errorf("decode Factory tool request: %w", err)
		}
		if len(message.ID) == 0 {
			continue
		}
		result, err := toolResult(ctx, client, id, token, message.Method, message.Params)
		response := map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": result}
		if err != nil {
			delete(response, "result")
			response["error"] = map[string]any{"code": -32602, "message": err.Error()}
		}
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	return scanner.Err()
}

var reportTool = json.RawMessage(`{
	"name": "report",
	"description": "Report a pending question, document, scope or plan change, or blocker for this Factory run.",
	"inputSchema": {
		"type": "object",
		"properties": {
			"kind": {"type":"string","enum":["question","brief","plan","scope_change","plan_change","blocked"]},
			"body": {"type":"string"},
			"checks": {"type":"array","items":{"type":"array","items":{"type":"string"}}}
		},
		"required": ["kind","body"],
		"additionalProperties": false
	}
}`)

func toolResult(ctx context.Context, client *http.Client, id, token, method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var handshake struct{ ProtocolVersion string }
		if err := json.Unmarshal(params, &handshake); err != nil {
			return nil, err
		}
		return map[string]any{
			"protocolVersion": handshake.ProtocolVersion,
			"serverInfo":      map[string]string{"name": "rex-factory", "version": "0.1.0"},
			"capabilities":    map[string]any{"tools": map[string]bool{}},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": []json.RawMessage{reportTool}}, nil
	case "tools/call":
		var call struct {
			Name      string
			Arguments agentReport
		}
		if err := json.Unmarshal(params, &call); err != nil {
			return nil, err
		}
		if call.Name != "report" {
			return nil, errors.New("unknown Factory tool")
		}
		message := "Factory report saved"
		err := request(ctx, client, http.MethodPost, "/runs/"+id+"/report", token, call.Arguments, nil)
		if err != nil {
			message = err.Error()
		}
		return map[string]any{
			"isError": err != nil,
			"content": []map[string]string{{"type": "text", "text": message}},
		}, nil
	default:
		return nil, errors.New("unsupported Factory tool method")
	}
}
