package api

// The Phase 2B surface: encrypted WebDAV sync and the MCP approval gate.
//
// Two shapes of thing live here, and they are deliberately different:
//
//	SyncConfigView   what is set up, with every secret reduced to "is one stored".
//	                 The password and the passphrase are never in a response, because
//	                 a response is what a page displays and what a log may capture.
//
//	MCPApprovalView  a request waiting for a person. It carries the tool, the effect
//	                 and the deadline, and nothing else: the arguments are redacted
//	                 before they get here.
//
// Snapshot carries MCPApprovals so the banner is part of the state a client already
// receives. A separate poll would mean a request could sit unanswered while the page
// looked idle, which is exactly the hang the gate exists to avoid.

// SyncConfigView is the sync setup, without any secret.
type SyncConfigView struct {
	Configured bool   `json:"configured"`
	URL        string `json:"url,omitempty"`
	RemotePath string `json:"remotePath,omitempty"`
	Username   string `json:"username,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	AutoSync   bool   `json:"autoSync"`
	// HasPassword and HasPassphrase say whether a secret is stored, so the page can
	// show a filled field without ever receiving the value.
	HasPassword   bool `json:"hasPassword"`
	HasPassphrase bool `json:"hasPassphrase"`
	// Backend names how the secrets are protected, e.g. "dpapi".
	Backend string `json:"backend"`
}

// SyncConfigRequest sets up sync. An empty Password or Passphrase keeps the stored one.
type SyncConfigRequest struct {
	URL        string `json:"url"`
	RemotePath string `json:"remotePath,omitempty"`
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	AutoSync   *bool  `json:"autoSync,omitempty"`
}

// SyncResolveRequest settles a conflict by keeping one side.
type SyncResolveRequest struct {
	// Choice is "local" or "remote".
	Choice string `json:"choice"`
}

// SyncDiffItem describes one difference between the local config and the cloud backup.
type SyncDiffItem struct {
	Section       string `json:"section"`
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	LocalSummary  string `json:"localSummary,omitempty"`
	RemoteSummary string `json:"remoteSummary,omitempty"`
}

// SyncDiffSummary counts diff items by kind.
type SyncDiffSummary struct {
	Added   int `json:"added"`
	Changed int `json:"changed"`
	Removed int `json:"removed"`
}

// SyncRestorePreview describes the remote backup and its differences from local.
type SyncRestorePreview struct {
	Found        bool            `json:"found"`
	Same         bool            `json:"same"`
	RemoteDevice string          `json:"remoteDevice,omitempty"`
	RemoteTime   int64           `json:"remoteTime,omitempty"`
	LocalHash    string          `json:"localHash,omitempty"`
	RemoteHash   string          `json:"remoteHash,omitempty"`
	Summary      SyncDiffSummary `json:"summary"`
	Items        []SyncDiffItem  `json:"items"`
}

// SyncRestoreRequest chooses how to restore a remote backup.
type SyncRestoreRequest struct {
	// Mode is "merge" or "overwrite".
	Mode string `json:"mode"`
}

// SyncRunResponse acknowledges a sync exchange and reports whether local config was replaced.
type SyncRunResponse struct {
	OK     bool `json:"ok"`
	Pulled bool `json:"pulled"`
}

// SyncRestoreResponse acknowledges a backup restore and reports whether local config changed.
type SyncRestoreResponse struct {
	OK      bool `json:"ok"`
	Applied bool `json:"applied"`
}

// MCPApprovalView is one request waiting for a person.
type MCPApprovalView struct {
	ID      string `json:"id"`
	Tool    string `json:"tool"`
	Summary string `json:"summary"`
	// Arguments is the redacted call, for the dialog to show what would happen.
	Arguments any `json:"arguments,omitempty"`
	// CreatedAt and ExpiresAt are Unix milliseconds.
	CreatedAt int64 `json:"createdAt"`
	ExpiresAt int64 `json:"expiresAt"`
}

// MCPToolPolicyView is one tool and the policy in force.
type MCPToolPolicyView struct {
	Name      string `json:"name"`
	Default   string `json:"default"`
	Effective string `json:"effective"`
	Summary   string `json:"summary,omitempty"`
	// Description is what the tool does, for the card's tooltip.
	Description string `json:"description"`
}

// MCPPolicyView is the whole policy table.
type MCPPolicyView struct {
	Tools []MCPToolPolicyView `json:"tools"`
	// ActiveUI reports whether a window is open to approve a request. When it is false,
	// every "ask" tool fails immediately, and the card says so.
	ActiveUI bool `json:"activeUi"`
}

// MCPPolicyUpdateRequest changes one tool's policy.
type MCPPolicyUpdateRequest struct {
	Tool   string `json:"tool"`
	Policy string `json:"policy"`
}

// MCPCallRequest asks the core to run one tool.
//
// It exists for the CLI bridge: `vane mcp` forwards an agent's call through this endpoint
// rather than reimplementing the tools or talking to the engine directly.
type MCPCallRequest struct {
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// MCPCallResponse is a tool's result, already redacted.
type MCPCallResponse struct {
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// MCPApprovalDecisionRequest answers a pending request.
type MCPApprovalDecisionRequest struct {
	Approve bool `json:"approve"`
}
