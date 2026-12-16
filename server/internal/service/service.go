package service

import (
	"encoding/json"
)

func (a *Service) Data() (Data, error) {
	var data Data
	raw, err := a.Snapshot()
	if err == nil {
		err = json.Unmarshal(raw, &data)
	}
	return data, err
}
