import { FormEvent, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { components } from '../../api/schema.d.ts';

type MachineView = components['schemas']['MachineView'];

interface BmcConfigForm {
  provider: '' | 'redfish' | 'ipmi';
  host: string;
  username: string;
  insecure_tls: boolean;
}

interface MachineFormModalProps {
  machine?: MachineView | null;
  onClose: () => void;
  onSaved?: (saved: MachineView) => void;
}

export function MachineFormModal({ machine, onClose, onSaved }: MachineFormModalProps) {
  const qc = useQueryClient();
  const isEdit = Boolean(machine);

  const initialBmc = (machine?.bmc_config ?? {}) as Record<string, unknown>;
  const [name, setName] = useState(machine?.name ?? '');
  const [host, setHost] = useState(machine?.host ?? '');
  const [port, setPort] = useState(String(machine?.port ?? 22));
  const [username, setUsername] = useState(machine?.username ?? 'root');
  const [groupName, setGroupName] = useState(machine?.group_name ?? '');
  const [tagsText, setTagsText] = useState((machine?.tags ?? []).join(', '));
  const [isController, setIsController] = useState(machine?.is_controller ?? false);
  const [hostKey, setHostKey] = useState(machine?.host_key ?? '');
  const [probeMsg, setProbeMsg] = useState('');
  const [sshPassword, setSshPassword] = useState('');
  const [sshPrivateKey, setSshPrivateKey] = useState('');
  const [sudoPassword, setSudoPassword] = useState('');
  const [clearSshPassword, setClearSshPassword] = useState(false);
  const [clearSshSecret, setClearSshSecret] = useState(false);

  const [bmc, setBmc] = useState<BmcConfigForm>({
    provider: initialBmc.provider === 'redfish' || initialBmc.provider === 'ipmi' ? initialBmc.provider : '',
    host: typeof initialBmc.host === 'string' ? initialBmc.host : '',
    username: typeof initialBmc.username === 'string' ? initialBmc.username : '',
    insecure_tls: Boolean(initialBmc.insecure_tls),
  });
  const [bmcSecret, setBmcSecret] = useState('');
  const [removeBmc, setRemoveBmc] = useState(false);
  const [errMsg, setErrMsg] = useState('');

  const probeMutation = useMutation({
    mutationFn: async () => {
      const p = Number(port) || 22;
      const res = await api.POST('/api/v1/ssh/host-keys', {
        body: { targets: [{ host: host.trim(), port: p }] },
      });
      if (res.error) throw new Error('探测 SSH 指纹失败');
      return res.data?.results?.[0];
    },
    onSuccess: (r) => {
      if (!r) {
        setProbeMsg('未返回探测结果');
        return;
      }
      if (r.error) {
        setProbeMsg(`探测失败: ${r.error}`);
        return;
      }
      if (r.host_key) setHostKey(r.host_key);
      setProbeMsg(r.fingerprint ? `已获取指纹: ${r.fingerprint}` : '已获取 SSH 主机公钥');
    },
    onError: (e: Error) => setProbeMsg(e.message),
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      setErrMsg('');
      const parsedPort = Number(port) || 22;
      const tags = tagsText
        .split(',')
        .map((t) => t.trim())
        .filter(Boolean);
      const bmcConfig =
        !removeBmc && bmc.provider && bmc.host.trim()
          ? {
              provider: bmc.provider,
              host: bmc.host.trim(),
              username: bmc.username.trim(),
              insecure_tls: bmc.insecure_tls,
            }
          : undefined;

      if (isEdit && machine) {
        const res = await api.PUT('/api/v1/machines/{id}', {
          params: { path: { id: machine.id } },
          body: {
            version: machine.version,
            name: name.trim(),
            host: host.trim(),
            port: parsedPort,
            username: username.trim(),
            group_name: groupName.trim(),
            tags,
            is_controller: isController,
            host_key: hostKey.trim(),
            ...(sshPassword ? { ssh_password: sshPassword } : {}),
            ...(sshPrivateKey.trim() ? { ssh_private_key: sshPrivateKey.trim() } : {}),
            ...(sudoPassword ? { sudo_password: sudoPassword } : {}),
            ...(clearSshPassword ? { clear_ssh_password: true } : {}),
            ...(clearSshSecret ? { clear_ssh_secret: true } : {}),
            ...(removeBmc ? { remove_bmc: true } : bmcConfig ? { bmc_config: bmcConfig } : {}),
            ...(!removeBmc && bmcSecret ? { bmc_secret: bmcSecret } : {}),
          },
        });
        if (res.error) {
          throw new Error(res.response.status === 409 ? '版本冲突，请刷新后重试' : '更新矿机失败');
        }
        return res.data;
      }

      const res = await api.POST('/api/v1/machines', {
        body: {
          name: name.trim(),
          host: host.trim(),
          port: parsedPort,
          username: username.trim(),
          group_name: groupName.trim(),
          tags,
          is_controller: isController,
          host_key: hostKey.trim(),
          ...(sshPassword ? { ssh_password: sshPassword } : {}),
          ...(sshPrivateKey.trim() ? { ssh_private_key: sshPrivateKey.trim() } : {}),
          ...(sudoPassword ? { sudo_password: sudoPassword } : {}),
          ...(bmcConfig ? { bmc_config: bmcConfig } : {}),
          ...(bmcSecret ? { bmc_secret: bmcSecret } : {}),
        },
      });
      if (res.error) {
        throw new Error('创建矿机失败，请检查名称/地址/参数');
      }
      return res.data;
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ['telemetry'] });
      void qc.invalidateQueries({ queryKey: ['machines'] });
      if (saved && onSaved) onSaved(saved);
      onClose();
    },
    onError: (e: Error) => setErrMsg(e.message),
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !host.trim() || saveMutation.isPending) return;
    saveMutation.mutate();
  };

  return (
    <div className="modal-overlay" onClick={onClose}>
      <form className="modal-dialog" onClick={(e) => e.stopPropagation()} onSubmit={handleSubmit}>
        <div className="modal-header">
          <h2>{isEdit ? `编辑矿机 · ${machine?.name} (v${machine?.version})` : '添加矿机'}</h2>
          <button type="button" className="btn" onClick={onClose}>关闭</button>
        </div>

        {errMsg && <div className="alert-banner error">{errMsg}</div>}

        <div className="form-grid">
          <div className="form-field">
            <label className="form-label">矿机名称 *</label>
            <input className="input" value={name} onChange={(e) => setName(e.target.value)} required placeholder="rig-01" />
          </div>
          <div className="form-field">
            <label className="form-label">主机地址 / IP *</label>
            <input className="input mono" value={host} onChange={(e) => setHost(e.target.value)} required placeholder="10.0.0.10" />
          </div>
          <div className="form-field">
            <label className="form-label">SSH 端口</label>
            <input className="input mono" type="number" min={1} max={65535} value={port} onChange={(e) => setPort(e.target.value)} />
          </div>
          <div className="form-field">
            <label className="form-label">SSH 用户名</label>
            <input className="input mono" value={username} onChange={(e) => setUsername(e.target.value)} />
          </div>
          <div className="form-field">
            <label className="form-label">分组</label>
            <input className="input" value={groupName} onChange={(e) => setGroupName(e.target.value)} placeholder="A区" />
          </div>
          <div className="form-field">
            <label className="form-label">标签（逗号分隔）</label>
            <input className="input" value={tagsText} onChange={(e) => setTagsText(e.target.value)} placeholder="epyc, watercool" />
          </div>

          <div className="form-field full">
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <label className="form-label">SSH 主机公钥 (host_key)</label>
              <button
                type="button"
                className="btn"
                disabled={!host.trim() || probeMutation.isPending}
                onClick={() => probeMutation.mutate()}
              >
                {probeMutation.isPending ? '探测中...' : '一键探测指纹'}
              </button>
            </div>
            <input className="input mono" value={hostKey} onChange={(e) => setHostKey(e.target.value)} placeholder="ssh-ed25519 AAAA..." />
            {probeMsg && <span className="muted mono" style={{ fontSize: 12 }}>{probeMsg}</span>}
          </div>

          <div className="form-field">
            <label className="form-label">SSH 密码 {isEdit && machine?.has_ssh_secret ? '(已配置，留空保持)' : ''}</label>
            <input className="input" type="password" value={sshPassword} onChange={(e) => setSshPassword(e.target.value)} autoComplete="new-password" />
          </div>
          <div className="form-field">
            <label className="form-label">Sudo 密码（可选）</label>
            <input className="input" type="password" value={sudoPassword} onChange={(e) => setSudoPassword(e.target.value)} autoComplete="new-password" />
          </div>
          <div className="form-field full">
            <label className="form-label">SSH 私钥（可选，PEM）</label>
            <textarea className="textarea" value={sshPrivateKey} onChange={(e) => setSshPrivateKey(e.target.value)} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
          </div>

          <div className="form-field full" style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 16 }}>
            <label className="checkbox-row">
              <input type="checkbox" checked={isController} onChange={(e) => setIsController(e.target.checked)} />
              标记为主控节点 (is_controller，保护防误关机)
            </label>
            {isEdit && (
              <>
                <label className="checkbox-row">
                  <input type="checkbox" checked={clearSshPassword} onChange={(e) => setClearSshPassword(e.target.checked)} />
                  清除 SSH 密码
                </label>
                <label className="checkbox-row">
                  <input type="checkbox" checked={clearSshSecret} onChange={(e) => setClearSshSecret(e.target.checked)} />
                  清除全部 SSH 凭据
                </label>
              </>
            )}
          </div>
        </div>

        <div className="card">
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10 }}>
            <span style={{ fontWeight: 600 }}>BMC 带外管理配置</span>
            {isEdit && (
              <label className="checkbox-row">
                <input type="checkbox" checked={removeBmc} onChange={(e) => setRemoveBmc(e.target.checked)} />
                移除 BMC（同时清除密文）
              </label>
            )}
          </div>
          {!removeBmc && (
            <div className="form-grid">
              <div className="form-field">
                <label className="form-label">协议</label>
                <select
                  className="input"
                  value={bmc.provider}
                  onChange={(e) => setBmc({ ...bmc, provider: e.target.value as BmcConfigForm['provider'] })}
                >
                  <option value="">不启用 BMC</option>
                  <option value="redfish">Redfish (HTTPS)</option>
                  <option value="ipmi">IPMI</option>
                </select>
              </div>
              <div className="form-field">
                <label className="form-label">BMC 地址</label>
                <input className="input mono" value={bmc.host} onChange={(e) => setBmc({ ...bmc, host: e.target.value })} placeholder="10.0.1.10" />
              </div>
              <div className="form-field">
                <label className="form-label">BMC 用户名</label>
                <input className="input mono" value={bmc.username} onChange={(e) => setBmc({ ...bmc, username: e.target.value })} placeholder="ADMIN" />
              </div>
              <div className="form-field">
                <label className="form-label">BMC 密码 {isEdit && machine?.has_bmc_secret ? '(已配置，留空保持)' : ''}</label>
                <input className="input" type="password" value={bmcSecret} onChange={(e) => setBmcSecret(e.target.value)} autoComplete="new-password" />
              </div>
              <div className="form-field full">
                <label className="checkbox-row">
                  <input type="checkbox" checked={bmc.insecure_tls} onChange={(e) => setBmc({ ...bmc, insecure_tls: e.target.checked })} />
                  允许自签名 TLS 证书 (insecure_tls)
                </label>
              </div>
            </div>
          )}
        </div>

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onClose}>取消</button>
          <button type="submit" className="btn btn-primary" disabled={saveMutation.isPending}>
            {saveMutation.isPending ? '保存中...' : isEdit ? '保存更改' : '创建矿机'}
          </button>
        </div>
      </form>
    </div>
  );
}
