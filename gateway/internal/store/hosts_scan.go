package store

import (
	"time"

	"github.com/jackc/pgx/v5"
)

const hostSelectColumns = `
	id, name, COALESCE(agent_base_url, ''), COALESCE(agent_token, ''), COALESCE(agent_tls_skip_verify, false),
	COALESCE(agent_version, ''), COALESCE(agent_declared_capacity, 0), agent_heartbeat_at,
	COALESCE(agent_last_error, ''), COALESCE(cpu_model, ''), COALESCE(cpu_cores, 0),
	COALESCE(gpu_summary, ''), COALESCE(gpu_driver, ''), COALESCE(gpu_vram_mb, 0), COALESCE(gpu_vram_free_mb, 0), inventory_updated_at, created_at,
	COALESCE(fingerprint, ''), COALESCE(labels_json, '{}'), COALESCE(quarantined, false), COALESCE(quarantine_reason, ''),
	COALESCE(desired_config_json, '{}'), COALESCE(observed_config_json, '{}'), COALESCE(drift_json, '[]'),
	COALESCE(health_score, 0), COALESCE(gpu_vendor, ''), COALESCE(gpu_profile_json, '{}'),
	COALESCE(suggested_capacity, 0), COALESCE(tls_fingerprint, ''),
	COALESCE(management_mode, 'agent'), COALESCE(ssh_host, ''), COALESCE(ssh_port, 22), COALESCE(ssh_user, ''),
	COALESCE(ssh_auth_mode, 'password'), COALESCE(ssh_password, ''), COALESCE(ssh_private_key, ''),
	COALESCE(ssh_last_error, ''), ssh_last_ok_at
`

func finishHost(h *Host) {
	h.SSHConfigured = h.SSHHost != "" && h.SSHUser != "" &&
		((h.SSHAuthMode == "key" && h.SSHPrivateKey != "") || (h.SSHAuthMode != "key" && h.SSHPassword != ""))
	if h.ManagementMode == "" {
		h.ManagementMode = "agent"
	}
	if h.SSHPort <= 0 {
		h.SSHPort = 22
	}
	if h.SSHAuthMode == "" {
		h.SSHAuthMode = "password"
	}
}

func scanHost(row pgx.Row) (Host, error) {
	var h Host
	err := row.Scan(
		&h.ID, &h.Name, &h.AgentBaseURL, &h.AgentToken, &h.AgentTLSSkipVerify,
		&h.AgentVersion, &h.AgentDeclaredCapacity, &h.AgentHeartbeatAt, &h.AgentLastError,
		&h.CPUModel, &h.CPUCores, &h.GPUSummary, &h.GPUDriver, &h.GPUVRAMMB, &h.GPUVRAMFreeMB, &h.InventoryUpdatedAt, &h.CreatedAt,
		&h.Fingerprint, &h.LabelsJSON, &h.Quarantined, &h.QuarantineReason,
		&h.DesiredConfigJSON, &h.ObservedConfigJSON, &h.DriftJSON,
		&h.HealthScore, &h.GPUVendor, &h.GPUProfileJSON,
		&h.SuggestedCapacity, &h.TLSFingerprint,
		&h.ManagementMode, &h.SSHHost, &h.SSHPort, &h.SSHUser,
		&h.SSHAuthMode, &h.SSHPassword, &h.SSHPrivateKey,
		&h.SSHLastError, &h.SSHLastOKAt,
	)
	if err != nil {
		return h, err
	}
	finishHost(&h)
	return h, nil
}

func scanHostRows(rows pgx.Rows) ([]Host, error) {
	defer rows.Close()
	var out []Host
	for rows.Next() {
		var h Host
		var invAt *time.Time
		if err := rows.Scan(
			&h.ID, &h.Name, &h.AgentBaseURL, &h.AgentToken, &h.AgentTLSSkipVerify,
			&h.AgentVersion, &h.AgentDeclaredCapacity, &h.AgentHeartbeatAt, &h.AgentLastError,
			&h.CPUModel, &h.CPUCores, &h.GPUSummary, &h.GPUDriver, &h.GPUVRAMMB, &h.GPUVRAMFreeMB, &invAt, &h.CreatedAt,
			&h.Fingerprint, &h.LabelsJSON, &h.Quarantined, &h.QuarantineReason,
			&h.DesiredConfigJSON, &h.ObservedConfigJSON, &h.DriftJSON,
			&h.HealthScore, &h.GPUVendor, &h.GPUProfileJSON,
			&h.SuggestedCapacity, &h.TLSFingerprint,
			&h.ManagementMode, &h.SSHHost, &h.SSHPort, &h.SSHUser,
			&h.SSHAuthMode, &h.SSHPassword, &h.SSHPrivateKey,
			&h.SSHLastError, &h.SSHLastOKAt,
		); err != nil {
			return nil, err
		}
		h.InventoryUpdatedAt = invAt
		finishHost(&h)
		out = append(out, h)
	}
	return out, rows.Err()
}
