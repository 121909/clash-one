package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mihomo-verge/internal/store"
	"mihomo-verge/internal/warp"
)

func (s *Server) handleWarpStatus(w http.ResponseWriter, _ *http.Request) {
	if s.warp == nil {
		writeJSON(w, http.StatusOK, warp.Status{})
		return
	}
	writeJSON(w, http.StatusOK, s.warp.PublicStatus())
}

func (s *Server) handleWarpEnable(w http.ResponseWriter, r *http.Request) {
	if s.warp == nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "WARP 存储不可用"})
		return
	}
	if !s.warpMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "WARP 操作正在进行，请稍后重试"})
		return
	}
	defer s.warpMu.Unlock()
	old := s.warp.Snapshot()
	device := old.Device
	newRegistration := false
	if device == nil {
		identity, err := s.registerWarp(r.Context(), "Clash One WARP")
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": safeWarpRegistrationError(err)})
			return
		}
		device = warpDeviceFromIdentity(identity, "Clash One WARP")
		newRegistration = true
	}
	if err := s.applyWarpEnable(r.Context(), old, device, newRegistration); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.warp.PublicStatus(), "message": "WARP 已启用"})
}

func (s *Server) handleWarpReEnroll(w http.ResponseWriter, r *http.Request) {
	if s.warp == nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "WARP 存储不可用"})
		return
	}
	if !s.warpMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "WARP 操作正在进行，请稍后重试"})
		return
	}
	defer s.warpMu.Unlock()
	old := s.warp.Snapshot()
	identity, err := s.registerWarp(r.Context(), "Clash One WARP")
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": safeWarpRegistrationError(err)})
		return
	}
	if err := s.applyWarpEnable(r.Context(), old, warpDeviceFromIdentity(identity, "Clash One WARP"), true); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.warp.PublicStatus(), "message": "WARP 已重新注册"})
}

func (s *Server) applyWarpEnable(ctx context.Context, old warp.State, device *warp.Device, newRegistration bool) error {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	next := warp.State{Enabled: true, Device: cloneWarpDevice(device)}
	activeProfile, active := s.activeProfile()
	apply := func(state warp.State) error {
		data, err := s.generateConfigForState(activeProfile, s.store.GetSettings(), state)
		if err != nil {
			return err
		}
		return s.applyConfig(ctx, data, active, func() error { return nil })
	}
	if err := apply(next); err != nil {
		return errors.New("WARP 配置应用失败")
	}
	selected := cloneWarpDevice(device)
	delay, err := s.probeWarp(ctx, selected)
	if err != nil {
		h2 := cloneWarpDevice(device)
		h2.Network, h2.Server, h2.Port = "h2", warp.DefaultH2Host, warp.DefaultH2Port
		if apply(warp.State{Enabled: true, Device: h2}) == nil {
			if d, probeErr := s.probeWarp(ctx, h2); probeErr == nil {
				delay, err, selected = d, nil, h2
			}
		}
	}
	if err != nil {
		_ = apply(old)
		if newRegistration && old.Device == nil {
			failed := cloneWarpDevice(device)
			failed.LastError = "WARP 出口探测失败，请稍后重试"
			failed.LastTestAt = time.Now().UTC()
			_ = s.warp.Save(warp.State{Enabled: false, Device: failed})
		}
		return fmt.Errorf("WARP 出口探测失败")
	}
	selected.LastTestAt = time.Now().UTC()
	selected.LastDelayMs = delay
	selected.LastError = ""
	if err := s.warp.Save(warp.State{Enabled: true, Device: selected}); err != nil {
		_ = apply(old)
		return fmt.Errorf("保存 WARP 设备失败")
	}
	return nil
}

