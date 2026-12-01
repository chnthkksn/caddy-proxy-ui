<script lang="ts">
  import { data, formatBytes } from "../store.svelte";

  let overview = $derived(data.overview);
</script>

<div class="grid-stats">
  <div class="panel">
    <div class="stat-label">Hosts live</div>
    <div class="stat-value">{data.liveCount}</div>
    <div class="stat-foot">of {data.hostCount} configured</div>
  </div>

  <div class="panel">
    <div class="stat-label">Caddy</div>
    <div class="stat-value" style="font-size:22px">
      {data.status.caddy_connected ? "Connected" : "Offline"}
    </div>
    <div class="stat-foot">
      {data.status.caddy_connected ? "config pushes are landing" : "config pushes aren't landing"}
    </div>
  </div>

  <div class="panel stat-sage">
    <div class="stat-label">Footprint</div>
    <div class="stat-value">{overview ? formatBytes(overview.footprint_bytes) : "—"}</div>
    <div class="stat-foot">caddy-ui, resident</div>
  </div>
</div>
