import { FormEvent, useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Copy, Pencil, Plus, Rocket, Settings2, Trash2 } from 'lucide-react';
import { api, safeRandomUUID } from '../../api/client';
import type { components } from '../../api/schema.d.ts';
import { CoinIcon } from '../../components/CoinIcon';
import { WalletModal, type WalletDTO } from '../wallets/WalletsPage';
import {
  MinerDialog,
  defaultConfig,
  defaultMiner,
  type AdapterInfo,
  type MinerDialogState,
} from './MinerDialog';

type FlightSheetDTO = components['schemas']['FlightSheetDTO'];

interface StageDraft {
  instance: string;
  coinSymbol: string;
  walletId: string;
  poolUrlsText: string;
  minerChoice: string;
  miner: MinerDialogState['miner'];
  config: MinerDialogState['config'];
}

function emptyStage(index: number, adapter?: AdapterInfo): StageDraft {
  const id = adapter?.id ?? 'xmrig';
  return {
    instance: `cpu-${index}`,
    coinSymbol: '',
    walletId: '',
    poolUrlsText: '',
    minerChoice: id,
    miner: defaultMiner(adapter),
    config: defaultConfig(id),
  };
}

function parsePoolLines(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

const PAGE_SIZE = 20;

interface FlightSheetsPageProps {
  editSheetId?: string | null;
  onClearEditSheet?: () => void;
}

export function FlightSheetsPage({ editSheetId, onClearEditSheet }: FlightSheetsPageProps) {
  const qc = useQueryClient();
  const [editingSheet, setEditingSheet] = useState<FlightSheetDTO | null>(null);
  const [sheetName, setSheetName] = useState('');
  const [stages, setStages] = useState<StageDraft[]>([emptyStage(1)]);
  const [walletModalStage, setWalletModalStage] = useState<number | null>(null);
  const [minerModalStage, setMinerModalStage] = useState<number | null>(null);
  const [coinFilter, setCoinFilter] = useState('');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  // Apply modal
  const [applySheet, setApplySheet] = useState<FlightSheetDTO | null>(null);
  const [applyTargets, setApplyTargets] = useState<Set<string>>(new Set());
  const [applyCanary, setApplyCanary] = useState(true);

  const { data: sheetsData, isLoading } = useQuery({
    queryKey: ['flight-sheets'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/flight-sheets');
      if (res.error) throw new Error('failed to load flight sheets');
      return res.data;
    },
  });

  const { data: walletsData } = useQuery({
    queryKey: ['wallets'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/wallets');
      if (res.error) throw new Error('failed to load wallets');
      return res.data;
    },
  });

  const { data: coinsData } = useQuery({
    queryKey: ['coins'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/coins');
      if (res.error) throw new Error('failed to load coins');
      return res.data;
    },
  });

  const { data: adaptersData } = useQuery({
    queryKey: ['adapters'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/adapters');
      if (res.error) throw new Error('failed to load adapters');
      return res.data;
    },
  });

  const { data: poolsData } = useQuery({
    queryKey: ['pools'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/pools');
      if (res.error) return null;
      return res.data;
    },
  });

  const poolsCatalog = poolsData?.pools ?? [];

  const { data: machinesData } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('failed to load machines');
      return res.data;
    },
    enabled: Boolean(applySheet),
  });

  const adapters = adaptersData?.adapters ?? [];
  const wallets = walletsData?.wallets ?? [];
  const coins = coinsData?.coins ?? [];
  const sheets = sheetsData?.flight_sheets ?? [];

  const coinById = useMemo(() => {
    const m = new Map<string, string>();
    for (const c of coins) m.set(c.id, c.symbol);
    return m;
  }, [coins]);

  const walletById = useMemo(() => {
    const m = new Map<string, WalletDTO>();
    for (const w of wallets) m.set(w.id, w);
    return m;
  }, [wallets]);

  const symbolOfWallet = (walletId?: string) => {
    if (!walletId) return '';
    const w = walletById.get(walletId);
    if (!w) return '';
    return w.coin_symbol || coinById.get(w.coin_id) || '';
  };

  const coinSymbols = useMemo(() => {
    const s = new Set<string>();
    for (const c of coins) s.add(c.symbol);
    for (const w of wallets) {
      const sym = w.coin_symbol || coinById.get(w.coin_id);
      if (sym) s.add(sym);
    }
    return Array.from(s).sort();
  }, [coins, wallets, coinById]);

  const loadIntoComposer = (sh: FlightSheetDTO, copy = false) => {
    setEditingSheet(copy ? null : sh);
    setSheetName(copy ? `${sh.name} 副本` : sh.name);
    const mapped: StageDraft[] = (sh.tasks ?? []).map((t, idx) => {
      const adapterId = t.miner?.adapter || 'xmrig';
      const pools = t.pool_urls ?? [];
      return {
        instance: t.instance || `cpu-${idx + 1}`,
        coinSymbol: symbolOfWallet(t.wallet_id),
        walletId: t.wallet_id || '',
        poolUrlsText: pools.join('\n'),
        minerChoice: adapterId,
        miner: {
          adapter: adapterId,
          name: t.miner?.name || adapterId,
          version: t.miner?.version || '',
          url: t.miner?.url || '',
          executable: t.miner?.executable || '',
          sha256: t.miner?.sha256 || '',
        },
        config: {
          algorithm: t.config?.algorithm || '',
          wallet_template: t.config?.wallet_template || '%WAL%.%WORKER_NAME%',
          password: t.config?.password || 'x',
          pool_urls: pools,
          api_port: t.config?.api_port ? String(t.config.api_port) : '',
          threads: t.config?.threads ? String(t.config.threads) : '',
          cpus: t.config?.cpus || '',
          extra_args: (t.config?.extra_args ?? []).join(' '),
          user_config:
            typeof t.config?.custom_user_config === 'string' && t.config.custom_user_config.trim()
              ? t.config.custom_user_config
              : t.config?.user_config
                ? JSON.stringify(t.config.user_config, null, 2)
                : '',
        },
      };
    });
    setStages(mapped.length > 0 ? mapped : [emptyStage(1, adapters[0])]);
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  useEffect(() => {
    if (!editSheetId || sheets.length === 0 || walletsData === undefined) return;
    const hit = sheets.find((s) => s.id === editSheetId);
    if (hit) {
      loadIntoComposer(hit, false);
      onClearEditSheet?.();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editSheetId, sheets, wallets]);

  const updateStage = (idx: number, patch: Partial<StageDraft>) => {
    setStages((prev) => prev.map((st, i) => (i === idx ? { ...st, ...patch } : st)));
  };

  const resetComposer = () => {
    setEditingSheet(null);
    setSheetName('');
    setStages([emptyStage(1, adapters[0])]);
  };

  const saveSheet = useMutation({
    mutationFn: async () => {
      const payloadTasks = stages.map((st, idx) => {
        if (!st.walletId) throw new Error(`第 ${idx + 1} 步尚未选择钱包`);
        const poolUrls = parsePoolLines(st.poolUrlsText);
        if (poolUrls.length === 0) throw new Error(`第 ${idx + 1} 步至少需要一个矿池地址`);
        const extraArgs = st.config.extra_args
          .split(/\s+/)
          .map((s) => s.trim())
          .filter(Boolean);
        const adapterId = st.miner.adapter || st.minerChoice;
        const isHiveCustom = adapterId === 'hive-custom';
        let userConfigObj: Record<string, unknown> | undefined;
        let customUserConfig: string | undefined;
        if (st.config.user_config.trim()) {
          if (isHiveCustom) {
            customUserConfig = st.config.user_config;
          } else {
            try {
              const parsed = JSON.parse(st.config.user_config);
              if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
                userConfigObj = parsed as Record<string, unknown>;
              } else {
                throw new Error('not an object');
              }
            } catch {
              throw new Error(`第 ${idx + 1} 步 user_config 必须是合法 JSON 对象`);
            }
          }
        }
        const apiPortNum = st.config.api_port ? Number(st.config.api_port) : undefined;
        const threadsNum = st.config.threads ? Number(st.config.threads) : undefined;
        return {
          ordinal: idx,
          instance: st.instance.trim() || `cpu-${idx + 1}`,
          wallet_id: st.walletId,
          pool_urls: poolUrls,
          miner: {
            adapter: adapterId,
            name: st.miner.name || st.minerChoice,
            url: st.miner.url,
            version: st.miner.version,
            executable: st.miner.executable,
            sha256: st.miner.sha256,
          },
          config: {
            ...(st.config.algorithm ? { algorithm: st.config.algorithm } : {}),
            ...(st.config.wallet_template ? { wallet_template: st.config.wallet_template } : {}),
            ...(st.config.password ? { password: st.config.password } : {}),
            ...(apiPortNum && Number.isInteger(apiPortNum) ? { api_port: apiPortNum } : {}),
            ...(threadsNum && Number.isInteger(threadsNum) ? { threads: threadsNum } : {}),
            ...(st.config.cpus.trim() ? { cpus: st.config.cpus.trim() } : {}),
            ...(extraArgs.length > 0 ? { extra_args: extraArgs } : {}),
            ...(customUserConfig !== undefined ? { custom_user_config: customUserConfig } : {}),
            ...(userConfigObj ? { user_config: userConfigObj } : {}),
          },
        };
      });

      if (editingSheet) {
        const res = await api.PUT('/api/v1/flight-sheets/{id}', {
          params: { path: { id: editingSheet.id } },
          body: {
            name: sheetName.trim(),
            version: editingSheet.version,
            tasks: payloadTasks,
          },
        });
        if (res.error || !res.data) {
          throw new Error(res.response.status === 409 ? '飞行表版本冲突，请刷新后重试' : '更新飞行表失败');
        }
        return res.data;
      }

      const res = await api.POST('/api/v1/flight-sheets', {
        body: { name: sheetName.trim(), tasks: payloadTasks },
      });
      if (res.error || !res.data) throw new Error('创建飞行表失败');
      return res.data;
    },
    onSuccess: (saved) => {
      resetComposer();
      void qc.invalidateQueries({ queryKey: ['flight-sheets'] });
      setFeedback({
        kind: 'ok',
        text: saved.apply_job_id
          ? `飞行表已保存，已自动触发绑定矿机金丝雀灰度下发（任务 ID：${saved.apply_job_id.slice(0, 8)}）`
          : `飞行表「${saved.name}」已保存`,
      });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const deleteSheet = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.DELETE('/api/v1/flight-sheets/{id}', { params: { path: { id } } });
      if (res.error) throw new Error('删除飞行表失败');
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['flight-sheets'] });
      setFeedback({ kind: 'ok', text: '飞行表已删除' });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const applyMutation = useMutation({
    mutationFn: async () => {
      if (!applySheet) throw new Error('未选择飞行表');
      const allMachines = machinesData?.machines ?? [];
      const targets = allMachines
        .filter((m) => applyTargets.has(m.id))
        .map((m) => ({ machine_id: m.id, machine_name: m.name }));
      if (targets.length === 0) throw new Error('请选择目标矿机');
      const res = await api.POST('/api/v1/jobs', {
        body: {
          kind: 'apply',
          action: { sheet_id: applySheet.id },
          canary: applyCanary,
          concurrency: Math.min(8, targets.length),
          idempotency_key: safeRandomUUID(),
          targets,
        },
      });
      if (res.error || !res.data) throw new Error('下发飞行表失败');
      return res.data;
    },
    onSuccess: (job) => {
      setApplySheet(null);
      setApplyTargets(new Set());
      setFeedback({ kind: 'ok', text: `已下发飞行表部署任务 (${job.id.slice(0, 8)})` });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return sheets.filter((sh) => {
      const syms = (sh.tasks ?? []).map((t) => symbolOfWallet(t.wallet_id));
      if (coinFilter && !syms.includes(coinFilter)) return false;
      const hay = `${sh.name} ${syms.join(' ')} ${(sh.tasks ?? []).map((t) => t.miner?.name ?? '').join(' ')}`.toLowerCase();
      return !q || hay.includes(q);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sheets, coinFilter, search, wallets, coins]);

  const maxPage = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  useEffect(() => {
    setPage((p) => Math.min(p, maxPage));
  }, [maxPage]);
  const pageRows = filtered.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);

  const activeAdapterForStage = (st: StageDraft) => adapters.find((a) => a.id === st.minerChoice);

  return (
    <div>
      {feedback && (
        <div className={`alert-banner ${feedback.kind}`} style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>{feedback.text}</span>
          <button className="btn" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      {/* HiveOS Always-Visible 4-Step Inline Composer */}
      <form
        className="flight-composer"
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          if (!sheetName.trim() || saveSheet.isPending) return;
          saveSheet.mutate();
        }}
      >
        <div className="modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <h2 style={{ margin: 0 }}>
              {editingSheet ? `编辑飞行表 · ${editingSheet.name}` : '添加新的飞行表'}
            </h2>
            {editingSheet && <span className="chip-badge">v{editingSheet.version}</span>}
          </div>
          {editingSheet && (
            <button type="button" className="btn" onClick={resetComposer}>取消编辑</button>
          )}
        </div>

        <div className="muted" style={{ fontSize: 12 }}>
          飞行表可批量应用到多台矿机；编辑保存已绑定的飞行表后，服务端自动触发金丝雀灰度 rollout。
        </div>

        {stages.map((st, idx) => {
          const walletsForCoin = wallets.filter(
            (w) => !st.coinSymbol || (w.coin_symbol || coinById.get(w.coin_id)) === st.coinSymbol,
          );
          return (
            <div key={idx} className="flight-stage">
              <div className="stage-num">{idx + 1}</div>
              <div>
                <div className="flight-stage-grid">
                  <div className="form-field">
                    <label className="form-label" style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
                      数字货币
                      {st.coinSymbol && <CoinIcon symbol={st.coinSymbol} size={14} />}
                    </label>
                    <select
                      className="input mono"
                      value={st.coinSymbol}
                      onChange={(e) => updateStage(idx, { coinSymbol: e.target.value, walletId: '' })}
                    >
                      <option value="">选择币种...</option>
                      {coinSymbols.map((sym) => <option key={sym} value={sym}>{sym}</option>)}
                    </select>
                    <button type="button" className="stage-link-btn" onClick={() => setWalletModalStage(idx)}>
                      + 自定义币种 / 钱包
                    </button>
                  </div>

                  <div className="form-field">
                    <label className="form-label">钱包</label>
                    <select
                      className="input"
                      disabled={!st.coinSymbol}
                      value={st.walletId}
                      onChange={(e) => updateStage(idx, { walletId: e.target.value })}
                    >
                      <option value="">选择钱包...</option>
                      {walletsForCoin.map((w) => (
                        <option key={w.id} value={w.id}>{w.name}</option>
                      ))}
                    </select>
                    <button type="button" className="stage-link-btn" onClick={() => setWalletModalStage(idx)}>
                      + 添加钱包
                    </button>
                  </div>

                  <div className="form-field">
                    <label className="form-label">矿池（每行一个，Failover 顺序）</label>
                    <textarea
                      className="textarea"
                      style={{ minHeight: 38, height: 38 }}
                      placeholder="stratum+tcp://pool:3333"
                      value={st.poolUrlsText}
                      onChange={(e) => {
                        const txt = e.target.value;
                        updateStage(idx, {
                          poolUrlsText: txt,
                          config: { ...st.config, pool_urls: parsePoolLines(txt) },
                        });
                      }}
                    />
                    {(() => {
                      const matchingPools = poolsCatalog.filter(
                        (p) => !st.coinSymbol || p.coin.toUpperCase() === st.coinSymbol.toUpperCase(),
                      );
                      if (matchingPools.length === 0) return null;
                      return (
                        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, marginTop: 3 }}>
                          {matchingPools.slice(0, 6).map((p) => (
                            <button
                              key={p.id}
                              type="button"
                              className="stage-link-btn"
                              title={`点击填入 ${p.name} (${p.coin} / ${p.algorithm}) 节点`}
                              onClick={() => {
                                const urls = (p.servers ?? []).map((sv) => sv.url);
                                if (urls.length === 0) return;
                                const nextText = urls.join('\n');
                                updateStage(idx, {
                                  coinSymbol: st.coinSymbol || p.coin,
                                  poolUrlsText: nextText,
                                  config: {
                                    ...st.config,
                                    pool_urls: urls,
                                    algorithm: st.config.algorithm || p.algorithm,
                                  },
                                });
                              }}
                            >
                              + {p.name}{!st.coinSymbol ? `(${p.coin})` : ''}
                            </button>
                          ))}
                        </div>
                      );
                    })()}
                  </div>

                  <div className="form-field">
                    <label className="form-label">挖矿软件</label>
                    <select
                      className="input"
                      value={st.minerChoice}
                      onChange={(e) => {
                        const choice = e.target.value;
                        const ad = adapters.find((a) => a.id === choice);
                        updateStage(idx, {
                          minerChoice: choice,
                          miner: defaultMiner(ad),
                          config: { ...st.config, algorithm: defaultConfig(choice).algorithm },
                        });
                      }}
                    >
                      {(adapters.length > 0
                        ? adapters
                        : [
                            { id: 'xmrig', name: 'XMRig' },
                            { id: 'srbminer', name: 'SRBMiner-Multi' },
                            { id: 'cpuminer-opt', name: 'cpuminer-opt' },
                            { id: 'hive-custom', name: 'HiveOS Custom' },
                          ]
                      ).map((a) => (
                        <option key={a.id} value={a.id}>{a.name}</option>
                      ))}
                    </select>
                    <button type="button" className="stage-link-btn" onClick={() => setMinerModalStage(idx)}>
                      <Settings2 size={12} style={{ verticalAlign: 'middle' }} /> 设定挖矿软件配置
                      {st.miner.version ? ` (${st.miner.version})` : ''}
                    </button>
                  </div>
                </div>

                <div className="toolbar" style={{ marginTop: 8, marginBottom: 0 }}>
                  <span className="muted" style={{ fontSize: 11 }}>实例名：</span>
                  <input
                    className="input mono"
                    style={{ width: 120, padding: '4px 8px', fontSize: 12 }}
                    value={st.instance}
                    onChange={(e) => updateStage(idx, { instance: e.target.value })}
                  />
                  {st.config.algorithm && <span className="chip-badge">{st.config.algorithm}</span>}
                  <div className="toolbar-spacer" />
                  {stages.length > 1 && (
                    <button type="button" className="btn btn-danger" style={{ padding: '4px 8px', fontSize: 12 }} onClick={() => setStages((prev) => prev.filter((_, i) => i !== idx))}>
                      <Trash2 size={12} /> 移除任务
                    </button>
                  )}
                </div>
              </div>
            </div>
          );
        })}

        <div className="toolbar" style={{ marginBottom: 0, justifyContent: 'space-between' }}>
          <button
            type="button"
            className="btn"
            onClick={() => setStages((prev) => [...prev, emptyStage(prev.length + 1, adapters[0])])}
          >
            <Plus size={14} /> 添加挖矿软件
          </button>

          <div className="toolbar" style={{ marginBottom: 0 }}>
            <input
              className="input"
              style={{ width: 240 }}
              placeholder="飞行表名称（如 EPYC-XMR）*"
              value={sheetName}
              onChange={(e) => setSheetName(e.target.value)}
              required
            />
            <button type="submit" className="btn btn-primary" disabled={saveSheet.isPending}>
              {saveSheet.isPending ? '保存中...' : editingSheet ? '保存更新' : '创建飞行表'}
            </button>
          </div>
        </div>
      </form>

      {/* Flight sheets list */}
      <div className="card" style={{ marginBottom: 14 }}>
        <div className="toolbar">
          <button className={`btn ${!coinFilter ? 'btn-primary' : ''}`} onClick={() => { setCoinFilter(''); setPage(1); }}>
            全部 ({sheets.length})
          </button>
          {coinSymbols.map((sym) => (
            <button
              key={sym}
              className={`btn ${coinFilter === sym ? 'btn-primary' : ''}`}
              style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}
              onClick={() => { setCoinFilter(sym); setPage(1); }}
            >
              <CoinIcon symbol={sym} size={14} />
              {sym}
            </button>
          ))}
          <div className="toolbar-spacer" />
          <input
            className="input"
            style={{ maxWidth: 240 }}
            placeholder="搜索飞行表 / 币种 / 矿工"
            value={search}
            onChange={(e) => { setSearch(e.target.value); setPage(1); }}
          />
        </div>

        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>名称</th>
                <th>版本</th>
                <th>任务摘要</th>
                <th>更新时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {isLoading && <tr><td colSpan={5} className="muted">加载中...</td></tr>}
              {!isLoading && pageRows.length === 0 && <tr><td colSpan={5} className="muted">暂无飞行表</td></tr>}
              {pageRows.map((sh) => (
                <tr key={sh.id}>
                  <td style={{ fontWeight: 600 }}>{sh.name}</td>
                  <td className="mono">v{sh.version}</td>
                  <td>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 5 }}>
                      {(sh.tasks ?? []).map((t, i) => {
                        const sym = symbolOfWallet(t.wallet_id) || '?';
                        return (
                          <span key={i} className="chip-badge">
                            <CoinIcon symbol={sym} size={13} />
                            {sym} · {t.miner?.name || t.miner?.adapter}
                          </span>
                        );
                      })}
                    </div>
                  </td>
                  <td className="muted mono">{sh.updated_at}</td>
                  <td>
                    <div className="toolbar" style={{ marginBottom: 0 }}>
                      <button className="btn btn-primary" onClick={() => { setApplySheet(sh); setApplyTargets(new Set()); }}>
                        <Rocket size={13} /> 应用
                      </button>
                      <button className="btn" onClick={() => loadIntoComposer(sh, false)}>
                        <Pencil size={13} /> 编辑
                      </button>
                      <button className="btn" onClick={() => loadIntoComposer(sh, true)}>
                        <Copy size={13} /> 复制
                      </button>
                      <button
                        className="btn btn-danger"
                        disabled={deleteSheet.isPending}
                        onClick={() => {
                          if (window.confirm(`确认删除飞行表 ${sh.name}？`)) deleteSheet.mutate(sh.id);
                        }}
                      >
                        <Trash2 size={13} /> 删除
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {maxPage > 1 && (
          <div className="toolbar" style={{ marginTop: 12, marginBottom: 0, justifyContent: 'flex-end' }}>
            <button className="btn" disabled={page <= 1} onClick={() => setPage((p) => p - 1)}>上一页</button>
            <span className="muted mono">{page} / {maxPage}</span>
            <button className="btn" disabled={page >= maxPage} onClick={() => setPage((p) => p + 1)}>下一页</button>
          </div>
        )}
      </div>

      {/* Adapter Catalog Strip */}
      <div className="kpi-grid">
        {adapters.map((a) => (
          <div key={a.id} className="card" style={{ padding: 12 }}>
            <div style={{ fontWeight: 600 }}>{a.name}</div>
            <div className="muted mono" style={{ fontSize: 11 }}>{a.id} · {a.stats_transport}</div>
            <div style={{ marginTop: 6, display: 'flex', flexWrap: 'wrap', gap: 4 }}>
              <span className="chip-badge cpu">{a.supports_multi_pool ? '多矿池 Failover' : '单池'}</span>
              {(a.releases ?? []).length > 0 && (
                <span className="chip-badge">{a.releases!.length} 官方版本</span>
              )}
            </div>
          </div>
        ))}
      </div>

      {walletModalStage !== null && (
        <WalletModal
          initialCoinSymbol={stages[walletModalStage]?.coinSymbol}
          coinOptions={coinSymbols}
          onClose={() => setWalletModalStage(null)}
          onSaved={(saved, sym) => {
            updateStage(walletModalStage, { coinSymbol: sym, walletId: saved.id });
          }}
        />
      )}

      {minerModalStage !== null && stages[minerModalStage] && (
        <MinerDialog
          adapter={activeAdapterForStage(stages[minerModalStage])}
          initial={{
            miner: stages[minerModalStage].miner,
            config: {
              ...stages[minerModalStage].config,
              pool_urls: parsePoolLines(stages[minerModalStage].poolUrlsText),
            },
          }}
          onClose={() => setMinerModalStage(null)}
          onApply={(next) => {
            updateStage(minerModalStage, {
              miner: next.miner,
              config: next.config,
              poolUrlsText: next.config.pool_urls.join('\n'),
            });
            setMinerModalStage(null);
          }}
        />
      )}

      {applySheet && (
        <div className="modal-overlay" onClick={() => setApplySheet(null)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>应用飞行表 · {applySheet.name}</h2>
              <button className="btn" onClick={() => setApplySheet(null)}>关闭</button>
            </div>
            <div className="table-wrap" style={{ maxHeight: 280, overflowY: 'auto' }}>
              <table className="data-table dense-table">
                <thead>
                  <tr>
                    <th />
                    <th>矿机</th>
                    <th>地址</th>
                    <th>状态</th>
                  </tr>
                </thead>
                <tbody>
                  {(machinesData?.machines ?? []).map((m) => (
                    <tr key={m.id}>
                      <td>
                        <input
                          type="checkbox"
                          checked={applyTargets.has(m.id)}
                          onChange={(e) => {
                            const next = new Set(applyTargets);
                            if (e.target.checked) next.add(m.id);
                            else next.delete(m.id);
                            setApplyTargets(next);
                          }}
                        />
                      </td>
                      <td style={{ fontWeight: 600 }}>{m.name}</td>
                      <td className="mono muted">{m.host}</td>
                      <td>
                        <span className={`badge ${m.status.online ? 'badge-online' : 'badge-offline'}`}>
                          {m.status.online ? '在线' : '离线'}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <label className="checkbox-row">
              <input type="checkbox" checked={applyCanary} onChange={(e) => setApplyCanary(e.target.checked)} />
              启用金丝雀首台灰度验证 (canary)
            </label>
            <div className="modal-footer">
              <button className="btn" onClick={() => setApplySheet(null)}>取消</button>
              <button
                className="btn btn-primary"
                disabled={applyTargets.size === 0 || applyMutation.isPending}
                onClick={() => applyMutation.mutate()}
              >
                {applyMutation.isPending ? '下发中...' : `应用到 ${applyTargets.size} 台矿机`}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