func (s *Server) handleWarpDisable(w http.ResponseWriter, r *http.Request) {
	if s.warp == nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "WARP 存储不可用"})
		return
	}
	s.warpMu.Lock()
	defer s.warpMu.Unlock()
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	old := s.warp.Snapshot()
	profile, active := s.activeProfile()
	data, err := s.generateConfigForState(profile, s.store.GetSettings(), warp.State{Enabled: false, Device: old.Device})
	if err == nil {
		err = s.applyConfig(r.Context(), data, active, func() error { return nil })
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err = s.warp.SetEnabled(false); err != nil {
		if rollback, rollbackErr := s.generateConfigForState(profile, s.store.GetSettings(), old); rollbackErr == nil {
			_ = s.applyConfig(r.Context(), rollback, active, func() error { return nil })
		}
		writeJSON(w, 500, map[string]any{"ok": false, "error": "保存 WARP 状态失败"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "status": s.warp.PublicStatus(), "message": "WARP 已停用"})
}

func (s *Server) handleWarpDelete(w http.ResponseWriter, r *http.Request) {
	if s.warp == nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "WARP 存储不可用"})
		return
	}
	s.warpMu.Lock()
	defer s.warpMu.Unlock()
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	old := s.warp.Snapshot()
	profile, active := s.activeProfile()
	data, err := s.generateConfigForState(profile, s.store.GetSettings(), warp.State{})
	if err == nil {
		err = s.applyConfig(r.Context(), data, active, func() error { return nil })
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err = s.warp.Delete(); err != nil {
		_ = s.warp.Save(old)
		if rollback, rollbackErr := s.generateConfigForState(profile, s.store.GetSettings(), old); rollbackErr == nil {
			_ = s.applyConfig(r.Context(), rollback, active, func() error { return nil })
		}
		writeJSON(w, 500, map[string]any{"ok": false, "error": "删除 WARP 设备失败"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "status": s.warp.PublicStatus(), "message": "WARP 设备已删除"})
}

func (s *Server) handleWarpTest(w http.ResponseWriter, r *http.Request) {
	if s.warp == nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "WARP 存储不可用"})
		return
	}
	s.warpMu.Lock()
	defer s.warpMu.Unlock()
	state := s.warp.Snapshot()
	if !state.Enabled || state.Device == nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "WARP 尚未启用"})
		return
	}
	delay, err := s.probeWarp(r.Context(), state.Device)
	if err != nil {
		if updateErr := s.warp.UpdateDevice(func(d *warp.Device) { d.LastTestAt = time.Now().UTC(); d.LastError = "WARP 出口探测失败" }); updateErr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "保存 WARP 测速状态失败"})
			return
		}
		writeJSON(w, 502, map[string]any{"ok": false, "error": "WARP 出口探测失败"})
		return
	}
	if updateErr := s.warp.UpdateDevice(func(d *warp.Device) { d.LastTestAt = time.Now().UTC(); d.LastDelayMs = delay; d.LastError = "" }); updateErr != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "保存 WARP 测速状态失败"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "status": s.warp.PublicStatus()})
}

func (s *Server) activeProfile() (*store.Profile, bool) {
	profiles, id := s.store.ListProfiles()
	for i := range profiles {
		if profiles[i].ID == id {
			return &profiles[i], true
		}
	}
	return nil, true
}

func cloneWarpDevice(in *warp.Device) *warp.Device {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func safeWarpRegistrationError(err error) string {
	var status *warp.StatusError
	if errors.As(err, &status) {
		return status.Reason
	}
	return "Cloudflare WARP 注册失败"
}

func (s *Server) defaultProbeWarp(ctx context.Context, device *warp.Device) (int64, error) {
	if device == nil {
		return 0, errors.New("WARP 设备不存在")
	}
	controller := s.mihomo.ControllerAddr()
	if !strings.Contains(controller, "://") {
		controller = "http://" + controller
	}
	endpoint := strings.TrimRight(controller, "/") + "/proxies/" + url.PathEscape("🛡️ WARP") + "/delay?" + url.Values{"url": {"https://1.1.1.1/cdn-cgi/trace"}, "timeout": {"8000"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, errors.New("WARP 探测请求创建失败")
	}
	if secret := s.store.GetSettings().ControllerSecret; secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := &http.Client{Timeout: 8 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return 0, errors.New("WARP 探测请求失败")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return 0, fmt.Errorf("WARP 探测失败 (HTTP %d)", res.StatusCode)
	}
	var body struct {
		Delay int64 `json:"delay"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || body.Delay <= 0 {
		return 0, errors.New("WARP 探测响应无效")
	}
	return body.Delay, nil
}
