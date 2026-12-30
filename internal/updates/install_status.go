package updates

type InstallStatus struct {
	Phase    string `json:"phase,omitempty"`
	Version  string `json:"version,omitempty"`
	Previous string `json:"previous,omitempty"`
	Failure  string `json:"failure,omitempty"`
}

func (s InstallStatus) BlocksWork() bool {
	switch s.Phase {
	case "installing", "restart_required", "activating", "recovery":
		return true
	}
	return false
}

func (s InstallStatus) NeedsAttention() bool {
	return s.Phase == "failed" || s.Phase == "recovery"
}
