package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ajay/friday/internal/chat"
	"github.com/ajay/friday/internal/tasks"
)

var repeatRequest = regexp.MustCompile(`(?i)\b([0-9]{3,4})\s*(?:px\s*)?(?:wala\s*)?(?:dobara|dubara|repeat|again)\b`)
var layoutRequest = regexp.MustCompile(`(?i)\b(overflow|responsive|viewport|layout)\b`)

// Public project aliases may be configured without changing intent routing.
func projectHome(prompt string) string {
	homes := map[string]string{"beunwrapd": "https://www.beunwrapd.in/"}
	if config := os.Getenv("FRIDAY_PROJECT_HOMES"); config != "" {
		homes = nil
		if json.Unmarshal([]byte(config), &homes) != nil {
			return ""
		}
	}
	result := ""
	for _, word := range strings.FieldsFunc(strings.ToLower(prompt), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') }) {
		if u := homes[word]; u != "" {
			if result != "" && result != u {
				return ""
			}
			result = u
		}
	}
	return result
}

func (s *Server) repeat(ctx context.Context, owner, thread, project, key, text, device, token string) (string, error) {
	if project == "" {
		project = "vision-agent"
	}
	m := repeatRequest.FindStringSubmatch(text)
	if m == nil || discussionOnly(text) {
		return "", tasks.ErrInvalidRequest
	}
	width, _ := strconv.Atoi(m[1])
	return s.tasks.RepeatWidth(ctx, owner, thread, project, key, width, device, token)
}

var nonAction = regexp.MustCompile(`(?i)(\b(mat|nahi|nahin|na)\s+(khol\w*|chala\w*|click|open|launch|start|kar[on]?\b)|\b(don['’]?t|do not|never|without)\s+(open\w*|launch\w*|click\w*|start\w*|run\w*)|\b(explain|what does|how (do|can|to)|kaise (khol\w*|kar\w*)|ka matlab|meaning of|translate)\b|^["'“‘].*["'”’][?.! ]*$)`)

var mentionedAction = regexp.MustCompile(`(?i)(["“‘'][^"”’'\n]*(kholo|open|launch|click|run)[^"”’'\n]*["”’']|\b(kholna|kholo|open|launch|click)\s+(mat|nahi|nahin)\b|\b(browser|brave|chrome)\s+(mat|nahi|nahin)\b)`)

func discussionOnly(prompt string) bool {
	return nonAction.MatchString(strings.TrimSpace(prompt)) || mentionedAction.MatchString(prompt)
}

type voiceKey struct{}
type turnKey struct{}
type voiceTurn struct{ Text, Thread, Device, Project, Snapshot string }

var errScope = errors.New("scope_denied: requested device permission unavailable")

func (s *Server) plan(ctx context.Context, owner, role string, scopes UserScopes, key, thread, project, route, goal, targetURL string, private bool) (tasks.CreateTaskResult, TaskLaunchRequest, error) {
	var zero tasks.CreateTaskResult
	desktop := route == "desktop"
	req := TaskLaunchRequest{Owner: owner, Role: role, Prompt: goal, Operation: "browser.vision_agent", Target: "cloud-worker-01", UseBrave: desktop}
	if desktop && (role != "admin" || !scopes.CanDesktopControl) || !desktop && !scopes.CanBrowserTask {
		return zero, req, errScope
	}
	if strings.TrimSpace(goal) == "" || discussionOnly(goal) {
		return zero, req, tasks.ErrInvalidRequest
	}
	if desktop {
		req.Operation, req.Target = "desktop.vision_agent", "desktop-linux"
	} else if role != "admin" {
		req.Operation = "browser.search"
	}
	if explicit := urlExtractor.FindString(goal); explicit != "" {
		targetURL = strings.TrimRight(explicit, ".,;:!?)}]")
	} else if layoutRequest.MatchString(goal) {
		if home := projectHome(goal); home != "" {
			targetURL = home
		}
	}
	if u, e := url.Parse(targetURL); e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil {
		req.URL = u.String()
	}
	if project == "" {
		project = "vision-agent"
	}
	payload, _ := json.Marshal(map[string]any{"prompt": goal, "url": req.URL, "role": role, "use_vision": true, "thread": thread, "private": private})
	in := tasks.CreateTaskInput{Owner: owner, RequestKey: key, Operation: req.Operation, Target: req.Target, Project: project, InputRevision: "v1", Payload: payload, StepName: "execute", TTLSeconds: 86400, Live: &tasks.LivePlan{Thread: thread, Goal: goal, Private: private}}
	if desktop {
		in.InitialState, in.InitialReason = "waiting_device", "NO_WORKER"
	}
	if ready, e := s.devices.CheckDispatchAvailability(ctx, owner, req.Target); e == nil {
		if ready.Available {
			in.InitialState, in.InitialReason = "", ""
		} else {
			if ready.Reason == "DEVICE_REVOKED" {
				return zero, req, errScope
			}
			in.InitialState, in.InitialReason = "waiting_device", ready.Reason
			if ready.Reason == "DEVICE_OFFLINE_OR_STALE" || ready.Reason == "DEVICE_DORMANT" {
				in.InitialReason = "NO_WORKER"
			}
		}
	}
	if err := s.store.EnsureOwner(ctx, owner, owner); err != nil {
		return zero, req, err
	}
	res, err := s.tasks.CreateTask(ctx, in)
	req.TaskID = res.TaskID
	if err == nil && !res.Deduplicated && s.taskLauncher != nil {
		s.taskLauncher(req)
	}
	return res, req, err
}

