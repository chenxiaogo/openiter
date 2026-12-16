package handler

import (
	"crypto/x509"
	"net/http"
	"net/url"
	"os"
	"slices"

	"openiter/internal/model"

	"github.com/gorilla/websocket"
)

var agentUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 8192,
}

func (a *Handler) agentConnect(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if user.Name == "" {
		fail(w, 401, "代理需要登录")
		return
	}
	deviceID := r.URL.Query().Get("deviceId")
	if deviceID == "" {
		deviceID = r.URL.Query().Get("token")
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		name = deviceID
	}
	if deviceID == "" || !ValidID.MatchString(deviceID) {
		fail(w, 400, "代理 ID 无效")
		return
	}
	if os.Getenv("OPENITER_DEVICE_CA_FILE") != "" {
		if r.TLS == nil || !deviceCertificateMatches(r.TLS.VerifiedChains, user.Name, deviceID) {
			fail(w, 403, "缺少绑定到当前账号和设备的客户端证书")
			return
		}
	}
	if !websocket.IsWebSocketUpgrade(r) {
		fail(w, 400, "设备连接需要 WebSocket 升级")
		return
	}
	if err := a.RememberDevice(user, deviceID, name); err != nil {
		fail(w, 409, err.Error())
		return
	}
	conn, err := agentUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	AgentHub.Register(deviceID, name, user.Name, user.Space, conn)
	go a.DrainExportQueue(user, deviceID)
}

func deviceCertificateMatches(chains [][]*x509.Certificate, username, deviceID string) bool {
	want := "spiffe://openiter/device/" + url.PathEscape(username) + "/" + url.PathEscape(deviceID)
	for _, chain := range chains {
		if len(chain) > 0 && slices.ContainsFunc(chain[0].URIs, func(uri *url.URL) bool { return uri.String() == want }) {
			return true
		}
	}
	return false
}

func (a *Handler) agentDevices(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	devices := AgentHub.List(user.Name, user.Space)
	if r.URL.Query().Get("includeOffline") == "1" {
		data, err := a.Data()
		if err != nil {
			fail(w, 500, "读取设备清单失败")
			return
		}
		for _, saved := range data.KnownDevices {
			if saved.User == user.Name && saved.Space == user.Space && !slices.ContainsFunc(devices, func(device model.AgentDevice) bool { return device.ID == saved.ID }) {
				saved.Online = false
				devices = append(devices, saved)
			}
		}
	}
	send(w, 200, devices)
}

func (a *Handler) agentExec(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	var req struct {
		DeviceID string `json:"deviceId"`
		Command  string `json:"command"`
		WorkDir  string `json:"workDir"`
		Timeout  int    `json:"timeout"`
	}
	if !read(w, r, &req) {
		return
	}
	output, exitCode, duration, err := AgentHub.AgentExec(actor(r), req.DeviceID, req.Command, req.WorkDir, req.Timeout)
	if err != nil && exitCode < 0 {
		fail(w, 502, err.Error())
		return
	}
	a.Audit(actor(r).Name, "agent.exec", req.DeviceID, "", req.Command, r.Context())
	send(w, 200, map[string]any{
		"deviceId": req.DeviceID, "output": output, "exitCode": exitCode,
		"durationMs": duration, "error": errMsg(err),
	})
}

func errMsg(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
