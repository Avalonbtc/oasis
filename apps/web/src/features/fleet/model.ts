/**
 * Sole telemetry derivation layer for Oasis Web Console.
 * Always computes from live props + server-calibrated clock; preserves last hardware snapshot when offline.
 */

export interface DiskInfo {
  name: string;
  mount: string;
  model?: string;
  total_b: number;
  used_b: number;
}

export interface NICInfo {
  name: string;
  address?: string;
  mac?: string;
}

export interface SoftwareProcess {
  pid: number;
  executable: string;
  cmdline?: string;
  start_identity?: string;
  managed_instance?: string;
  coin?: string;
  algorithm?: string;
  adoption_required: boolean;
}

export interface GPUInfoInput {
  id: string;
  bus?: number | null;
  bus_id?: string;
  vendor?: string;
  sub_vendor?: string;
  model?: string;
  vram_mb?: number | null;
  vbios?: string;
  mem_type?: string;
  mem_vendor?: string;
  power_min_w?: number | null;
  power_default_w?: number | null;
  power_max_w?: number | null;
}

export interface GPUMetricsInput {
  id: string;
  bus?: number | null;
  bus_id?: string;
  vendor?: string;
  sub_vendor?: string;
  model?: string;
  temp_c?: number | null;
  mem_temp_c?: number | null;
  power_w?: number | null;
  power_limit_w?: number | null;
  power_min_w?: number | null;
  power_default_w?: number | null;
  power_max_w?: number | null;
  fan_pct?: number | null;
  util_pct?: number | null;
  core_mhz?: number | null;
  mem_mhz?: number | null;
  vram_mb?: number | null;
  vbios?: string;
  mem_type?: string;
  mem_vendor?: string;
}

export interface MiningInstanceInput {
  instance: string;
  desired?: string;
  phase?: string;
  process_alive?: boolean;
  sheet_id?: string;
  sheet_name?: string;
  miner_name?: string;
  package_version?: string;
  configured_coin?: string;
  configured_algo?: string;
  pool?: string;
  error?: string;
  stats?: {
    version?: string;
    coin?: string;
    algorithm?: string;
    hashrate_hs?: number | null;
    gpu_hs?: Array<{ bus?: number | null; hs: number }>;
    accepted?: number | null;
    rejected?: number | null;
    connected?: boolean | null;
    uptime_sec?: number | null;
  } | null;
}

export interface MachineStatusInput {
  online: boolean;
  last_online_at?: string | null;
  offline_since?: string | null;
  offline_reason?: string | null;
  agent_version?: string | null;
  boot_id?: string | null;
  last_error?: string | null;
  hardware?: {
    hostname?: string;
    os?: string;
    kernel?: string;
    arch?: string;
    board?: string;
    bios?: string;
    cpu?: {
      model?: string;
      sockets?: number;
      cores?: number;
      logical_cpus?: number;
      aes?: boolean;
    };
    memory_b?: number;
    gpu_drivers?: Record<string, string>;
    gpus?: GPUInfoInput[];
    disks?: DiskInfo[];
    nics?: NICInfo[];
  } | null;
  system?: {
    uptime_sec?: number | null;
    cpu_pct?: number | null;
    cpu_temp_c?: number | null;
    cpu_power_w?: number | null;
    cpu_packages?: Array<{ index: number; power_w?: number | null }>;
    load?: number[];
    memory_total_b?: number | null;
    memory_used_b?: number | null;
    logical_cpus?: number;
    addresses?: string[];
    gpu_drivers?: Record<string, string>;
    gpus?: GPUMetricsInput[];
    software?: SoftwareProcess[];
  } | null;
  mining?: MiningInstanceInput[] | null;
  power?: {
    watts?: number | null;
    state?: string | null;
  } | null;
  sensors?:
    | {
        items?: Array<{ name?: string; reading?: number | string | null; unit?: string; health?: string | null }>;
        unsupported?: string[];
      }
    | Array<{ name?: string; reading?: number | string | null; unit?: string; health?: string | null }>
    | null;
  sensors_observed_at?: string | null;
  power_observed_at?: string | null;
  sensor_count?: number;
}

