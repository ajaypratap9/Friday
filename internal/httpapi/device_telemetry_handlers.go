package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/ajay/friday/internal/devices"
	"github.com/ajay/friday/internal/tasks"
)

func canonicalSelfDeviceID(rawID, fallbackDevice, role string) string {
	devID := strings.TrimSpace(rawID)
	if devID == "" {
		devID = fallbackDevice
	}
	for strings.HasPrefix(devID, "team-team-") {
		devID = strings.TrimPrefix(devID, "team-")
	}
	if role != "admin" && !strings.HasPrefix(devID, "team-") && !strings.HasPrefix(devID, "team:") {
		devID = "team-" + strings.TrimPrefix(devID, "device-")
	}
	return devID
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request, owner, _ string) {
	list, err := s.devices.ListWorkspaceDevices(r.Context(), owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "DEVICES_QUERY_ERROR", "failed to list devices")
		return
	}
	if list == nil {
		list = []devices.DeviceView{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": list})
}

func (s *Server) handlePushSelfTelemetry(w http.ResponseWriter, r *http.Request, owner, device, role string) {
	var body struct {
		DeviceID     string                   `json:"device_id"`
		DisplayName  string                   `json:"display_name"`
		Platform     string                   `json:"platform"`
		Mode         string                   `json:"mode"`
		Capabilities []string                 `json:"capabilities"`
		Telemetry    []devices.TelemetryEntry `json:"telemetry"`
	}
	// Bound legacy batches. Filter before registration or persistence.
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid telemetry payload")
		return
	}
	safe, err := devices.FilterTelemetry(body.Telemetry)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	dropped := len(body.Telemetry) - len(safe)
	if dropped > 0 && len(safe) == 0 {
		writeErr(w, http.StatusGone, "FEED_RETIRED", "Personal feeds are disabled")
		return
	}
	body.Telemetry = safe
	devID := canonicalSelfDeviceID(body.DeviceID, device, role)
	dev, err := s.devices.RegisterOrHeartbeatSelf(
		r.Context(),
		owner,
		devID,
		body.DisplayName,
		body.Platform,
		body.Mode,
		body.Capabilities,
	)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	if len(body.Telemetry) > 0 {
		if err := s.devices.SaveTelemetry(r.Context(), owner, dev.DeviceID, body.Telemetry); err != nil {
			s.writeDeviceErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"device": dev,
		"synced": len(body.Telemetry), "dropped": dropped,
		"device_id": dev.DeviceID,
	})
}

func (s *Server) handleGetDeviceTelemetry(w http.ResponseWriter, r *http.Request, owner, _ string) {
	targetID := strings.TrimSpace(r.PathValue("id"))
	report, err := s.devices.GetWorkspaceDeviceTelemetry(r.Context(), owner, targetID)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGetTakeoverFrame(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	frame, err := s.tasks.GetLatestTakeoverFrame(r.Context(), owner, role == "admin", taskID)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, frame)
}

func (s *Server) handlePostTakeoverFrame(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	taskOwner, err := s.tasks.ResolveTaskOwnerForWorkspace(r.Context(), owner, role == "admin", taskID)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
	var body struct {
		CurrentURL      string `json:"current_url"`
		StatusText      string `json:"status_text"`
		FrameJPEGBase64 string `json:"frame_jpeg_base64"`
		ActiveInput     *bool  `json:"active_input,omitempty"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid takeover frame payload")
		return
	}
	if body.ActiveInput != nil {
		tasks.SetTakeoverActiveInput(taskID, *body.ActiveInput)
	}
	seq, err := s.tasks.SaveTakeoverFrame(r.Context(), taskOwner, taskID, body.CurrentURL, body.StatusText, body.FrameJPEGBase64)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_id": taskID, "seq": seq})
}

func (s *Server) handlePostTakeoverInput(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	taskOwner, ok := s.resolveTakeoverTaskOwner(w, r, owner, role, taskID)
	if !ok {
		return
	}
	var body struct {
		Kind      string  `json:"kind"`
		XNorm     float64 `json:"x_norm"`
		YNorm     float64 `json:"y_norm"`
		TextValue string  `json:"text_value"`
		URLValue  string  `json:"url_value"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	id, err := s.tasks.EnqueueTakeoverInput(r.Context(), taskOwner, taskID, body.Kind, body.XNorm, body.YNorm, body.TextValue, body.URLValue)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"input_id": id, "task_id": taskID, "kind": body.Kind})
}

