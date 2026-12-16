package service

import (
	"errors"
	"slices"
	"time"

	"openiter/internal/model"
)

func (a *Service) RememberDevice(user model.User, deviceID, name string) error {
	return a.Update(func(data *Data) error {
		device := data.KnownDevices[deviceID]
		if device.ID != "" && (device.User != user.Name || device.Space != user.Space) {
			return errors.New("设备 ID 已绑定其他账号")
		}
		now := time.Now().UTC()
		data.KnownDevices[deviceID] = model.AgentDevice{ID: deviceID, Name: name, User: user.Name, Space: user.Space, ConnectedAt: now, LastSeen: now}
		return nil
	})
}

func (a *Service) QueueExport(user model.User, deviceID, scope, projectDir string, protect bool, bundle model.ExportBundle) (model.ConfigDispatch, error) {
	files := slices.DeleteFunc(slices.Clone(bundle.Files), func(file model.ExportFile) bool { return file.Path == "OPENITER-README.md" })
	job := model.ConfigDispatch{ID: id(), DeviceID: deviceID, Owner: user.Name, Space: user.Space, Target: bundle.Target, Scope: scope, ProjectDir: projectDir, Status: "queued", Protect: protect, Files: files, Created: time.Now().UTC()}
	err := a.Update(func(data *Data) error {
		device, exists := data.KnownDevices[deviceID]
		if !exists || device.User != user.Name || device.Space != user.Space {
			return errors.New("设备须先用当前账号连接平台")
		}
		pending := 0
		for _, previous := range data.ExportQueue {
			if previous.DeviceID != deviceID || (previous.Status != "queued" && previous.Status != "running") {
				continue
			}
			pending++
			if previous.Target == job.Target && previous.Scope == scope && previous.ProjectDir == projectDir && previous.Protect == protect && slices.Equal(previous.Files, files) {
				job = previous
				return ErrIdle
			}
		}
		if pending >= 20 {
			return errors.New("设备待下发队列已满")
		}
		data.ExportQueue[job.ID] = job
		return nil
	})
	job.Files = nil
	if errors.Is(err, ErrIdle) {
		err = nil
	}
	return job, err
}

func (a *Service) CancelExport(user model.User, id string) error {
	data, err := a.Data()
	if err != nil {
		return err
	}
	job := data.ExportQueue[id]
	if job.ID == "" || job.Owner != user.Name || job.Space != user.Space {
		return errors.New("找不到下发记录")
	}
	if _, busy := a.exportSync.LoadOrStore(job.DeviceID, struct{}{}); busy {
		return errors.New("设备正在处理配置，请稍后重试")
	}
	defer a.exportSync.Delete(job.DeviceID)
	return a.Update(func(data *Data) error {
		job := data.ExportQueue[id]
		switch {
		case job.Status == "queued":
			job.Status = "cancelled"
		case job.Status == "applied" && job.Protect:
		default:
			return errors.New("该记录无法取消")
		}
		job.Protect, job.Files, job.Error = false, nil, ""
		data.ExportQueue[id] = job
		return nil
	})
}

func (a *Service) DrainExportQueue(user model.User, deviceID string) {
	if _, busy := a.exportSync.LoadOrStore(deviceID, struct{}{}); busy {
		return
	}
	defer a.exportSync.Delete(deviceID)
	for {
		if !slices.ContainsFunc(AgentHub.List(user.Name, user.Space), func(device model.AgentDevice) bool { return device.ID == deviceID }) {
			return
		}
		var job model.ConfigDispatch
		err := a.Update(func(data *Data) error {
			for _, candidate := range data.ExportQueue {
				if candidate.DeviceID != deviceID || candidate.Owner != user.Name || candidate.Space != user.Space {
					continue
				}
				if candidate.Status == "running" {
					return ErrIdle
				}
				if candidate.Status == "queued" && (job.ID == "" || candidate.Created.Before(job.Created)) {
					job = candidate
				}
			}
			if job.ID == "" {
				return ErrIdle
			}
			job.Status = "running"
			data.ExportQueue[job.ID] = job
			return nil
		})
		if err != nil {
			if errors.Is(err, ErrIdle) && a.Permissions.Has(user, "integration:edit") {
				a.restoreManagedExports(user, deviceID)
			}
			return
		}
		if a.Permissions.Has(user, "integration:edit") {
			job.Installed, err = AgentHub.AgentInstall(user, deviceID, job.Target, job.Scope, job.ProjectDir, job.Files)
		} else {
			err = errors.New("账号已失去下发权限")
		}
		job.Status, job.Error = "applied", ""
		if err != nil {
			job.Status, job.Error = "failed", err.Error()
			if errors.Is(err, ErrAgentOffline) {
				job.Status = "queued"
			}
		}
		if err := a.Update(func(data *Data) error {
			if job.Status == "applied" {
				replaced := make(map[string]bool, len(job.Files))
				for _, file := range job.Files {
					replaced[installRelPath(job.Target, job.Scope, file.Path)] = true
				}
				for key, older := range data.ExportQueue {
					if older.Status != "applied" || !older.Protect || older.DeviceID != deviceID || older.Scope != job.Scope || older.ProjectDir != job.ProjectDir {
						continue
					}
					older.Files = slices.DeleteFunc(older.Files, func(file model.ExportFile) bool {
						return replaced[installRelPath(older.Target, older.Scope, file.Path)]
					})
					older.Protect = len(older.Files) > 0
					data.ExportQueue[key] = older
				}
			}
			if job.Status != "queued" && (job.Status != "applied" || !job.Protect) {
				job.Files = nil
			}
			data.ExportQueue[job.ID] = job
			return nil
		}); err != nil || job.Status == "queued" {
			return
		}
		a.Audit(user.Name, "export.queue."+job.Status, job.ID, job.Error, user.Space)
	}
}

func (a *Service) restoreManagedExports(user model.User, deviceID string) {
	data, err := a.Data()
	if err != nil {
		return
	}
	for _, job := range data.ExportQueue {
		if job.Status != "applied" || !job.Protect || job.DeviceID != deviceID || job.Owner != user.Name || job.Space != user.Space {
			continue
		}
		installed, err := AgentHub.AgentInstall(user, deviceID, job.Target, job.Scope, job.ProjectDir, job.Files)
		if errors.Is(err, ErrAgentOffline) {
			return
		}
		changed := slices.ContainsFunc(installed, func(file model.InstalledFile) bool { return file.Status != "unchanged" })
		message := ""
		if err != nil {
			message = err.Error()
		}
		if !changed && message == job.Error {
			continue
		}
		job.Error = message
		if changed {
			now := time.Now().UTC()
			job.RestoredAt = &now
		}
		if a.Update(func(data *Data) error { data.ExportQueue[job.ID] = job; return nil }) == nil {
			a.Audit(user.Name, "export.drift", job.ID, message, user.Space)
		}
	}
}

func (a *Service) RetryOnlineExports() {
	data, err := a.Data()
	if err != nil {
		return
	}
	pending := map[string]bool{}
	for _, job := range data.ExportQueue {
		if job.Status == "queued" || (job.Status == "applied" && job.Protect) {
			pending[job.DeviceID] = true
		}
	}
	for _, device := range AgentHub.List("", "") {
		if !pending[device.ID] {
			continue
		}
		user := a.Users[device.User]
		if a.Demo {
			for _, role := range model.Roles {
				if device.User == "demo-"+role {
					user = model.User{Name: device.User, Role: role, Space: device.Space}
					break
				}
			}
		}
		if user.Name != "" && user.Space == device.Space {
			go a.DrainExportQueue(user, device.ID)
		}
	}
}
