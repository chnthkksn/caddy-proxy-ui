import { api } from "./api";
import { errorMessage } from "./errors";
import type { Host, Overview, StatusResponse, SyncStatus } from "./types";

export type Page =
  | "overview"
  | "hosts"
  | "edit"
  | "access"
  | "caddyfile"
  | "settings";

/** Shared app data. One fetch per resource, shared by every page, instead of
 *  each page loading its own copy of the host list. */
class AppData {
  hosts = $state<Host[]>([]);
  overview = $state<Overview | null>(null);
  status = $state<StatusResponse>({
    setup_required: false,
    caddy_connected: false,
    host_count: 0,
    version: "",
  });

  error = $state("");
  /** Set when a write succeeded in SQLite but couldn't reach Caddy. */
  syncWarning = $state("");

  hostCount = $derived(this.hosts.length);
  liveCount = $derived(this.hosts.filter((h) => h.enabled).length);

  async refreshStatus() {
    try {
      this.status = await api.status();
    } catch {
      // Transient — keep the last known status rather than flapping the UI.
    }
  }

  async loadHosts() {
    this.hosts = await api.listHosts();
  }

  async loadAll() {
    this.error = "";
    const results = await Promise.allSettled([
      api.listHosts(),
      api.overview(),
      api.status(),
    ]);

    if (results[0].status === "fulfilled") this.hosts = results[0].value;
    else this.error = errorMessage(results[0].reason);

    if (results[1].status === "fulfilled") this.overview = results[1].value;
    if (results[2].status === "fulfilled") this.status = results[2].value;
  }

  noteSync(sync: SyncStatus) {
    this.syncWarning = sync.synced
      ? ""
      : sync.error || "Caddy didn't accept the config push.";
  }

  clear() {
    this.hosts = [];
    this.overview = null;
    this.error = "";
    this.syncWarning = "";
  }
}

export const data = new AppData();

/** Theme is a viewer preference, so it lives in localStorage, not the DB. */
class Theme {
  value = $state<"light" | "dark">(readStoredTheme());

  toggle() {
    this.value = this.value === "dark" ? "light" : "dark";
    try {
      localStorage.setItem("caddy-ui-theme", this.value);
    } catch {
      // Private mode / storage disabled — the toggle still works for this
      // session, it just won't be remembered.
    }
  }
}

function readStoredTheme(): "light" | "dark" {
  try {
    const stored = localStorage.getItem("caddy-ui-theme");
    if (stored === "dark" || stored === "light") return stored;
  } catch {
    // ignore
  }
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export const theme = new Theme();

// ── shared formatting ───────────────────────────────────────────────────

export function formatBytes(bytes: number): string {
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${Math.round((bytes / (1024 * 1024)) * 10) / 10} MB`;
}
