import { FormEvent, useState } from 'react';
import { Zap } from 'lucide-react';
import type { components } from '../../api/schema.d.ts';

export type OCProfile = components['schemas']['OCProfile'];
export type GPUOCOverride = components['schemas']['GPUOCOverride'];

interface OCEditorModalProps {
  title: string;
  subtitle?: string;
  initial?: OCProfile | Record<string, unknown> | null;
  focusGpu?: { key: string; label: string };
  showApplyNow?: boolean;
  defaultApplyNow?: boolean;
  saving?: boolean;
  onSave: (profile: OCProfile, applyNow: boolean) => void;
  onClose: () => void;
}

function toStr(v: unknown): string {
  return typeof v === 'number' && Number.isFinite(v) ? String(v) : '';
}

function toOptInt(s: string): number | undefined {
  const trimmed = s.trim();
  if (!trimmed) return undefined;
  const n = Number(trimmed);
  return Number.isFinite(n) ? Math.trunc(n) : undefined;
}

function parseInitialProfile(raw?: OCProfile | Record<string, unknown> | null): OCProfile {
  if (!raw || typeof raw !== 'object') {
    return { enabled: false };
  }
  const obj = raw as Record<string, unknown>;
  return {
    enabled: Boolean(obj.enabled),
    nvidia: obj.nvidia as OCProfile['nvidia'],
    amd: obj.amd as OCProfile['amd'],
    cpu: obj.cpu as OCProfile['cpu'],
    per_gpu: (obj.per_gpu as OCProfile['per_gpu']) ?? undefined,
  };
}

export function summarizeOCProfile(raw?: unknown): string {
  if (!raw || typeof raw !== 'object') return '未配置';
  const p = raw as OCProfile;
  if (!p.enabled) return '已禁用';
  const parts: string[] = [];
  if (p.nvidia) {
    const sub: string[] = [];
    if (p.nvidia.power_limit_w != null) sub.push(`PL ${p.nvidia.power_limit_w}W`);
    if (p.nvidia.lock_core_mhz != null) sub.push(`C:${p.nvidia.lock_core_mhz}`);
    if (p.nvidia.lock_mem_mhz != null) sub.push(`M:${p.nvidia.lock_mem_mhz}`);
    if (p.nvidia.fan_pct != null) sub.push(`F:${p.nvidia.fan_pct}%`);
    if (sub.length > 0) parts.push(`NV[${sub.join(' ')}]`);
  }
  if (p.amd) {
    const sub: string[] = [];
    if (p.amd.power_limit_w != null) sub.push(`PL ${p.amd.power_limit_w}W`);
    if (p.amd.core_clock_mhz != null) sub.push(`C:${p.amd.core_clock_mhz}`);
    if (p.amd.mem_clock_mhz != null) sub.push(`M:${p.amd.mem_clock_mhz}`);
    if (p.amd.fan_pct != null) sub.push(`F:${p.amd.fan_pct}%`);
    if (sub.length > 0) parts.push(`AMD[${sub.join(' ')}]`);
  }
  if (p.cpu) {
    const sub: string[] = [];
    if (p.cpu.governor) sub.push(p.cpu.governor);
    if (p.cpu.huge_pages != null) sub.push(`HP:${p.cpu.huge_pages}`);
    if (sub.length > 0) parts.push(`CPU[${sub.join(' ')}]`);
  }
  const overrideCount = p.per_gpu ? Object.keys(p.per_gpu).length : 0;
  if (overrideCount > 0) parts.push(`单卡覆盖×${overrideCount}`);
  return parts.length > 0 ? parts.join(' · ') : '已启用（无参数）';
}

