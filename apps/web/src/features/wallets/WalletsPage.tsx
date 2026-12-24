import { FormEvent, useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import type { components } from '../../api/schema.d.ts';
import { CoinIcon } from '../../components/CoinIcon';

export type WalletDTO = components['schemas']['WalletDTO'];

interface WalletModalProps {
  wallet?: WalletDTO | null;
  initialCoinSymbol?: string;
  coinOptions: string[];
  onClose: () => void;
  onSaved?: (saved: WalletDTO, coinSymbol: string) => void;
}

export function WalletModal({
  wallet,
  initialCoinSymbol = '',
  coinOptions,
  onClose,
  onSaved,
}: WalletModalProps) {
  const qc = useQueryClient();
  const extra = (wallet?.extra ?? {}) as Record<string, unknown>;
  const [coinSymbol, setCoinSymbol] = useState(
    (wallet?.coin_symbol || initialCoinSymbol || '').toUpperCase(),
  );
  const [address, setAddress] = useState(wallet?.address ?? '');
  const [name, setName] = useState(wallet?.name ?? '');
  const [source, setSource] = useState(typeof extra.source === 'string' ? extra.source : '');
  const [notes, setNotes] = useState(typeof extra.notes === 'string' ? extra.notes : '');
  const [errMsg, setErrMsg] = useState('');

  const saveMutation = useMutation({
    mutationFn: async () => {
      setErrMsg('');
      const sym = coinSymbol.trim().toUpperCase();
      if (!sym || !address.trim() || !name.trim()) {
        throw new Error('请填写币种、地址与钱包名称');
      }
      const nextExtra: Record<string, unknown> = {
        ...(wallet?.extra ?? {}),
        source: source.trim(),
        notes: notes.trim(),
      };
      if (wallet) {
        const res = await api.PUT('/api/v1/wallets/{id}', {
          params: { path: { id: wallet.id } },
          body: {
            revision: wallet.revision,
            name: name.trim(),
            coin_symbol: sym,
            address: address.trim(),
            extra: nextExtra,
          },
        });
        if (res.error || !res.data) {
          throw new Error(res.response.status === 409 ? '钱包版本冲突，请刷新后重试' : '更新钱包失败');
        }
        return { saved: res.data, sym };
      }

      const res = await api.POST('/api/v1/wallets', {
        body: {
          name: name.trim(),
          coin_symbol: sym,
          address: address.trim(),
          extra: nextExtra,
        },
      });
      if (res.error || !res.data) throw new Error('创建钱包失败');
      return { saved: res.data, sym };
    },
    onSuccess: ({ saved, sym }) => {
      void qc.invalidateQueries({ queryKey: ['wallets'] });
      void qc.invalidateQueries({ queryKey: ['coins'] });
      onSaved?.(saved, sym);
      onClose();
    },
    onError: (e: Error) => setErrMsg(e.message),
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (saveMutation.isPending) return;
    saveMutation.mutate();
  };

  return (
    <div className="modal-overlay" onClick={onClose}>
      <form className="modal-dialog" onClick={(e) => e.stopPropagation()} onSubmit={handleSubmit}>
        <div className="modal-header">
          <h2>{wallet ? `编辑钱包 · ${wallet.name}` : '添加钱包'}</h2>
          <button type="button" className="btn" onClick={onClose}>关闭</button>
        </div>

        {errMsg && <div className="alert-banner error">{errMsg}</div>}

        <div className="form-field">
          <label className="form-label">数字货币（输入新符号将自动创建币种） *</label>
          <input
            className="input mono"
            list="oasis-coin-symbols"
            placeholder="例如 XMR、ZEPH"
            value={coinSymbol}
            onChange={(e) => setCoinSymbol(e.target.value.toUpperCase())}
            required
          />
          <datalist id="oasis-coin-symbols">
            {coinOptions.map((c) => <option key={c} value={c} />)}
          </datalist>
        </div>

        <div className="form-field">
          <label className="form-label">收款地址 / 矿池账号 *</label>
          <textarea
            className="textarea"
            style={{ minHeight: 74 }}
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            required
          />
        </div>

        <div className="form-grid">
          <div className="form-field">
            <label className="form-label">钱包名称 *</label>
            <input
              className="input"
              placeholder="例如：交易所 XMR"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
            />
          </div>
          <div className="form-field">
            <label className="form-label">来源（可选）</label>
            <input
              className="input"
              placeholder="交易所、冷钱包或矿池账号"
              value={source}
              onChange={(e) => setSource(e.target.value)}
            />
          </div>
        </div>

        <div className="form-field">
          <label className="form-label">备注（可选）</label>
          <input className="input" value={notes} onChange={(e) => setNotes(e.target.value)} />
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onClose}>取消</button>
          <button type="submit" className="btn btn-primary" disabled={saveMutation.isPending}>
            {saveMutation.isPending ? '保存中...' : wallet ? '保存' : '创建钱包'}
          </button>
        </div>
      </form>
    </div>
  );
}

const PAGE_SIZE = 20;

export function WalletsPage() {
  const qc = useQueryClient();
  const [coinFilter, setCoinFilter] = useState('');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [editing, setEditing] = useState<WalletDTO | 'new' | null>(null);
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  const { data: walletsData, isLoading } = useQuery({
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

  const coinById = useMemo(() => {
    const m = new Map<string, string>();
    for (const c of coinsData?.coins ?? []) m.set(c.id, c.symbol);
    return m;
  }, [coinsData]);

  const wallets = walletsData?.wallets ?? [];
  const symbols = useMemo(() => {
    const s = new Set<string>();
    for (const c of coinsData?.coins ?? []) s.add(c.symbol);
    for (const w of wallets) {
      const sym = w.coin_symbol || coinById.get(w.coin_id);
      if (sym) s.add(sym);
    }
    return Array.from(s).sort();
  }, [coinsData, wallets, coinById]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return wallets.filter((w) => {
      const sym = w.coin_symbol || coinById.get(w.coin_id) || '';
      if (coinFilter && sym !== coinFilter) return false;
      const ex = (w.extra ?? {}) as Record<string, unknown>;
      const hay = `${w.name} ${sym} ${w.address} ${String(ex.source ?? '')} ${String(ex.notes ?? '')}`.toLowerCase();
      return !q || hay.includes(q);
    });
  }, [wallets, coinFilter, search, coinById]);

  const maxPage = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  useEffect(() => {
    setPage((p) => Math.min(p, maxPage));
  }, [maxPage]);
  const pageRows = filtered.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);

  const deleteMutation = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.DELETE('/api/v1/wallets/{id}', { params: { path: { id } } });
      if (res.error) throw new Error('删除钱包失败（可能正被飞行表引用）');
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '钱包已删除' });
      void qc.invalidateQueries({ queryKey: ['wallets'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>钱包</h1>
          <span className="muted" style={{ fontSize: 12 }}>
            输入新币种符号自动创建币种；飞行表按币种联动筛选钱包
          </span>
        </div>
        <button className="btn btn-primary" onClick={() => setEditing('new')}>
          <Plus size={14} /> 添加钱包
        </button>
      </div>

      {feedback && (
        <div className={`alert-banner ${feedback.kind}`} style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>{feedback.text}</span>
          <button className="btn" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      <div className="card">
        <div className="toolbar">
          <button className={`btn ${!coinFilter ? 'btn-primary' : ''}`} onClick={() => { setCoinFilter(''); setPage(1); }}>
            全部 ({wallets.length})
          </button>
          {symbols.map((sym) => (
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
            placeholder="搜索名称 / 币种 / 地址 / 来源"
            value={search}
            onChange={(e) => { setSearch(e.target.value); setPage(1); }}
          />
        </div>

        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>币种</th>
                <th>名称 / 来源</th>
                <th>地址</th>
                <th>备注</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {isLoading && <tr><td colSpan={5} className="muted">加载中...</td></tr>}
              {!isLoading && pageRows.length === 0 && <tr><td colSpan={5} className="muted">暂无匹配钱包</td></tr>}
              {pageRows.map((w) => {
                const sym = w.coin_symbol || coinById.get(w.coin_id) || '—';
                const ex = (w.extra ?? {}) as Record<string, unknown>;
                return (
                  <tr key={w.id}>
                    <td>
                      <span className="chip-badge coin">
                        <CoinIcon symbol={sym} size={14} />
                        {sym}
                      </span>
                    </td>
                    <td>
                      <div style={{ fontWeight: 600 }}>{w.name}</div>
                      {Boolean(ex.source) && <div className="muted" style={{ fontSize: 11 }}>{String(ex.source)}</div>}
                    </td>
                    <td className="mono muted" style={{ maxWidth: 360, overflow: 'hidden', textOverflow: 'ellipsis' }}>
                      {w.address}
                    </td>
                    <td className="muted">{typeof ex.notes === 'string' && ex.notes ? ex.notes : '—'}</td>
                    <td>
                      <div className="toolbar" style={{ marginBottom: 0 }}>
                        <button className="btn" onClick={() => setEditing(w)}><Pencil size={13} /> 编辑</button>
                        <button
                          className="btn btn-danger"
                          disabled={deleteMutation.isPending}
                          onClick={() => {
                            if (window.confirm(`确认删除钱包 ${w.name}？`)) deleteMutation.mutate(w.id);
                          }}
                        >
                          <Trash2 size={13} /> 删除
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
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

      {editing && (
        <WalletModal
          wallet={editing === 'new' ? null : editing}
          coinOptions={symbols}
          onClose={() => setEditing(null)}
          onSaved={() => setFeedback({ kind: 'ok', text: '钱包已保存' })}
        />
      )}
    </div>
  );
}