export interface MachineInput {
  id: string;
  farm_id?: string;
  name: string;
  host: string;
  group_name: string;
  tags: string[];
  is_controller: boolean;
  has_bmc_secret?: boolean;
  bmc_config?: Record<string, unknown> | null;
  policy?: Record<string, unknown> | null;
  oc_template_id?: string | null;
  oc_profile?: Record<string, unknown> | null;
  autofan?: Record<string, unknown> | null;
  status: MachineStatusInput;
}

export type TempLevel = 'ok' | 'warn' | 'crit' | 'unknown';

export interface DerivedMachineRow {
  id: string;
  farmId: string;
  name: string;
  host: string;
  groupName: string;
  isController: boolean;
  hasBmc: boolean;
  online: boolean;
  offlineDurationSec: number | null;
  offlineReason: string;
  lastOnlineAt: string | null;
  agentVersion: string;
  minerUptimeSec: number | null;
  totalHashrateHS: number | null;
  cpuPct: number | null;
  cpuTempC: number | null;
  logicalCpus: number | null;
  load1: number | null;
  maxTempC: number | null;
  tempLevel: TempLevel;
  powerW: number | null;
  powerState: string | null;
  bmcOnline: boolean;
  sensorCount: number;
  runningInstances: number;
  coinRates: Array<{ coin: string; algorithm: string; hs: number }>;
  sheetNames: string[];
  sheetSummary: string;
  minersSummary: string;
  issues: string[];
  hasIssue: boolean;
  hardwareSummary: string;
  gpuDrivers: Array<{ prefix: string; isAMD: boolean; version: string }>;
  gpus: Array<{
    id: string;
    bus: number | null;
    busId: string;
    vendor: string;
    subVendor: string;
    model: string;
    vbios: string;
    memType: string;
    memVendor: string;
    tempC: number | null;
    memTempC: number | null;
    fanPct: number | null;
    powerW: number | null;
    powerLimitW: number | null;
    powerMinW: number | null;
    powerDefaultW: number | null;
    powerMaxW: number | null;
    utilPct: number | null;
    coreMHz: number | null;
    memMHz: number | null;
    vramMB: number | null;
    hashrateHS: number | null;
    level: TempLevel;
  }>;
  gpuTempLimit: number;
}

export function classifyTemp(tempC: number | null | undefined, limit = 85): TempLevel {
  if (tempC == null || !Number.isFinite(tempC)) return 'unknown';
  if (tempC >= limit) return 'crit';
  if (tempC >= limit - 10) return 'warn';
  return 'ok';
}

const deriveCache = new WeakMap<MachineInput, { bucket: number; row: DerivedMachineRow }>();

