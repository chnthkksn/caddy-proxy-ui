export interface Host {
  id: number;
  domain: string;
  upstream: string;
  request_headers: Record<string, string>;
  group_label: string;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface SyncStatus {
  synced: boolean;
  error?: string;
}

export interface HostMutationResult {
  host: Host;
  sync: SyncStatus;
}

export interface DeleteResult {
  sync: SyncStatus;
}

export interface StatusResponse {
  setup_required: boolean;
  /** Everything below is only sent to a signed-in caller — /api/status has
   *  to answer without a session so the login page can ask whether setup is
   *  still needed, and it tells a stranger nothing else. */
  caddy_connected?: boolean;
  host_count?: number;
  version?: string;
  /** The newest release tag, only when it is newer than the one running.
   *  Absent means "nothing known" — never "you are up to date". */
  update_available?: string;
}

export interface SkippedHost {
  domain: string;
  reason: string;
}

export interface ImportResult {
  imported: number;
  skipped: SkippedHost[];
  sync: SyncStatus;
}

export interface HostInput {
  domain: string;
  upstream: string;
  request_headers: Record<string, string>;
  group_label: string;
  enabled: boolean;
}

export type AccessRuleKind = "basic_auth" | "ip_allow" | "ip_deny";

export interface AccessRule {
  id: number;
  host_id: number;
  kind: AccessRuleKind;
  value: string; // basic_auth: username only, never the hash; ip_*: the CIDR/IP
  created_at: string;
}

export interface AccessRuleMutationResult {
  rule: AccessRule;
  sync: SyncStatus;
}

export interface InstanceSettings {
  caddy_admin_url: string;
  version: string;
  totp_enabled: boolean;
}

export interface LoginResponse {
  ok: boolean;
  totp_required?: boolean;
  challenge?: string;
}

export interface TOTPSetup {
  secret: string;
  uri: string;
  qr?: { size: number; path: string };
}

export interface Overview {
  host_count: number;
  live_host_count: number;
  footprint_bytes: number;
}
