package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/ajay/friday/internal/devices"
)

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
	// Telemetry may include thumbnail summaries; allow up to 2 MiB cleanly bounded.
	r.Body = http.MaxBytesReader(w, r.Body, 2*1024*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid telemetry payload")
		return
	}
	devID := strings.TrimSpace(body.DeviceID)
	if devID == "" {
		devID = device
	}
	if role != "admin" && !strings.HasPrefix(devID, "team:") {
		devID = "team-" + strings.TrimPrefix(devID, "device-")
	}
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
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_JSON", "invalid takeover frame payload")
		return
	}
	seq, err := s.tasks.SaveTakeoverFrame(r.Context(), taskOwner, taskID, body.CurrentURL, body.StatusText, body.FrameJPEGBase64)
	if err != nil {
		s.writeTaskErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_id": taskID, "seq": seq})
}

func (s *Server) handlePostTakeoverInput(w http.ResponseWriter, r *http.Request, owner, _ string) {
	taskID := r.PathValue("id")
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
	id, err := s.tasks.EnqueueTakeoverInput(r.Context(), owner, taskID, body.Kind, body.XNorm, body.YNorm, body.TextValue, body.URLValue)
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
	writeJSON(w, http.StatusOK, map[string]string{"task_id": taskID, "state": body.State})
}
