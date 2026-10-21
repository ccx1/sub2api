export default {
  executionMode: 'Account execution', inherit: 'Inherit import defaults', local: 'Local execution', vm: 'VM managed', connection: 'vm2api connection', selectConnection: 'Select a connection', unavailable: 'Unavailable',
  exclusiveHint: 'A dedicated VM sends upstream requests. Tickets, borrowing, CPS, BPS, Prism and local proxy policies are disabled. This platform continues to control shared and exclusive access.',
  emptyConnections: 'No enabled connection. Configure vm2api first.', connectionRequired: 'Select a VM connection', loadFailed: 'Failed to load connections',
  connectionsTitle: 'vm2api connections', addConnection: 'Add connection', name: 'Name', address: 'Service URL', managementKey: 'Management key', keyPreserve: 'Leave blank to keep the current key', tenant: 'Technical tenant ID', runtime: 'Runtime', proxy: 'Remote proxy ID (optional)', enabled: 'Enabled', test: 'Test connection', testPassed: 'Connection test passed', saved: 'Connections saved',
  applyBulk: 'Change execution for selected accounts', status: 'VM managed status', retry: 'Reconcile', noStatus: 'Awaiting synchronization', vmId: 'VM ID', state: 'State', error: 'Last error',
  accountState: 'Account status', syncState: 'Synchronization', refreshStatus: 'Refresh status', syncQueued: 'Synchronization queued. Refresh shortly to see the result.',
  statusLoadFailed: 'Failed to load status: {message}', syncQueueFailed: 'Failed to queue synchronization: {message}', requestFailed: 'Request failed. Try again shortly.',
  recentReason: 'Latest reason', recoveredError: 'Historical reason (recovered)', failedStage: 'Failed step', occurredAt: 'Failure time', nextRetryAt: 'Next retry', lastSyncAt: 'Last successful synchronization', syncAttempts: 'Consecutive failures',
  accountStates: { ready: 'Ready', pending: 'Preparing', retrying: 'Preparing, awaiting retry', stopped: 'Stopped', deleted: 'Deleted', error: 'Not ready, action required' },
  syncStates: { ok: 'Synchronized', pending: 'Awaiting synchronization', retrying: 'Temporarily blocked, awaiting retry', blocked: 'Synchronization blocked, action required' },
  syncStages: {
    validate_tenant: 'Validate technical tenant', inspect_vm: 'Inspect VM', verify_owner: 'Verify account ownership', configure_proxy: 'Configure proxy',
    import_credentials: 'Import account credentials', verify_key: 'Verify key', create_vm: 'Create VM', isolate_owner: 'Isolate account ownership',
    start_vm: 'Start VM', set_schedule: 'Update scheduling', set_key_status: 'Update key status', stop_vm: 'Stop VM', delete_vm: 'Delete VM',
    handoff: 'Hand off account', reconcile: 'Synchronize account', complete_ready: 'Complete readiness check'
  },
  syncCodes: {
    rate_limited: 'Management API rate limited', timeout: 'Management request timed out', connection_failed: 'Connection failed', upstream_unavailable: 'Management service temporarily unavailable',
    unauthorized: 'Management key authentication failed', forbidden: 'Insufficient management permissions', invalid_response: 'Invalid management response', credential_invalid: 'Invalid account credentials',
    binding_mismatch: 'Account binding mismatch', proxy_unavailable: 'Proxy unavailable', vm_not_ready: 'VM not ready', state_changed: 'Account status changed', sync_failed: 'Synchronization failed',
    tenant_invalid: 'Invalid technical tenant', credentials_invalid: 'Invalid account credentials', credentials_missing: 'Missing account credentials', vm_unavailable: 'VM not ready', connection_invalid: 'Invalid hosting connection',
    import_pending: 'Credential import in progress', duplicate_account: 'Upstream account already hosted'
  },
  managementTitle: 'VM Management', managementDescription: 'Manage VM connections, then select a connection in import defaults.',
  noConnections: 'No VM connections', noConnectionsHint: 'Use the Add connection button above to configure your first connection.', editConnection: 'Edit VM connection',
  disable: 'Disable', enable: 'Enable', testRunning: 'Testing…', testFailed: 'Connection test failed', saveFailed: 'Failed to save connection',
  deleteTitle: 'Delete VM connection', deleteConfirm: 'Delete connection “{name}”?', deleteHint: 'Connections referenced by accounts, historical bindings or import defaults cannot be deleted.',
  deleted: 'Connection deleted', deleteFailed: 'Failed to delete connection', deleting: 'Deleting…', nameRequired: 'Enter a connection name', addressInvalid: 'Enter a valid HTTP or HTTPS service URL',
  tenantRequired: 'Enter a technical tenant ID', keyRequired: 'Enter a management key',
  featureTitle: 'Enable VM hosting', featureEnabled: 'Enable VM hosting', featureDescription: 'Turning this off stops VM hosting and scheduling while keeping connection and account settings. Turning it on resumes eligible accounts.',
  featureSaved: 'VM hosting settings saved', featureSaveFailed: 'Failed to save VM hosting settings', featureDisabled: 'VM hosting is disabled. Enable it in system settings.',
  switchToLocalHint: 'After switching to local execution, the OAuth credentials stay in the VM and cannot be recovered, so the account is marked as needing re-authorization; re-enable scheduling after re-authorizing. The VM is stopped and deleted in the background, and the account is not scheduled until the VM is confirmed stopped.',
  cleanupPending: 'VM stopping', cleanupPendingHint: 'Switched to local execution. The account is not scheduled until the leftover VM is confirmed stopped.'
}