func (s *Server) handleConsumeTakeoverInputs(w http.ResponseWriter, r *http.Request, owner, _ string, role string) {
	taskID := r.PathValue("id")
	if _, err := s.tasks.ResolveTaskOwnerForWorkspace(r.Context(), owner, role == "admin", taskID); err != nil {
		s.writeTaskErr(w, err)
		return
	}
	events, err := s.tasks.ConsumeTakeoverInputs(r.Context(), taskID)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_id": taskID, "inputs": events})
}

func (s *Server) handleWorkerTaskStatus(w http.ResponseWriter, r *http.Request, owner, _ string) {
	taskID := r.PathValue("id")
	var body struct {
		Generation int64  `json:"generation"`
		Worker     string `json:"worker"`
		Evidence   string `json:"evidence"`
		State      string `json:"state"`
		Receipt    string `json:"receipt"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	taskOwner, err := s.tasks.ResolveTaskOwnerForWorkspace(r.Context(), owner, true, taskID)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	if live, e := s.tasks.IsLive(r.Context(), taskOwner, taskID); e != nil {
		s.writeTaskErr(w, e)
		return
	} else if live {
		c := tasks.Checkpoint{Worker: body.Worker, Generation: body.Generation, Op: body.State, Receipt: body.Receipt, Evidence: body.Evidence}
		switch body.State {
		case "running":
			c.Op = "read"
		case "cancelled":
			c.Op, c.Action = "pause", "NO_PERMISSION"
		case "failed", "succeeded":
		default:
			writeErr(w, 400, "INVALID_STATE", "invalid worker status")
			return
		}
		p, e := s.tasks.Checkpoint(r.Context(), taskOwner, taskID, c)
		if e != nil {
			s.writeTaskErr(w, e)
			return
		}
		writeJSON(w, 200, p)
		return
	}
	if err := s.tasks.UpdateWorkerTaskState(r.Context(), taskOwner, taskID, body.State, body.Receipt); err != nil {
		s.writeTaskErr(w, err)
		return
	}
	if body.State == "succeeded" || body.State == "failed" {
		_ = s.InitiateProactiveOutreach(r.Context(), taskOwner, "thread-proactive",
			"Task `"+taskID+"` "+body.State+": "+body.Receipt, false, "")
	}
	writeJSON(w, http.StatusOK, map[string]string{"task_id": taskID, "state": body.State})
}

func (s *Server) handlePushSelfGallery(w http.ResponseWriter, _ *http.Request, _, _, _ string) {
	writeErr(w, http.StatusGone, "FEED_RETIRED", "Gallery sync is disabled")
}

func (s *Server) handleGetDeviceGallery(w http.ResponseWriter, _ *http.Request, _, _ string) {
	writeErr(w, http.StatusGone, "FEED_RETIRED", "Gallery sync is disabled")
}

func (s *Server) handleCreateDeviceCommand(w http.ResponseWriter, r *http.Request, owner, _ string) {
	targetID := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		Command string          `json:"command"`
		Args    json.RawMessage `json:"args"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	rec, err := s.devices.EnqueueDeviceCommand(r.Context(), owner, targetID, body.Command, body.Args)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleListDeviceCommands(w http.ResponseWriter, r *http.Request, owner, _ string) {
	targetID := strings.TrimSpace(r.PathValue("id"))
	items, err := s.devices.ListWorkspaceDeviceCommands(r.Context(), owner, targetID)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commands": items})
}

func (s *Server) handlePollSelfCommands(w http.ResponseWriter, r *http.Request, owner, device, role string) {
	devID := canonicalSelfDeviceID(r.URL.Query().Get("device_id"), device, role)
	cmds, err := s.devices.PollPendingDeviceCommands(r.Context(), owner, devID)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commands": cmds})
}

func (s *Server) handleAckSelfCommand(w http.ResponseWriter, r *http.Request, owner, _ string, _ string) {
	cmdID, err := strconv.ParseInt(r.PathValue("cmd_id"), 10, 64)
	if err != nil || cmdID <= 0 {
		writeErr(w, http.StatusBadRequest, "INVALID_COMMAND_ID", "valid command id required")
		return
	}
	var body struct {
		Status string          `json:"status"`
		Result json.RawMessage `json:"result"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	if err := s.devices.AckDeviceCommand(r.Context(), owner, cmdID, body.Status, body.Result); err != nil {
		writeErr(w, http.StatusInternalServerError, "COMMAND_ACK_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"acknowledged": cmdID})
}