func (s *Server) LeaseLaunch(ctx context.Context, r TaskLaunchRequest) (*tasks.ClaimedStep, error) {
	return s.tasks.ClaimNextStep(ctx, tasks.ClaimInput{Owner: r.Owner, TaskID: r.TaskID, Worker: r.Target, Target: r.Target, LeaseSeconds: 120})
}
func (s *Server) LaunchFailed(ctx context.Context, l *tasks.ClaimedStep) {
	_, _ = s.tasks.Checkpoint(ctx, l.Owner, l.TaskID, tasks.Checkpoint{Generation: l.Generation, Worker: l.Worker, Op: "failed", Receipt: "Worker process unavailable"})
}
func (s *Server) RunContinuity(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.flushLive(ctx)
		}
	}
}
func (s *Server) flushLive(ctx context.Context) {
	_, _ = s.store.Writer().ExecContext(ctx, "DELETE FROM desk_references WHERE expires<=?", s.store.Clock().NowUnixMS())
	items, err := s.tasks.LiveQueue(ctx)
	if err != nil {
		return
	}
	for _, a := range items {
		if a.Report != "" {
			_, err := s.chatSvc.PostMessage(ctx, chat.PostMessageInput{Owner: a.Owner, ThreadID: a.Thread, ClientID: fmt.Sprintf("result-%s-%d-%s", a.ID, a.Generation, a.State), SenderDevice: "friday-ai", Body: fmt.Sprintf("Task %s · %s\n%s", a.ID, a.State, a.Report)})
			if err == nil {
				_ = s.tasks.AckReport(ctx, a)
			}
			continue
		}
		var p struct{ Role, Prompt, URL string }
		if json.Unmarshal([]byte(a.Payload), &p) == nil && s.taskLauncher != nil {
			if p.Prompt == "" {
				p.Prompt = a.Operation
			}
			s.taskLauncher(TaskLaunchRequest{Owner: a.Owner, Role: p.Role, TaskID: a.ID, Target: a.Target, Operation: a.Operation, Prompt: p.Prompt, URL: p.URL, UseBrave: strings.HasPrefix(a.Operation, "desktop.")})
		}
	}
}
func (s *Server) handleCheckpoint(w http.ResponseWriter, r *http.Request, owner, _ string) {
	var c tasks.Checkpoint
	if !decodeBoundedJSON(w, r, &c) {
		return
	}
	id := r.PathValue("id")
	o, err := s.tasks.ResolveTaskOwnerForWorkspace(r.Context(), owner, true, id)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	p, err := s.tasks.Checkpoint(r.Context(), o, id, c)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	// Full history is needed when joining a task. Hot-path acknowledgements stay small.
	if c.Op != "read" && c.Op != "measure" {
		p.History = nil
	}
	writeJSON(w, 200, p)
}
func (s *Server) handleResumeLive(w http.ResponseWriter, r *http.Request, owner, device, role string) {
	var c tasks.Checkpoint
	if !decodeBoundedJSON(w, r, &c) {
		return
	}
	view, e := s.tasks.GetTask(r.Context(), owner, r.PathValue("id"))
	if e != nil {
		s.writeTaskErr(w, e)
		return
	}
	sc := s.resolveCallerScopes(r, owner, device, role)
	if strings.HasPrefix(view.Operation, "desktop.") && (role != "admin" || !sc.CanDesktopControl) || strings.HasPrefix(view.Operation, "browser.") && !sc.CanBrowserTask {
		writeErr(w, 403, "SCOPE_FORBIDDEN", errScope.Error())
		return
	}
	p, err := s.tasks.ResumeLive(r.Context(), owner, r.PathValue("id"), c)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}
