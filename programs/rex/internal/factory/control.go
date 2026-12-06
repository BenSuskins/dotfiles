package factory

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

func DefaultRoot() (string, error) {
	if root := os.Getenv("REX_FACTORY_STATE"); root != "" {
		return filepath.Abs(root)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "rex-factory"), nil
}

func ControlSocket(root string) string {
	return filepath.Join(root, "control.sock")
}

func Serve(ctx context.Context, root string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("the Factory state directory must be private to the current user")
	}
	lock, err := os.OpenFile(filepath.Join(root, "service.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock Factory state directory: %w", err)
	}

	socket := ControlSocket(root)
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0o600); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	store, err := OpenStore(ctx, filepath.Join(root, "factory.sqlite"))
	if err != nil {
		return err
	}
	defer store.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	coordinator := &coordinator{store: store, lifetime: ctx, runtime: &codexRuntime{
		root: root, control: socket, executable: executable,
	}}
	schedulerDone := make(chan struct{})
	go func() {
		defer close(schedulerDone)
		coordinator.schedule(ctx)
	}()

	server := &http.Server{Handler: coordinator.handler(), ReadHeaderTimeout: 5 * time.Second}
	closed := context.AfterFunc(ctx, func() { _ = server.Close() })
	err = server.Serve(listener)
	cancel()
	closed()
	<-schedulerDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

type startRequest struct {
	Repository string
	Idea       string
}

type approvalRequest struct {
	Kind     DocumentKind
	Revision int
}

type agentReport struct {
	Kind   string     `json:"kind"`
	Body   string     `json:"body"`
	Checks [][]string `json:"checks,omitempty"`
}

func (coord *coordinator) handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /runs", func(response http.ResponseWriter, request *http.Request) {
		runs, err := coord.store.List(request.Context())
		for index := range runs {
			runs[index].ReportToken = ""
		}
		writeResponse(response, runs, err)
	})
	router.HandleFunc("GET /runs/{id}", func(response http.ResponseWriter, request *http.Request) {
		run, err := coord.store.Get(request.Context(), request.PathValue("id"))
		run.ReportToken = ""
		writeResponse(response, run, err)
	})
	router.HandleFunc("POST /runs", func(response http.ResponseWriter, request *http.Request) {
		var payload startRequest
		if !readRequest(response, request, &payload) {
			return
		}
		run, err := coord.createRun(request.Context(), payload.Repository, payload.Idea)
		run.ReportToken = ""
		writeResponse(response, run, err)
	})
	router.HandleFunc("POST /runs/{id}/approve", func(response http.ResponseWriter, request *http.Request) {
		var approval approvalRequest
		if !readRequest(response, request, &approval) {
			return
		}
		_, err := coord.store.Update(request.Context(), request.PathValue("id"), func(run *Run) error {
			return run.Approve(approval.Kind, approval.Revision)
		})
		writeResponse(response, nil, err)
	})
	router.HandleFunc("POST /runs/{id}/interview", func(response http.ResponseWriter, request *http.Request) {
		run, err := coord.store.Get(request.Context(), request.PathValue("id"))
		if err == nil {
			if run.Thread == "" || run.Stage != Design && run.Stage != Planning {
				err = errors.New("this run has no interview awaiting input")
			} else {
				err = coord.runtime.start(coord.lifetime, run)
			}
		}
		run.ReportToken = ""
		writeResponse(response, run, err)
	})
	router.HandleFunc("POST /runs/{id}/retry", func(response http.ResponseWriter, request *http.Request) {
		_, err := coord.store.Update(request.Context(), request.PathValue("id"), func(run *Run) error {
			if run.Blocker == "" || run.Stage == Complete {
				return ErrTransition
			}
			run.Blocker = ""
			run.RepairAttempts = 0
			return nil
		})
		writeResponse(response, nil, err)
	})
	router.HandleFunc("POST /runs/{id}/report", func(response http.ResponseWriter, request *http.Request) {
		var report agentReport
		if !readRequest(response, request, &report) {
			return
		}
		_, err := coord.store.Update(request.Context(), request.PathValue("id"), func(run *Run) error {
			if run.ReportToken == "" || subtle.ConstantTimeCompare([]byte(run.ReportToken), []byte(request.Header.Get("Factory-Report-Token"))) != 1 {
				return errors.New("invalid Factory report token")
			}
			return run.report(report)
		})
		writeResponse(response, nil, err)
	})
	return router
}

func readRequest(response http.ResponseWriter, request *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(response, request.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeResponse(response, nil, fmt.Errorf("invalid Factory request: %w", err))
		return false
	}
	return true
}

func writeResponse(response http.ResponseWriter, payload any, err error) {
	response.Header().Set("Content-Type", "application/json")
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrRunNotFound) {
			status = http.StatusNotFound
		}
		if errors.Is(err, ErrApproval) || errors.Is(err, ErrTransition) {
			status = http.StatusConflict
		}
		response.WriteHeader(status)
		payload = map[string]string{"error": err.Error()}
	}
	_ = json.NewEncoder(response).Encode(payload)
}

type Client struct {
	HTTP *http.Client
	root string
}

func NewClient(root string) Client {
	return Client{root: root, HTTP: clientAtSocket(ControlSocket(root))}
}

func clientAtSocket(socket string) *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			},
		},
	}
}

func (client Client) List(ctx context.Context) ([]Run, error) {
	var runs []Run
	err := client.call(ctx, http.MethodGet, "/runs", nil, &runs)
	return runs, err
}

func (client Client) Get(ctx context.Context, id string) (Run, error) {
	var run Run
	err := client.call(ctx, http.MethodGet, "/runs/"+id, nil, &run)
	return run, err
}

func (client Client) Start(ctx context.Context, repository, idea string) (Run, error) {
	var run Run
	err := client.call(ctx, http.MethodPost, "/runs", startRequest{repository, idea}, &run)
	return run, err
}

func (client Client) Approve(ctx context.Context, id string, kind DocumentKind, revision int) error {
	return client.call(ctx, http.MethodPost, "/runs/"+id+"/approve", approvalRequest{kind, revision}, nil)
}

func (client Client) Retry(ctx context.Context, id string) error {
	return client.call(ctx, http.MethodPost, "/runs/"+id+"/retry", nil, nil)
}

func (client Client) Interview(ctx context.Context, id string) (*exec.Cmd, error) {
	var run Run
	if err := client.call(ctx, http.MethodPost, "/runs/"+id+"/interview", nil, &run); err != nil {
		return nil, err
	}
	runtime := codexRuntime{root: client.root}
	return runtime.resume(run), nil
}

func (client Client) call(ctx context.Context, method, path string, payload, result any) error {
	return request(ctx, client.HTTP, method, path, "", payload, result)
}

func request(ctx context.Context, client *http.Client, method, path, token string, payload, result any) error {
	var body io.Reader
	if payload != nil {
		content, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(content)
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://factory"+path, body)
	if err != nil {
		return err
	}
	if token != "" {
		request.Header.Set("Factory-Report-Token", token)
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("connect to the Factory coordinator: %w", err)
	}
	defer response.Body.Close()
	decoder := json.NewDecoder(response.Body)
	if response.StatusCode != http.StatusOK {
		var failure struct{ Error string }
		if err := decoder.Decode(&failure); err != nil {
			return fmt.Errorf("Factory returned %s", response.Status)
		}
		return errors.New(failure.Error)
	}
	if result == nil {
		_, err := io.Copy(io.Discard, response.Body)
		return err
	}
	return decoder.Decode(result)
}