export function deriveMachineRow(m: MachineInput, nowMs: number): DerivedMachineRow {
  const bucket = Math.floor(nowMs / 15_000);
  const cached = deriveCache.get(m);
  if (cached && cached.bucket === bucket) {
    return cached.row;
  }
  const st = m.status;
  const policyLimit = typeof m.policy?.gpu_temp_limit_c === 'number' ? m.policy.gpu_temp_limit_c : 85;
  const offlineSinceMs = !st.online && st.offline_since ? Date.parse(st.offline_since) : NaN;
  const offlineDurationSec =
    !st.online && Number.isFinite(offlineSinceMs) ? Math.max(0, Math.floor((nowMs - offlineSinceMs) / 1000)) : null;

  const issues: string[] = [];
  if (!st.online) {
    issues.push(st.offline_reason === 'never_connected' ? '从未连接 Agent' : `离线 (${st.offline_reason || 'disconnected'})`);
  }
  if (st.last_error) {
    issues.push(st.last_error);
  }

  let totalHS = 0;
  let hasHS = false;
  let runningInstances = 0;
  let minUptime: number | null = null;
  const coinRates: Array<{ coin: string; algorithm: string; hs: number }> = [];
  const minerNames: string[] = [];
  const sheetNames: string[] = [];

  for (const inst of st.mining ?? []) {
    const label = inst.miner_name || inst.instance;
    if (label && !minerNames.includes(label)) minerNames.push(label);
    const sname = (inst.sheet_name || '').trim();
    if (sname && !sheetNames.includes(sname)) sheetNames.push(sname);

    if (inst.phase === 'faulted' || inst.phase === 'failed') {
      issues.push(`${inst.instance}: 矿工故障`);
    } else if (inst.desired === 'running' && inst.process_alive === false) {
      issues.push(`${inst.instance}: 进程未运行`);
    }
    if (inst.error) {
      issues.push(`${inst.instance}: ${inst.error}`);
    }
    if (inst.stats?.connected === false) {
      issues.push(`${inst.instance}: 矿池未连接`);
    }

    const alive = inst.phase === 'running' || inst.process_alive === true;
    if (alive) {
      runningInstances++;
      const up = inst.stats?.uptime_sec;
      if (typeof up === 'number' && Number.isFinite(up) && up >= 0) {
        if (minUptime == null || up < minUptime) minUptime = up;
      }
    }

    const hs = inst.stats?.hashrate_hs;
    if (typeof hs === 'number' && Number.isFinite(hs)) {
      totalHS += hs;
      hasHS = true;
      const coin = (inst.stats?.coin || inst.configured_coin || '').toUpperCase() || '?';
      const algo = inst.stats?.algorithm || inst.configured_algo || '';
      coinRates.push({ coin, algorithm: algo, hs });
    }
  }

  const cpuTempC =
    typeof st.system?.cpu_temp_c === 'number' && Number.isFinite(st.system.cpu_temp_c)
      ? st.system.cpu_temp_c
      : null;
  let maxTemp: number | null = cpuTempC;

  const hw = st.hardware;
  const hwGpus = hw?.gpus ?? [];
  const hwById = new Map<string, GPUInfoInput>();
  const hwByBusId = new Map<string, GPUInfoInput>();
  const hwByBus = new Map<number, GPUInfoInput>();
  for (const hg of hwGpus) {
    if (hg.id) hwById.set(hg.id, hg);
    if (hg.bus_id) hwByBusId.set(hg.bus_id.toLowerCase(), hg);
    if (typeof hg.bus === 'number') hwByBus.set(hg.bus, hg);
  }

  // Collect per-GPU hashrates from active mining instances by PCI bus, falling back to index.
  const gpuRateByBus = new Map<number, number>();
  const gpuRateByIdx = new Map<number, number>();
  for (const inst of st.mining ?? []) {
    const rates = inst.stats?.gpu_hs;
    if (!Array.isArray(rates)) continue;
    rates.forEach((gr, idx) => {
      if (typeof gr?.hs !== 'number' || !Number.isFinite(gr.hs)) return;
      if (typeof gr.bus === 'number') {
        gpuRateByBus.set(gr.bus, (gpuRateByBus.get(gr.bus) ?? 0) + gr.hs);
      } else {
        gpuRateByIdx.set(idx, (gpuRateByIdx.get(idx) ?? 0) + gr.hs);
      }
    });
  }

  const sysGpus = st.system?.gpus ?? [];
  const gpuSources: GPUMetricsInput[] =
    sysGpus.length > 0
      ? sysGpus
      : hwGpus.map((hg) => ({
          id: hg.id,
          bus: hg.bus,
          bus_id: hg.bus_id,
          vendor: hg.vendor,
          sub_vendor: hg.sub_vendor,
          model: hg.model,
          vram_mb: hg.vram_mb,
          vbios: hg.vbios,
          mem_type: hg.mem_type,
          mem_vendor: hg.mem_vendor,
          power_min_w: hg.power_min_w,
          power_default_w: hg.power_default_w,
          power_max_w: hg.power_max_w,
        }));

  let gpuPowerSum = 0;
  let hasGpuPower = false;
  const gpus = gpuSources.map((g, idx) => {
    const bus = typeof g.bus === 'number' ? g.bus : null;
    const busIdRaw = (g.bus_id || '').trim();
    const staticInfo =
      (g.id ? hwById.get(g.id) : undefined) ??
      (busIdRaw ? hwByBusId.get(busIdRaw.toLowerCase()) : undefined) ??
      (bus != null ? hwByBus.get(bus) : undefined);

    const t = typeof g.temp_c === 'number' && Number.isFinite(g.temp_c) ? g.temp_c : null;
    if (t != null && (maxTemp == null || t > maxTemp)) {
      maxTemp = t;
    }
    if (st.online && t != null && t >= policyLimit) {
      issues.push(`${g.id}: 温度过高 (${t.toFixed(0)}°C)`);
    }
    const pw = typeof g.power_w === 'number' && Number.isFinite(g.power_w) ? g.power_w : null;
    if (pw != null) {
      gpuPowerSum += pw;
      hasGpuPower = true;
    }
    const resolvedBus = bus ?? (typeof staticInfo?.bus === 'number' ? staticInfo.bus : null);
    const resolvedBusId = busIdRaw || staticInfo?.bus_id || (resolvedBus != null ? `${resolvedBus.toString(16).padStart(2, '0')}:00.0` : '');
    const hashrateHS =
      (resolvedBus != null && gpuRateByBus.has(resolvedBus) ? gpuRateByBus.get(resolvedBus)! : undefined) ??
      (gpuRateByIdx.has(idx) ? gpuRateByIdx.get(idx)! : null);

    return {
      id: g.id,
      bus: resolvedBus,
      busId: resolvedBusId,
      vendor: g.vendor || staticInfo?.vendor || '',
      subVendor: g.sub_vendor || staticInfo?.sub_vendor || '',
      model: g.model || staticInfo?.model || 'GPU',
      vbios: g.vbios || staticInfo?.vbios || '',
      memType: g.mem_type || staticInfo?.mem_type || '',
      memVendor: g.mem_vendor || staticInfo?.mem_vendor || '',
      tempC: t,
      memTempC: typeof g.mem_temp_c === 'number' && Number.isFinite(g.mem_temp_c) ? g.mem_temp_c : null,
      fanPct: typeof g.fan_pct === 'number' && Number.isFinite(g.fan_pct) ? g.fan_pct : null,
      powerW: pw,
      powerLimitW: typeof g.power_limit_w === 'number' && Number.isFinite(g.power_limit_w) ? g.power_limit_w : null,
      powerMinW:
        typeof g.power_min_w === 'number' && Number.isFinite(g.power_min_w)
          ? g.power_min_w
          : typeof staticInfo?.power_min_w === 'number' && Number.isFinite(staticInfo.power_min_w)
            ? staticInfo.power_min_w
            : null,
      powerDefaultW:
        typeof g.power_default_w === 'number' && Number.isFinite(g.power_default_w)
          ? g.power_default_w
          : typeof staticInfo?.power_default_w === 'number' && Number.isFinite(staticInfo.power_default_w)
            ? staticInfo.power_default_w
            : null,
      powerMaxW:
        typeof g.power_max_w === 'number' && Number.isFinite(g.power_max_w)
          ? g.power_max_w
          : typeof staticInfo?.power_max_w === 'number' && Number.isFinite(staticInfo.power_max_w)
            ? staticInfo.power_max_w
            : null,
      utilPct: typeof g.util_pct === 'number' && Number.isFinite(g.util_pct) ? g.util_pct : null,
      coreMHz: typeof g.core_mhz === 'number' ? g.core_mhz : null,
      memMHz: typeof g.mem_mhz === 'number' ? g.mem_mhz : null,
      vramMB: typeof g.vram_mb === 'number' ? g.vram_mb : typeof staticInfo?.vram_mb === 'number' ? staticInfo.vram_mb : null,
      hashrateHS,
      level: classifyTemp(t, policyLimit),
    };
  });

  const mergedDrivers: Record<string, string> = {
    ...(hw?.gpu_drivers ?? {}),
    ...(st.system?.gpu_drivers ?? {}),
  };
  const gpuDrivers = Object.entries(mergedDrivers)
    .filter(([, v]) => Boolean(v))
    .map(([k, v]) => ({
      prefix: k.toLowerCase().includes('nvidia') ? 'N' : k.toLowerCase().includes('amd') ? 'A' : k,
      isAMD: k.toLowerCase().includes('amd'),
      version: v,
    }));

  const hwParts: string[] = [];
  if (hw?.arch) hwParts.push(String(hw.arch));
  if (hw?.cpu?.logical_cpus) hwParts.push(`${hw.cpu.logical_cpus}C`);
  if (Array.isArray(hw?.gpus) && hw.gpus.length > 0) hwParts.push(`${hw.gpus.length} GPU`);

  const hasBmc = Boolean(m.bmc_config && typeof m.bmc_config === 'object' && m.bmc_config.provider);
  const powerObsMs = st.power_observed_at ? Date.parse(st.power_observed_at) : NaN;
  const bmcOnline = hasBmc && Number.isFinite(powerObsMs) && nowMs - powerObsMs < 180_000;
  const cpuPowerW =
    typeof st.system?.cpu_power_w === 'number' && Number.isFinite(st.system.cpu_power_w)
      ? st.system.cpu_power_w
      : null;
  const powerW =
    typeof st.power?.watts === 'number' && Number.isFinite(st.power.watts)
      ? st.power.watts
      : hasGpuPower
        ? gpuPowerSum + (cpuPowerW ?? 0)
        : cpuPowerW;

  const logicalCpus =
    typeof st.system?.logical_cpus === 'number'
      ? st.system.logical_cpus
      : typeof hw?.cpu?.logical_cpus === 'number'
        ? hw.cpu.logical_cpus
        : null;

  const load1 =
    Array.isArray(st.system?.load) && typeof st.system.load[0] === 'number' && Number.isFinite(st.system.load[0])
      ? st.system.load[0]
      : null;

  const cpuPct =
    typeof st.system?.cpu_pct === 'number' && Number.isFinite(st.system.cpu_pct) ? st.system.cpu_pct : null;

  const fallbackUptime =
    st.online && typeof st.system?.uptime_sec === 'number' && Number.isFinite(st.system.uptime_sec)
      ? st.system.uptime_sec
      : null;

  const row: DerivedMachineRow = {
    id: m.id,
    farmId: m.farm_id || '',
    name: m.name,
    host: m.host,
    groupName: m.group_name || '未分组',
    isController: m.is_controller,
    hasBmc,
    online: st.online,
    offlineDurationSec,
    offlineReason: st.offline_reason || 'never_connected',
    lastOnlineAt: st.last_online_at ?? null,
    agentVersion: st.agent_version || '—',
    minerUptimeSec: minUptime ?? fallbackUptime,
    totalHashrateHS: hasHS ? totalHS : null,
    cpuPct,
    cpuTempC,
    logicalCpus,
    load1,
    maxTempC: maxTemp,
    tempLevel: classifyTemp(maxTemp, policyLimit),
    powerW,
    powerState: st.power?.state ?? null,
    bmcOnline,
    sensorCount: st.sensor_count ?? 0,
    runningInstances,
    coinRates,
    sheetNames,
    sheetSummary: sheetNames.join(' · '),
    minersSummary: minerNames.join(', '),
    issues,
    hasIssue: issues.length > 0,
    hardwareSummary: hwParts.length > 0 ? hwParts.join(' · ') : '暂无硬件快照',
    gpuDrivers,
    gpus,
    gpuTempLimit: policyLimit,
  };
  deriveCache.set(m, { bucket, row });
  return row;
}

