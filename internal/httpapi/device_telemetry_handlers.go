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
	// Telemetry may include full contacts lists + thumbnail summaries; allow up to 4 MiB cleanly bounded.
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid telemetry payload")
		return
	}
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
		"device":    dev,
		"synced":    len(body.Telemetry),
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
		State   string `json:"state"`
		Receipt string `json:"receipt"`
	}
	if !decodeBoundedJSON(w, r, &body) {
		return
	}
	taskOwner, err := s.tasks.ResolveTaskOwnerForWorkspace(r.Context(), owner, true, taskID)
	if err != nil {
		s.writeTaskErr(w, err)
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

func (s *Server) handlePushSelfGallery(w http.ResponseWriter, r *http.Request, owner, device, role string) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024*1024)
	var body struct {
		DeviceID string                `json:"device_id"`
		Total    int                   `json:"total"`
		Items    []devices.GalleryItem `json:"items"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid gallery payload")
		return
	}
	devID := canonicalSelfDeviceID(body.DeviceID, device, role)
	if err := s.devices.SaveGalleryPage(r.Context(), owner, devID, body.Total, body.Items); err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device_id": devID, "saved": len(body.Items)})
}

func (s *Server) handleGetDeviceGallery(w http.ResponseWriter, r *http.Request, owner, _ string) {
	targetID := strings.TrimSpace(r.PathValue("id"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 30
	}
	page, err := s.devices.GetWorkspaceDeviceGallery(r.Context(), owner, targetID, offset, limit)
	if err != nil {
		s.writeDeviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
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