export function OCEditorModal({
  title,
  subtitle,
  initial,
  focusGpu,
  showApplyNow = false,
  defaultApplyNow = true,
  saving = false,
  onSave,
  onClose,
}: OCEditorModalProps) {
  const base = parseInitialProfile(initial);
  const [enabled, setEnabled] = useState(base.enabled || Boolean(focusGpu));
  const [applyNow, setApplyNow] = useState(defaultApplyNow);

  // Global NVIDIA
  const [nvCoreOff, setNvCoreOff] = useState(toStr(base.nvidia?.core_offset_mhz));
  const [nvLockCore, setNvLockCore] = useState(toStr(base.nvidia?.lock_core_mhz));
  const [nvMemOff, setNvMemOff] = useState(toStr(base.nvidia?.mem_offset_mhz));
  const [nvLockMem, setNvLockMem] = useState(toStr(base.nvidia?.lock_mem_mhz));
  const [nvPL, setNvPL] = useState(toStr(base.nvidia?.power_limit_w));
  const [nvFan, setNvFan] = useState(toStr(base.nvidia?.fan_pct));

  // Global AMD
  const [amdCore, setAmdCore] = useState(toStr(base.amd?.core_clock_mhz));
  const [amdCoreVdd, setAmdCoreVdd] = useState(toStr(base.amd?.core_vdd_mv));
  const [amdMem, setAmdMem] = useState(toStr(base.amd?.mem_clock_mhz));
  const [amdMemVdd, setAmdMemVdd] = useState(toStr(base.amd?.mem_vdd_mv));
  const [amdPL, setAmdPL] = useState(toStr(base.amd?.power_limit_w));
  const [amdFan, setAmdFan] = useState(toStr(base.amd?.fan_pct));

  // CPU
  const [cpuGov, setCpuGov] = useState(base.cpu?.governor ?? '');
  const [cpuHP, setCpuHP] = useState(toStr(base.cpu?.huge_pages));
  const [cpuMSR, setCpuMSR] = useState(Boolean(base.cpu?.msr));

  // Focused single-GPU override
  const gpuOv: GPUOCOverride = (focusGpu && base.per_gpu?.[focusGpu.key]) || {};
  const [gCoreOff, setGCoreOff] = useState(toStr(gpuOv.core_offset_mhz));
  const [gLockCore, setGLockCore] = useState(toStr(gpuOv.lock_core_mhz));
  const [gMemOff, setGMemOff] = useState(toStr(gpuOv.mem_offset_mhz));
  const [gLockMem, setGLockMem] = useState(toStr(gpuOv.lock_mem_mhz));
  const [gCoreVdd, setGCoreVdd] = useState(toStr(gpuOv.core_vdd_mv));
  const [gMemVdd, setGMemVdd] = useState(toStr(gpuOv.mem_vdd_mv));
  const [gPL, setGPL] = useState(toStr(gpuOv.power_limit_w));
  const [gFan, setGFan] = useState(toStr(gpuOv.fan_pct));

  const cleanObj = <T extends Record<string, unknown>>(obj: T): T | undefined => {
    const entries = Object.entries(obj).filter(([, v]) => v !== undefined && v !== '');
    return entries.length > 0 ? (Object.fromEntries(entries) as T) : undefined;
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (focusGpu) {
      const ov = cleanObj<GPUOCOverride>({
        core_offset_mhz: toOptInt(gCoreOff),
        lock_core_mhz: toOptInt(gLockCore),
        mem_offset_mhz: toOptInt(gMemOff),
        lock_mem_mhz: toOptInt(gLockMem),
        core_vdd_mv: toOptInt(gCoreVdd),
        mem_vdd_mv: toOptInt(gMemVdd),
        power_limit_w: toOptInt(gPL),
        fan_pct: toOptInt(gFan),
      });
      const nextPerGpu: Record<string, GPUOCOverride> = { ...(base.per_gpu ?? {}) };
      if (ov) nextPerGpu[focusGpu.key] = ov;
      else delete nextPerGpu[focusGpu.key];
      onSave(
        {
          ...base,
          enabled,
          ...(Object.keys(nextPerGpu).length > 0 ? { per_gpu: nextPerGpu } : { per_gpu: undefined }),
        },
        applyNow,
      );
      return;
    }

    const nvidia = cleanObj<NonNullable<OCProfile['nvidia']>>({
      core_offset_mhz: toOptInt(nvCoreOff),
      lock_core_mhz: toOptInt(nvLockCore),
      mem_offset_mhz: toOptInt(nvMemOff),
      lock_mem_mhz: toOptInt(nvLockMem),
      power_limit_w: toOptInt(nvPL),
      fan_pct: toOptInt(nvFan),
    });
    const amd = cleanObj<NonNullable<OCProfile['amd']>>({
      core_clock_mhz: toOptInt(amdCore),
      core_vdd_mv: toOptInt(amdCoreVdd),
      mem_clock_mhz: toOptInt(amdMem),
      mem_vdd_mv: toOptInt(amdMemVdd),
      power_limit_w: toOptInt(amdPL),
      fan_pct: toOptInt(amdFan),
    });
    const cpu = cleanObj<NonNullable<OCProfile['cpu']>>({
      governor: cpuGov || undefined,
      huge_pages: toOptInt(cpuHP),
      msr: cpuMSR || undefined,
    });
    onSave(
      {
        enabled,
        ...(nvidia ? { nvidia } : {}),
        ...(amd ? { amd } : {}),
        ...(cpu ? { cpu } : {}),
        ...(base.per_gpu && Object.keys(base.per_gpu).length > 0 ? { per_gpu: base.per_gpu } : {}),
      },
      applyNow,
    );
  };

  return (
    <div className="modal-overlay" onClick={onClose}>
      <form className="modal-dialog wide" onClick={(e) => e.stopPropagation()} onSubmit={handleSubmit}>
        <div className="modal-header">
          <div>
            <h2 style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <Zap size={15} style={{ color: 'var(--warn)' }} />
              {title}
            </h2>
            {subtitle && <div className="muted" style={{ fontSize: 11.5, marginTop: 2 }}>{subtitle}</div>}
          </div>
          <button type="button" className="btn btn-sm" onClick={onClose}>关闭</button>
        </div>

        <label className="checkbox-row">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
          <strong>启用此超频配置</strong>
        </label>

        {focusGpu ? (
          <div className="card" style={{ background: 'var(--bg-input)', padding: 12 }}>
            <div className="kpi-label" style={{ marginBottom: 8 }}>
              单卡覆盖 · <span className="mono">{focusGpu.label} ({focusGpu.key})</span>
            </div>
            <div className="form-grid">
              <div className="form-field"><label className="form-label">核心偏移 (MHz, NVIDIA)</label><input className="input mono" value={gCoreOff} onChange={(e) => setGCoreOff(e.target.value)} placeholder="留空沿用全局" /></div>
              <div className="form-field"><label className="form-label">锁核心频率 (MHz, 0=重置)</label><input className="input mono" value={gLockCore} onChange={(e) => setGLockCore(e.target.value)} placeholder="例如 1450" /></div>
              <div className="form-field"><label className="form-label">显存偏移 (MHz, NVIDIA)</label><input className="input mono" value={gMemOff} onChange={(e) => setGMemOff(e.target.value)} placeholder="例如 1200" /></div>
              <div className="form-field"><label className="form-label">锁显存频率 (MHz, 0=重置)</label><input className="input mono" value={gLockMem} onChange={(e) => setGLockMem(e.target.value)} placeholder="例如 810" /></div>
              <div className="form-field"><label className="form-label">核心电压 (mV, AMD)</label><input className="input mono" value={gCoreVdd} onChange={(e) => setGCoreVdd(e.target.value)} placeholder="例如 750" /></div>
              <div className="form-field"><label className="form-label">显存电压 (mV, AMD)</label><input className="input mono" value={gMemVdd} onChange={(e) => setGMemVdd(e.target.value)} placeholder="例如 1300" /></div>
              <div className="form-field"><label className="form-label">功耗上限 PL (W)</label><input className="input mono" value={gPL} onChange={(e) => setGPL(e.target.value)} placeholder="例如 180" /></div>
              <div className="form-field"><label className="form-label">静态风扇 (%)</label><input className="input mono" value={gFan} onChange={(e) => setGFan(e.target.value)} placeholder="0-100（留空交给 AutoFan）" /></div>
            </div>
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div className="card" style={{ background: 'var(--bg-input)', padding: 12 }}>
              <div className="kpi-label" style={{ marginBottom: 8 }}>NVIDIA 全局超频（nvidia-smi / nvidia-settings）</div>
              <div className="form-grid">
                <div className="form-field"><label className="form-label">锁核心频率 (MHz, 0=重置)</label><input className="input mono" value={nvLockCore} onChange={(e) => setNvLockCore(e.target.value)} placeholder="1450" /></div>
                <div className="form-field"><label className="form-label">核心偏移 (MHz)</label><input className="input mono" value={nvCoreOff} onChange={(e) => setNvCoreOff(e.target.value)} placeholder="100" /></div>
                <div className="form-field"><label className="form-label">锁显存频率 (MHz, 0=重置)</label><input className="input mono" value={nvLockMem} onChange={(e) => setNvLockMem(e.target.value)} placeholder="810" /></div>
                <div className="form-field"><label className="form-label">显存偏移 (MHz)</label><input className="input mono" value={nvMemOff} onChange={(e) => setNvMemOff(e.target.value)} placeholder="1000" /></div>
                <div className="form-field"><label className="form-label">功耗墙 PL (W)</label><input className="input mono" value={nvPL} onChange={(e) => setNvPL(e.target.value)} placeholder="200" /></div>
                <div className="form-field"><label className="form-label">静态风扇 (%)</label><input className="input mono" value={nvFan} onChange={(e) => setNvFan(e.target.value)} placeholder="留空交给 AutoFan" /></div>
              </div>
            </div>

            <div className="card" style={{ background: 'var(--bg-input)', padding: 12 }}>
              <div className="kpi-label" style={{ marginBottom: 8 }}>AMD 全局超频（sysfs hwmon / pp_od_clk_voltage）</div>
              <div className="form-grid">
                <div className="form-field"><label className="form-label">核心频率 (MHz)</label><input className="input mono" value={amdCore} onChange={(e) => setAmdCore(e.target.value)} placeholder="1300" /></div>
                <div className="form-field"><label className="form-label">核心电压 VDD (mV)</label><input className="input mono" value={amdCoreVdd} onChange={(e) => setAmdCoreVdd(e.target.value)} placeholder="750" /></div>
                <div className="form-field"><label className="form-label">显存频率 (MHz)</label><input className="input mono" value={amdMem} onChange={(e) => setAmdMem(e.target.value)} placeholder="2000" /></div>
                <div className="form-field"><label className="form-label">显存电压 (mV)</label><input className="input mono" value={amdMemVdd} onChange={(e) => setAmdMemVdd(e.target.value)} placeholder="1300" /></div>
                <div className="form-field"><label className="form-label">功耗上限 (W)</label><input className="input mono" value={amdPL} onChange={(e) => setAmdPL(e.target.value)} placeholder="120" /></div>
                <div className="form-field"><label className="form-label">静态风扇 (%)</label><input className="input mono" value={amdFan} onChange={(e) => setAmdFan(e.target.value)} placeholder="60" /></div>
              </div>
            </div>

            <div className="card" style={{ background: 'var(--bg-input)', padding: 12 }}>
              <div className="kpi-label" style={{ marginBottom: 8 }}>Ubuntu CPU 调优</div>
              <div className="form-grid">
                <div className="form-field">
                  <label className="form-label">调频器 (Governor)</label>
                  <select className="input mono" value={cpuGov} onChange={(e) => setCpuGov(e.target.value)}>
                    <option value="">不修改</option>
                    <option value="performance">performance</option>
                    <option value="schedutil">schedutil</option>
                    <option value="ondemand">ondemand</option>
                    <option value="powersave">powersave</option>
                    <option value="conservative">conservative</option>
                  </select>
                </div>
                <div className="form-field">
                  <label className="form-label">HugePages 数量</label>
                  <input className="input mono" value={cpuHP} onChange={(e) => setCpuHP(e.target.value)} placeholder="例如 1280" />
                </div>
                <div className="form-field full">
                  <label className="checkbox-row">
                    <input type="checkbox" checked={cpuMSR} onChange={(e) => setCpuMSR(e.target.checked)} />
                    标记启用 MSR 优化（供 XMRig / SRBMiner CPU 挖矿使用）
                  </label>
                </div>
              </div>
            </div>
          </div>
        )}

        <div className="modal-footer" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          {showApplyNow ? (
            <label className="checkbox-row">
              <input type="checkbox" checked={applyNow} onChange={(e) => setApplyNow(e.target.checked)} />
              保存后立即向目标矿机下发执行 (apply_now)
            </label>
          ) : (
            <span />
          )}
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" className="btn" onClick={onClose}>取消</button>
            <button type="submit" className="btn btn-primary" disabled={saving}>
              {saving ? '保存中...' : '保存超频配置'}
            </button>
          </div>
        </div>
      </form>
    </div>
  );
}
