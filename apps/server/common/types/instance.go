package types

import "errors"

type Instance struct {
	ID           string   `json:"instance_id"`
	Name         string   `json:"name"`
	Profile      string   `json:"profile_ref"`
	Desired      string   `json:"desired_state"`
	State        string   `json:"state"`
	Boot         string   `json:"worker_boot_id,omitempty"`
	Generation   int      `json:"session_generation"`
	LastError    string   `json:"last_error,omitempty"`
	Pending      string   `json:"pending_operation_id,omitempty"`
	Created      string   `json:"created_at"`
	Updated      string   `json:"updated_at"`
	Login        string   `json:"login_state"`
	Capabilities []string `json:"capabilities"`
}

type Operation struct {
	ID       string `json:"operation_id"`
	Instance string `json:"instance_id"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Effect   string `json:"effect"`
	Error    string `json:"error,omitempty"`
	Created  string `json:"created_at"`
	Updated  string `json:"updated_at"`
}

var (
	ErrNotFound = errors.New("RESOURCE_NOT_FOUND")
	ErrInvalid  = errors.New("BAD_INPUT")
	ErrConflict = errors.New("IDEMPOTENCY_CONFLICT")
	ErrBusy     = errors.New("INSTANCE_BUSY")
)

type Observation struct {
	State, Boot, Fault string
}