export interface FarmSummaryStats {
  totalRigs: number;
  onlineRigs: number;
  offlineRigs: number;
  issueRigs: number;
  totalThreads: number;
  totalGpus: number;
  hotGpus: number;
  totalPowerW: number;
  hasPower: boolean;
  dailyCostCny: number | null;
  bmcOnlineCount: number;
  runningInstances: number;
  rateCards: Array<{ coin: string; algorithm: string; hs: number; rigs: number }>;
}

/** Computes HiveOS farm summary statistics from live derived rows. */
export function computeFarmSummary(rows: DerivedMachineRow[], ratePerKwh = 0.56): FarmSummaryStats {
  let onlineRigs = 0;
  let issueRigs = 0;
  let totalThreads = 0;
  let totalGpus = 0;
  let hotGpus = 0;
  let totalPowerW = 0;
  let hasPower = false;
  let bmcOnlineCount = 0;
  let runningInstances = 0;

  const rateMap = new Map<string, { coin: string; algorithm: string; hs: number; rigs: Set<string> }>();

  for (const r of rows) {
    if (r.online) onlineRigs++;
    if (r.hasIssue) issueRigs++;
    if (r.logicalCpus) totalThreads += r.logicalCpus;
    if (r.bmcOnline) bmcOnlineCount++;
    runningInstances += r.runningInstances;

    if (r.powerW != null) {
      totalPowerW += r.powerW;
      hasPower = true;
    }

    if (r.online) {
      totalGpus += r.gpus.length;
      for (const g of r.gpus) {
        if (g.tempC != null && g.tempC >= r.gpuTempLimit) {
          hotGpus++;
        }
      }
    }

    for (const cr of r.coinRates) {
      const key = `${cr.coin}|${cr.algorithm}`;
      const existing = rateMap.get(key) ?? { coin: cr.coin, algorithm: cr.algorithm, hs: 0, rigs: new Set<string>() };
      existing.hs += cr.hs;
      existing.rigs.add(r.id);
      rateMap.set(key, existing);
    }
  }

  const rateCards = Array.from(rateMap.values())
    .map((v) => ({ coin: v.coin, algorithm: v.algorithm, hs: v.hs, rigs: v.rigs.size }))
    .sort((a, b) => b.rigs - a.rigs || b.hs - a.hs);

  return {
    totalRigs: rows.length,
    onlineRigs,
    offlineRigs: rows.length - onlineRigs,
    issueRigs,
    totalThreads,
    totalGpus,
    hotGpus,
    totalPowerW,
    hasPower,
    dailyCostCny: hasPower ? (totalPowerW / 1000) * 24 * ratePerKwh : null,
    bmcOnlineCount,
    runningInstances,
    rateCards,
  };
}

