package connector

import "context"

// ConnectorInfo describes a built-in connector and its live status.
type ConnectorInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Available   bool   `json:"available"`
	Planned     bool   `json:"planned"`
	State       string `json:"state"` // connected | logged_out | not_installed | planned
	AccountName string `json:"account_name,omitempty"`
	AppID       string `json:"app_id,omitempty"`
	CLIPath     string `json:"cli_path,omitempty"`
	Error       string `json:"error,omitempty"`
}

// Registry holds all built-in PayaBase connectors (Feishu active, Notion planned).
type Registry struct {
	feishu *FeishuClient
}

// NewRegistry builds the built-in connector registry.
func NewRegistry(feishu *FeishuClient) *Registry {
	if feishu == nil {
		feishu = NewFeishuClient(nil)
	}
	return &Registry{feishu: feishu}
}

// Feishu returns the Feishu connector client.
func (r *Registry) Feishu() *FeishuClient {
	return r.feishu
}

// Close releases any background resources owned by registered connectors.
func (r *Registry) Close() {
	if r != nil && r.feishu != nil {
		r.feishu.Close()
	}
}

// List returns all built-in connectors with live status.
func (r *Registry) List(ctx context.Context) []ConnectorInfo {
	fs := r.feishu.Status(ctx)
	return []ConnectorInfo{
		{
			ID:          "feishu",
			Name:        "飞书",
			Available:   true,
			Planned:     false,
			State:       fs.State,
			AccountName: fs.AccountName,
			AppID:       fs.AppID,
			CLIPath:     fs.CLIPath,
			Error:       fs.Error,
		},
		{
			ID:        "notion",
			Name:      "Notion",
			Available: false,
			Planned:   true,
			State:     "planned",
		},
	}
}
