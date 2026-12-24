import { describe, expect, it } from 'vitest';
import { computeFarmSummary, deriveMachineRow, formatBytes, formatDuration, formatHashrate, parseBatchMachinesCSV } from './model';
import { inferMinerName } from '../flights/MinerDialog';
import { safeRandomUUID } from '../../api/client';

describe('fleet model derivation', () => {
  it('preserves last hardware snapshot and ticks live offline duration', () => {
    const base = Date.parse('2026-12-22T12:00:00Z');
    const row = deriveMachineRow(
      {
        id: 'm1',
        name: 'rig-01',
        host: '10.0.0.10',
        group_name: 'A区',
        tags: [],
        is_controller: false,
        status: {
          online: false,
          offline_since: '2026-12-22T11:58:15Z',
          offline_reason: 'heartbeat_timeout',
          last_online_at: '2026-12-22T11:58:15Z',
          agent_version: '2.0.0',
          hardware: { arch: 'amd64', cpu: { logical_cpus: 32 }, gpus: [{ id: 'nv-0' }, { id: 'nv-1' }] },
          system: { gpus: [{ id: 'nv-0', model: 'RTX 4090', temp_c: 0, power_w: 0 }] },
          mining: [{ instance: 'cpu', stats: { hashrate_hs: 12500 } }],
          power: { watts: 420 },
          sensor_count: 14,
        },
      },
      base,
    );

    expect(row.online).toBe(false);
    expect(row.offlineDurationSec).toBe(105);
    expect(formatDuration(row.offlineDurationSec)).toBe('1m 45s');
    expect(row.hardwareSummary).toBe('amd64 · 32C · 2 GPU');
    expect(row.sensorCount).toBe(14);
    expect(row.gpus[0].tempC).toBe(0);
    expect(formatHashrate(row.totalHashrateHS)).toBe('12.50 KH/s');
  });

  it('produces valid UUIDv4 via safeRandomUUID fallback', () => {
    const id = safeRandomUUID();
    expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  });

  it('parses batch machine CSV with header, tags, comments, and validation errors', () => {
    const csv = [
      'name,host,port,username,group_name,tags,ssh_password',
      '# comment line',
      'rig-01,10.0.0.11,2222,ubuntu,A区,epyc;watercool,secret1',
      'rig-02,10.0.0.12,,,B区,,',
      'bad-port,10.0.0.13,99999,root,A区,,',
      'missing-host,,22,root,A区,,',
    ].join('\n');

    const { rows, errors } = parseBatchMachinesCSV(csv);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toEqual({
      name: 'rig-01',
      host: '10.0.0.11',
      port: 2222,
      username: 'ubuntu',
      group_name: 'A区',
      tags: ['epyc', 'watercool'],
      ssh_password: 'secret1',
    });
    expect(rows[1]).toEqual({
      name: 'rig-02',
      host: '10.0.0.12',
      port: 22,
      username: 'root',
      group_name: 'B区',
      tags: [],
    });
    expect(errors).toHaveLength(2);
  });

  it('computes HiveOS farm summary across coins, hot GPUs, issues, and power cost', () => {
    const base = Date.parse('2026-12-22T12:00:00Z');
    const r1 = deriveMachineRow(
      {
        id: 'm1',
        name: 'rig-01',
        host: '10.0.0.10',
        group_name: 'A',
        tags: [],
        is_controller: false,
        bmc_config: { provider: 'redfish' },
        policy: { gpu_temp_limit_c: 80 },
        status: {
          online: true,
          power_observed_at: '2026-12-22T11:59:30Z',
          power: { watts: 1000 },
          system: {
            logical_cpus: 64,
            gpus: [
              { id: 'nv-0', temp_c: 82 },
              { id: 'nv-1', temp_c: 65 },
            ],
          },
          mining: [
            {
              instance: 'cpu',
              phase: 'running',
              process_alive: true,
              stats: { coin: 'XMR', algorithm: 'rx/0', hashrate_hs: 25000, uptime_sec: 3600 },
            },
          ],
        },
      },
      base,
    );
    const r2 = deriveMachineRow(
      {
        id: 'm2',
        name: 'rig-02',
        host: '10.0.0.11',
        group_name: 'A',
        tags: [],
        is_controller: false,
        status: {
          online: false,
          offline_since: '2026-12-22T11:55:00Z',
          offline_reason: 'heartbeat_timeout',
        },
      },
      base,
    );

    const summary = computeFarmSummary([r1, r2], 0.5);
    expect(summary.totalRigs).toBe(2);
    expect(summary.onlineRigs).toBe(1);
    expect(summary.offlineRigs).toBe(1);
    expect(summary.totalThreads).toBe(64);
    expect(summary.totalGpus).toBe(2);
    expect(summary.hotGpus).toBe(1);
    expect(summary.bmcOnlineCount).toBe(1);
    expect(summary.runningInstances).toBe(1);
    expect(summary.issueRigs).toBe(2);
    expect(summary.dailyCostCny).toBeCloseTo(12, 4);
    expect(summary.rateCards).toEqual([{ coin: 'XMR', algorithm: 'rx/0', hs: 25000, rigs: 1 }]);
    expect(formatBytes(1024 ** 3 * 32)).toBe('32.0 GiB');
  });

  it('infers custom miner package name from release archive URL', () => {
    expect(inferMinerName('https://example.com/dl/xmrig-6.26.0-linux-static-x64.tar.gz')).toBe('xmrig');
    expect(inferMinerName('https://example.com/dl/SRBMiner-Multi-3-4-6-Linux.tar.gz')).toBe('SRBMiner-Multi');
    expect(inferMinerName('not-a-url')).toBe('');
  });

  it('merges 8-GPU static inventory, maps per-GPU hashrates by PCI bus, sums GPU power, and falls back offline', () => {
    const base = Date.parse('2026-12-22T12:00:00Z');
    const row = deriveMachineRow(
      {
        id: 'm-8gpu',
        name: '001',
        host: '192.168.1.68',
        group_name: '5700',
        tags: [],
        is_controller: false,
        status: {
          online: true,
          hardware: {
            gpu_drivers: { nvidia: '610.43.03', amd: '5.7.3' },
            cpu: { model: 'Intel Xeon E5-2676 v3', logical_cpus: 48, aes: true },
            gpus: [
              {
                id: 'nv-0',
                bus: 0x01,
                bus_id: '01:00.0',
                vendor: 'nvidia',
                sub_vendor: 'NVIDIA',
                model: 'GA100 [CMP 170HX 8GB]',
                vram_mb: 65536,
                vbios: '92.00.6D.00.0A',
                mem_vendor: 'Hynix',
                mem_type: 'HBM2',
                power_min_w: 100,
                power_default_w: 250,
                power_max_w: 300,
              },
              {
                id: 'nv-1',
                bus: 0x82,
                bus_id: '82:00.0',
                vendor: 'nvidia',
                sub_vendor: 'NVIDIA',
                model: 'GA100 [CMP 170HX 8GB]',
                vram_mb: 65536,
                vbios: '92.00.6D.00.0A',
                mem_vendor: 'Hynix',
                mem_type: 'HBM2',
                power_min_w: 100,
                power_default_w: 250,
                power_max_w: 300,
              },
            ],
          },
          system: {
            gpus: [
              { id: 'nv-0', bus: 0x01, temp_c: 55, power_w: 175 },
              { id: 'nv-1', bus: 0x82, temp_c: 58, power_w: 180 },
            ],
          },
          mining: [
            {
              instance: 'gpu',
              stats: {
                hashrate_hs: 320_000_000,
                gpu_hs: [
                  { bus: 0x82, hs: 162_000_000 },
                  { bus: 0x01, hs: 158_000_000 },
                ],
              },
            },
          ],
        },
      },
      base,
    );

    expect(row.powerW).toBe(355);
    expect(row.gpuDrivers).toHaveLength(2);
    expect(row.gpus[0].busId).toBe('01:00.0');
    expect(row.gpus[0].memVendor).toBe('Hynix');
    expect(row.gpus[0].memType).toBe('HBM2');
    expect(row.gpus[0].vbios).toBe('92.00.6D.00.0A');
    expect(row.gpus[0].powerMinW).toBe(100);
    expect(row.gpus[0].powerDefaultW).toBe(250);
    expect(row.gpus[0].powerMaxW).toBe(300);
    expect(row.gpus[0].hashrateHS).toBe(158_000_000);
    expect(row.gpus[1].hashrateHS).toBe(162_000_000);

    // Offline fallback uses hardware.gpus when system.gpus is absent
    const offlineRow = deriveMachineRow(
      {
        id: 'm-off',
        name: '002',
        host: '192.168.1.69',
        group_name: '5700',
        tags: [],
        is_controller: false,
        status: {
          online: false,
          hardware: {
            gpu_drivers: { nvidia: '610.43.03' },
            gpus: [{ id: 'nv-0', bus: 0x01, bus_id: '01:00.0', vendor: 'nvidia', model: 'RTX 3070 Ti', vram_mb: 8192 }],
          },
        },
      },
      base,
    );
    expect(offlineRow.gpus).toHaveLength(1);
    expect(offlineRow.gpus[0].model).toBe('RTX 3070 Ti');
    expect(offlineRow.gpuDrivers[0]).toEqual({ prefix: 'N', isAMD: false, version: '610.43.03' });
  });
});