export function formatDuration(totalSec: number | null): string {
  if (totalSec == null || !Number.isFinite(totalSec) || totalSec < 0) return '—';
  const s = Math.floor(totalSec);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  const rem = s % 60;
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${rem}s`;
  return `${rem}s`;
}

export function formatHashrate(hs: number | null): string {
  if (hs == null || !Number.isFinite(hs)) return '—';
  if (hs >= 1e12) return `${(hs / 1e12).toFixed(2)} TH/s`;
  if (hs >= 1e9) return `${(hs / 1e9).toFixed(2)} GH/s`;
  if (hs >= 1e6) return `${(hs / 1e6).toFixed(2)} MH/s`;
  if (hs >= 1e3) return `${(hs / 1e3).toFixed(2)} KH/s`;
  return `${hs.toFixed(1)} H/s`;
}

export function formatBytes(bytes: number | null | undefined): string {
  if (bytes == null || !Number.isFinite(bytes) || bytes < 0) return '—';
  if (bytes >= 1024 ** 4) return `${(bytes / 1024 ** 4).toFixed(2)} TiB`;
  if (bytes >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(1)} GiB`;
  if (bytes >= 1024 ** 2) return `${(bytes / 1024 ** 2).toFixed(0)} MiB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(0)} KiB`;
  return `${bytes} B`;
}

export interface BatchMachineRow {
  name: string;
  host: string;
  port: number;
  username: string;
  group_name: string;
  tags: string[];
  ssh_password?: string;
  host_key?: string;
  fingerprint?: string;
  probeError?: string;
}

/**
 * Parses CSV lines into batch machine import entries.
 * Supported columns: name,host,port,username,group_name,tags(semicolon-separated),ssh_password
 */
export function parseBatchMachinesCSV(text: string): { rows: BatchMachineRow[]; errors: string[] } {
  const lines = text.split(/\r?\n/);
  const rows: BatchMachineRow[] = [];
  const errors: string[] = [];

  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i].trim();
    if (!raw || raw.startsWith('#')) continue;

    const cols = raw.split(',').map((c) => c.trim());
    if (i === 0 || rows.length === 0) {
      const h0 = (cols[0] || '').toLowerCase();
      const h1 = (cols[1] || '').toLowerCase();
      if ((h0 === 'name' || h0 === '名称') && (h1 === 'host' || h1 === 'ip' || h1 === '地址')) {
        continue;
      }
    }

    const [name, host, portStr, username, groupName, tagsStr, sshPassword] = cols;
    if (!name || !host) {
      errors.push(`第 ${i + 1} 行缺少 name 或 host`);
      continue;
    }

    let port = 22;
    if (portStr) {
      const parsed = Number(portStr);
      if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
        errors.push(`第 ${i + 1} 行端口无效: ${portStr}`);
        continue;
      }
      port = parsed;
    }

    const tags = tagsStr
      ? tagsStr
          .split(';')
          .map((t) => t.trim())
          .filter(Boolean)
      : [];

    rows.push({
      name,
      host,
      port,
      username: username || 'root',
      group_name: groupName || '',
      tags,
      ...(sshPassword ? { ssh_password: sshPassword } : {}),
    });
  }

  if (rows.length > 512) {
    errors.push(`单次最多导入 512 台，当前解析到 ${rows.length} 台`);
    return { rows: rows.slice(0, 512), errors };
  }

  return { rows, errors };
}
